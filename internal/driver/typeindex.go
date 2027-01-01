package driver

import (
	"debug/elf"
	"encoding/binary"
	"fmt"
	"math/bits"
	"os"
)

// Reserve four bytes per slot after section GC has selected the live
// links. Two slots per eight-byte link take as many bytes as the links,
// rounded up to a power of two. The first word stays zero until the
// driver fills the table. Other links use reflect's ordinary builder.
const typeIndexScript = `SECTIONS
{
  marmot_tindex : ALIGN(4)
  {
    PROVIDE_HIDDEN(marmot_tindex_start = .);
    LONG(0)
    . += 1 << LOG2CEIL(MAX(8, SIZEOF(marmot_tlinks)));
  }
}
INSERT AFTER .rodata;
`

func (b *build) typeIndex() bool {
	return b.goos == "linux" && b.goarch == "amd64" && !b.cross() &&
		!b.cfg.Static && !b.initSnapshot() && b.cfg.BuildMode != "pie" &&
		os.Getenv("MARMOT_NOPIE") != "0" && os.Getenv("MARMOT_LD") != "mold" && len(linuxLinker()) != 0
}

// writeTypeIndex reads the final addresses after relaxation and stripping.
// PIE links need relocations, so leave the table empty if a user flag
// overrode -no-pie. Nothing in the table itself needs a relocation.
func writeTypeIndex(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	e, err := elf.NewFile(f)
	if err != nil {
		return err
	}
	links, index := e.Section("marmot_tlinks"), e.Section("marmot_tindex")
	if e.Type != elf.ET_EXEC || e.Class != elf.ELFCLASS64 || e.Data != elf.ELFDATA2LSB ||
		links == nil || links.Size == 0 || index == nil {
		return nil
	}
	if links.Size%8 != 0 || links.Size > 1<<33 || index.Size != 4+(uint64(1)<<bits.Len64(links.Size-1)) {
		return fmt.Errorf("unexpected type section sizes (%d links, %d index bytes)", links.Size/8, index.Size)
	}
	raw, err := links.Data()
	if err != nil {
		return err
	}
	table, err := typeSlots(raw, func(addr uint64) (uint32, error) {
		// rtabi.Type.StrHash follows six words and four bytes on amd64.
		const offset = 6*8 + 4
		for _, p := range e.Progs {
			if p.Type == elf.PT_LOAD && addr >= p.Vaddr && p.Filesz >= offset+4 && addr-p.Vaddr <= p.Filesz-offset-4 {
				var buf [4]byte
				_, err := p.ReadAt(buf[:], int64(addr-p.Vaddr+offset))
				return binary.LittleEndian.Uint32(buf[:]), err
			}
		}
		return 0, fmt.Errorf("no descriptor at %#x", addr)
	})
	if err != nil {
		return err
	}
	_, err = f.WriteAt(table, int64(index.Offset))
	return err
}

// typeSlots preserves section order, including distinct descriptors with
// the same string. Only a repeated address denotes the same descriptor.
func typeSlots(links []byte, hash func(uint64) (uint32, error)) ([]byte, error) {
	le := binary.LittleEndian
	size := uint32(1) << bits.Len(uint(len(links)/4-1))
	table := make([]byte, 4+4*int(size))
	le.PutUint32(table, size)
	for i := 0; i < len(links); i += 8 {
		addr := le.Uint64(links[i:])
		if addr == 0 {
			continue
		}
		h, err := hash(addr)
		if err != nil {
			return nil, err
		}
		for k := h & (size - 1); ; k = (k + 1) & (size - 1) {
			slot := table[4+4*int(k):]
			j := le.Uint32(slot)
			if j == 0 {
				le.PutUint32(slot, uint32(i/8+1))
				break
			}
			if le.Uint64(links[8*int(j-1):]) == addr {
				break
			}
		}
	}
	return table, nil
}
