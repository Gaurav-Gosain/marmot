// The frames of a fatal panic's trace. traceback_small.go replaces this
// file for MARMOT_WASM_SMALL=1.

//go:build !marmot_small

package runtime

// printTraceback prints the frames above fp, as in a fatal panic, without
// allocating, with gc's rules (showFrame): the panic machinery and the
// runtime's own frames are left out, runtime.gopanic prints as panic.
func printTraceback(fp uintptr) {
	var pcs [100]uintptr
	k := callers(fp, 0, pcs[:])
	c := frameCursor{pcs: pcs[:k]}
	first := true
	for {
		info, pc, _, ok := c.next()
		if !ok {
			return
		}
		if _, show := showFrame(&info, first); !show {
			continue
		}
		first = false
		if info.namePrefix == "runtime." && info.name == "gopanic" {
			info.namePrefix, info.name = "", "panic"
		}
		printFrame(info, pc)
	}
}

// printFrame prints one traceback frame; pc is the return address of the
// physical frame.
func printFrame(info pcInfo, pc uintptr) {
	printstring(info.namePrefix)
	printstring(info.name)
	printstring("(...)\n\t")
	printstring(info.filePrefix)
	printstring(info.file)
	printstring(":")
	printint(int64(info.line))
	printstring(" +")
	printhex(uint64(pc - info.entry))
	printstring("\n")
}
