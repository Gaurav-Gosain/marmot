package codegen

import (
	"golang.org/x/tools/go/ssa"

	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
)

// verifyEnv is what the escape checker (verify/ssacheck, MARMOT_PASSCHECK=escape) needs from
// this compile: the switches in force and the facts the analysis trusts. The checker has
// its own rules and summaries; only these inputs are shared.
func (p *Program) verifyEnv() *ssacheck.Env {
	p.verifyOnce.Do(func() {
		var byValue func(*ssa.Function) map[int]bool
		if optByValue {
			byValue = p.byValueFreeVars
		}
		var noEscapeFn func(*ssa.Function) bool
		if optNoEscapeFn {
			noEscapeFn = isNoEscapeFunc
		}
		p.verifyEnvV = &ssacheck.Env{
			Summaries:   optEscSummary,
			XPkg:        optXPkgEscape,
			Ext:         optEscapeExt,
			Devirt1:     optDevirt1,
			CtorSlot:    optCtorSlot,
			CtorSlotPtr: optCtorSlotPtr,
			SlotPlan:    p.slotPlanOf,
			StackBox:    optStackBox,
			Fixpoint:    optEscFixpoint,
			LocalStore:  optLocalStore,
			NoescArgs:   optEscNoescArgs,
			Capture:     optEscCapture,
			ByValue:     byValue,
			Sizes:       p.opts.Sizes,
			BodyLinks:   p.bodyLinks,
			SameUnit:    p.sameUnit,
			ImportTag:   p.importTag,
			NoEscapePragma: func(fn *ssa.Function) bool {
				return p.pragmas[fn]&pragmaNoescape != 0
			},
			NoEscapeFunc:  noEscapeFn,
			ROConv:        optROConv,
			ImportWritten: p.importWritten,
		}
	})
	return p.verifyEnvV
}
