package linalg

import (
	"runtime"
	"sync"
)

// Block sizes of the float32 product (BLIS names). The micro-kernel computes
// an mr x nr block of C from a packed mr x kc panel of A and a packed kc x nr
// panel of B. A packed mc x kc block of A stays in L2, a kc x nr panel of B in
// L1, and a packed kc x nc block of B in L3.
const (
	smr = 6
	snr = 16
	skc = 256
	smc = 144
	snc = 3072
)

// Sgemm computes C = alpha op(A) op(B) + beta C for row-major float32
// matrices, where op(X) is X, or its transpose when the trans flag is set.
// op(A) is m x k, op(B) is k x n and C is m x n. With beta 0, C is not read,
// so it may hold NaNs. Sgemm panics when a slice is too short for its
// dimensions.
func Sgemm(transA, transB bool, m, n, k int, alpha float32, a []float32, lda int, b []float32, ldb int, beta float32, c []float32, ldc int) {
	if m < 0 || n < 0 || k < 0 {
		panic("linalg: negative dimension")
	}
	checkMat(transA, m, k, a, lda, "a")
	checkMat(transB, k, n, b, ldb, "b")
	checkMat(false, m, n, c, ldc, "c")
	if m == 0 || n == 0 {
		return
	}
	if alpha == 0 || k == 0 {
		sscaleC(m, n, beta, c, ldc)
		return
	}
	if m == 1 {
		// A row times a matrix is a matrix-vector product: C = alpha
		// op(B)^T a + beta C. With transA the row of op(A) is a column of A.
		row := a[:k]
		if transA && lda != 1 {
			row = make([]float32, k)
			for p := range k {
				row[p] = a[p*lda]
			}
		}
		if transB {
			Sgemv(false, n, k, alpha, b, ldb, row, beta, c[:n]) // B is n x k
		} else {
			Sgemv(true, k, n, alpha, b, ldb, row, beta, c[:n]) // B is k x n
		}
		return
	}
	g := sgemmOp{transA: transA, transB: transB, m: m, n: n, k: k, alpha: alpha,
		a: a, lda: lda, b: b, ldb: ldb, c: c, ldc: ldc}
	g.run(beta)
}

func checkMat(trans bool, r, c int, x []float32, ld int, name string) {
	if trans {
		r, c = c, r
	}
	if ld < max(c, 1) {
		panic("linalg: leading dimension of " + name + " too small")
	}
	if r > 0 && c > 0 && len(x) < (r-1)*ld+c {
		panic("linalg: " + name + " too short")
	}
}

// sscaleC sets C = beta C (with beta 0, C = 0).
func sscaleC(m, n int, beta float32, c []float32, ldc int) {
	for i := range m {
		row := c[i*ldc : i*ldc+n]
		if beta == 0 {
			clear(row)
			continue
		}
		for j := range row {
			row[j] *= beta
		}
	}
}

type sgemmOp struct {
	transA, transB bool
	m, n, k        int
	alpha          float32
	a, b, c        []float32
	lda, ldb, ldc  int
}

// sbufs are the packed blocks of one worker.
type sbuf struct{ a []float32 }

var sbPool = sync.Pool{New: func() any { return &sbuf{a: make([]float32, smc*skc)} }}

func (g *sgemmOp) run(beta float32) {
	workers := runtime.GOMAXPROCS(0)
	// Small products do not pay for goroutines: about 2 MFLOP per worker.
	if w := g.m * g.n * g.k / (1 << 20); w < workers {
		workers = max(w, 1)
	}
	nc := min(snc, roundUp(g.n, snr))
	bp := make([]float32, skc*nc)
	for jc := 0; jc < g.n; jc += nc {
		ncur := min(nc, g.n-jc)
		for pc := 0; pc < g.k; pc += skc {
			kcur := min(skc, g.k-pc)
			bt := beta
			if pc > 0 {
				bt = 1
			}
			g.packBPar(workers, bp, pc, jc, kcur, ncur)
			g.macroPar(workers, bp, pc, jc, kcur, ncur, bt)
		}
	}
}

