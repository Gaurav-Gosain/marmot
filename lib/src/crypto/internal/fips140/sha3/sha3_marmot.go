// The C core runs Keccak-f[1600] for SHA-3 and SHAKE on all targets.
package sha3

import _ "unsafe"

//go:linkname keccakF1600 rt_keccak_f1600
//go:noescape
func keccakF1600(a *[200]byte)

func (d *Digest) write(p []byte) (int, error)  { return d.writeGeneric(p) }
func (d *Digest) read(out []byte) (int, error) { return d.readGeneric(out) }
func (d *Digest) sum(b []byte) []byte          { return d.sumGeneric(b) }
