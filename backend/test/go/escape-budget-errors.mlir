// RUN: %marmot-opt --go-target-layout --go-escape --verify-diagnostics %s
// A budget on the module line that is not a non-negative integer is an
// error (a codegen typo), not a silent fallback to the defaults.
// expected-error @+1 {{go.stack_frame_max must be a non-negative integer}}
module attributes {go.stack_frame_max = "7168"} {
}