// packBPar packs the kcur x ncur block of op(B) at (pc, jc) into bp, split
// over the workers by panels of nr columns.
func (g *sgemmOp) packBPar(workers int, bp []float32, pc, jc, kcur, ncur int) {
	panels := (ncur + snr - 1) / snr
	if workers == 1 || panels < 2 {
		g.packB(bp, pc, jc, kcur, ncur, 0, panels)
		return
	}
	var wg sync.WaitGroup
	per := (panels + workers - 1) / workers
	for p0 := 0; p0 < panels; p0 += per {
		p1 := min(p0+per, panels)
		wg.Go(func() { g.packB(bp, pc, jc, kcur, ncur, p0, p1) })
	}
	wg.Wait()
}

// packB packs panels p0 to p1 (nr columns each) of the block: panel q holds
// kcur rows of nr values, padded with zeros past column ncur.
func (g *sgemmOp) packB(bp []float32, pc, jc, kcur, ncur, p0, p1 int) {
	for q := p0; q < p1; q++ {
		j0 := q * snr
		nr := min(snr, ncur-j0)
		dst := bp[q*snr*kcur : (q+1)*snr*kcur]
		if !g.transB {
			for p := range kcur {
				src := g.b[(pc+p)*g.ldb+jc+j0:]
				d := (*[snr]float32)(dst[p*snr:])
				if nr == snr {
					*d = *(*[snr]float32)(src)
				} else {
					copy(d[:], src[:nr])
					clear(d[nr:])
				}
			}
			continue
		}
		// op(B) = B^T: element (p, j) is b[j*ldb+p].
		for j := range snr {
			if j >= nr {
				for p := range kcur {
					dst[p*snr+j] = 0
				}
				continue
			}
			src := g.b[(jc+j0+j)*g.ldb+pc:]
			src = src[:kcur]
			for p, v := range src {
				dst[p*snr+j] = v
			}
		}
	}
}

// packA packs the mcur x kcur block of op(A) at (ic, pc) into ap: panel q
// holds kcur columns of mr values, padded with zeros past row mcur.
func (g *sgemmOp) packA(ap []float32, ic, pc, mcur, kcur int) {
	for q := 0; q*smr < mcur; q++ {
		i0 := q * smr
		mr := min(smr, mcur-i0)
		dst := ap[q*smr*kcur : (q+1)*smr*kcur]
		if g.transA {
			// op(A) = A^T: element (i, p) is a[p*lda+i]: rows of A are
			// columns of the panel, so they copy as runs.
			for p := range kcur {
				src := g.a[(pc+p)*g.lda+ic+i0:]
				d := (*[smr]float32)(dst[p*smr:])
				if mr == smr {
					*d = *(*[smr]float32)(src)
				} else {
					copy(d[:], src[:mr])
					clear(d[mr:])
				}
			}
			continue
		}
		for i := range smr {
			if i >= mr {
				for p := range kcur {
					dst[p*smr+i] = 0
				}
				continue
			}
			src := g.a[(ic+i0+i)*g.lda+pc:]
			src = src[:kcur]
			for p, v := range src {
				dst[p*smr+i] = v
			}
		}
	}
}

