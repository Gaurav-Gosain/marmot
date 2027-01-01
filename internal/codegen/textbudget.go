package codegen

import "sync"

// textBytesPerInstr is about how much module text code generation writes
// per SSA instruction (tuios: 1970 MB of text for its modules; the
// internal/app parts of 40000 instructions held 27 to 94 MB each).
const textBytesPerInstr = 2048

// goDialectBytesPerInstr is the same for a module of the go dialect, where a
// bounds check or an interface call is one operation: the modules of tuios
// with more than 24,000 instructions took 2 to 309 bytes for each. The figure
// of the other modules let the large packages of a release build, which are
// not split into parts, only run alone.
const goDialectBytesPerInstr = 320

// textBudget bounds the module text that code generation holds in flight:
// a module or part takes budget in proportion to its instruction count
// before it is generated and returns it when its text is written out (or,
// for a module whose text the caller writes, when generation returns). A
// piece waits while others hold budget and it does not fit; a piece always
// runs when nothing holds budget, so a piece larger than the whole budget
// still runs, alone. Only the schedule changes: each module's and part's
// text is the same, and the driver registers modules and parts in a fixed
// order, so the output does not depend on it. A nil budget never waits.
type textBudget struct {
	mu   sync.Mutex
	cond *sync.Cond
	used int64
	max  int64
	per  int64 // bytes taken for each instruction
}

// newTextBudget returns a budget of max bytes of text, nil for none.
// goDialect tells which modules take from it.
func newTextBudget(max int64, goDialect bool) *textBudget {
	if max <= 0 {
		return nil
	}
	b := &textBudget{max: max, per: textBytesPerInstr}
	if goDialect {
		b.per = goDialectBytesPerInstr
	}
	b.cond = sync.NewCond(&b.mu)
	return b
}

// acquire takes the budget of instrs instructions, waiting as needed, and
// returns the bytes taken, which release gives back.
func (b *textBudget) acquire(instrs int) int64 {
	if b == nil {
		return 0
	}
	n := int64(instrs) * b.per
	b.mu.Lock()
	for b.used > 0 && b.used+n > b.max {
		b.cond.Wait()
	}
	b.used += n
	b.mu.Unlock()
	return n
}

func (b *textBudget) release(n int64) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.used -= n
	b.mu.Unlock()
	b.cond.Broadcast()
}
