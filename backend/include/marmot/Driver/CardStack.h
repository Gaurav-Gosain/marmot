// CardStack.h: card marks of stack slots (MARMOT_WB=cards and cardstub).
#pragma once

#include "llvm/IR/PassManager.h"

namespace marmot {

// CardStackPass: drops each card mark whose slot is in a stack alloca of the
// function, after inlining showed that the slot is on the stack. A mark is a
// load and store of rt_card_table[(slot >> shift) & mask] (MARMOT_WB=cards),
// a call of rt_card_range(slot, n) or a call of marmot.card(slot, on)
// (MARMOT_WB=cardstub). The collector scans stacks again at the second stop,
// so a stack slot needs no card, and codegen already skips the slots it knows
// are on the stack. The mark takes the slot's address (ptrtoint), which keeps
// SROA from promoting the alloca: a struct whose methods inline (a stack
// with push and pop) stayed in memory, and its dead pointer words in the
// frame kept large objects alive (run/gc/dead_slice_frame). Runs in the
// function simplification pipeline before its second SROA.
struct CardStackPass : llvm::PassInfoMixin<CardStackPass> {
  llvm::PreservedAnalyses run(llvm::Function &f, llvm::FunctionAnalysisManager &);
};

} // namespace marmot