// macroPar runs the macro-kernel over the m rows: blocks of mc rows, and
// when there are fewer blocks than workers, column ranges of each block too.
func (g *sgemmOp) macroPar(workers int, bp []float32, pc, jc, kcur, ncur int, beta float32) {
	mblocks := (g.m + smc - 1) / smc
	panels := (ncur + snr - 1) / snr
	parts := 1
	if mblocks < workers {
		parts = min((workers+mblocks-1)/mblocks, panels)
	}
	if workers == 1 || mblocks*parts == 1 {
		buf := sbPool.Get().(*sbuf)
		for ib := range mblocks {
			g.macro(buf.a, bp, ib*smc, pc, jc, kcur, ncur, 0, panels, beta)
		}
		sbPool.Put(buf)
		return
	}
	per := (panels + parts - 1) / parts
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for ib := range mblocks {
		for q0 := 0; q0 < panels; q0 += per {
			q1 := min(q0+per, panels)
			sem <- struct{}{}
			wg.Go(func() {
				buf := sbPool.Get().(*sbuf)
				g.macro(buf.a, bp, ib*smc, pc, jc, kcur, ncur, q0, q1, beta)
				sbPool.Put(buf)
				<-sem
			})
		}
	}
	wg.Wait()
}

// macro packs the A block at row ic and multiplies it by B panels q0 to q1.
func (g *sgemmOp) macro(ap, bp []float32, ic, pc, jc, kcur, ncur, q0, q1 int, beta float32) {
	mcur := min(smc, g.m-ic)
	g.packA(ap, ic, pc, mcur, kcur)
	var t [smr][snr]float32
	for q := q0; q < q1; q++ {
		j0 := q * snr
		nr := min(snr, ncur-j0)
		bq := bp[q*snr*kcur : (q+1)*snr*kcur]
		for i0 := 0; i0 < mcur; i0 += smr {
			mr := min(smr, mcur-i0)
			aq := ap[(i0/smr)*smr*kcur : (i0/smr+1)*smr*kcur]
			skern(aq, bq, &t)
			g.store(&t, ic+i0, jc+j0, mr, nr, beta)
		}
	}
}

// store adds the tile t (alpha times it) to C at (i0, j0): mr x nr elements.
func (g *sgemmOp) store(t *[smr][snr]float32, i0, j0, mr, nr int, beta float32) {
	alpha := g.alpha
	for i := range mr {
		row := g.c[(i0+i)*g.ldc+j0:]
		row = row[:nr]
		ti := t[i][:nr]
		switch beta {
		case 0:
			for j, v := range ti {
				row[j] = alpha * v
			}
		case 1:
			for j, v := range ti {
				row[j] += alpha * v
			}
		default:
			for j, v := range ti {
				row[j] = beta*row[j] + alpha*v
			}
		}
	}
}

// skern is the micro-kernel: t = A B for a packed mr x kc panel a (kc
// columns of mr values) and a packed kc x nr panel b (kc rows of nr values).
// The accumulators are six rows of nr lanes, two AVX2 registers per row, 12
// in all. The rows are updated one after another, so one broadcast element
// of A and one row of B (two registers) are live at a time: 15 of the 16
// registers, with no spills.
//
// marmot compiles it also for x86-64-v3 (AVX2 and FMA), picked at run time,
// and fuses each multiply-add into one FMA, as the Go spec allows.
//
//marmot:fastmath contract
//marmot:target x86-64-v3
func skern(a, b []float32, t *[smr][snr]float32) {
	kc := min(len(a)/smr, len(b)/snr)
	a, b = a[:kc*smr], b[:kc*snr]
	var c0, c1, c2, c3, c4, c5 [snr]float32
	for p := range kc {
		ap := a[p*smr : p*smr+smr]
		bp := b[p*snr : p*snr+snr]
		x := ap[0]
		for j := range snr {
			c0[j] += x * bp[j]
		}
		x = ap[1]
		for j := range snr {
			c1[j] += x * bp[j]
		}
		x = ap[2]
		for j := range snr {
			c2[j] += x * bp[j]
		}
		x = ap[3]
		for j := range snr {
			c3[j] += x * bp[j]
		}
		x = ap[4]
		for j := range snr {
			c4[j] += x * bp[j]
		}
		x = ap[5]
		for j := range snr {
			c5[j] += x * bp[j]
		}
	}
	t[0], t[1], t[2], t[3], t[4], t[5] = c0, c1, c2, c3, c4, c5
}

func roundUp(x, m int) int { return (x + m - 1) / m * m }
