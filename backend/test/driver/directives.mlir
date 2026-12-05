// The backend half of //marmot:fastmath and //marmot:target
// (internal/codegen/marmotdirective.go): copies per x86-64 level behind a
// dispatcher, fast-math flags on inlined code, and no change to functions
// without the attributes.
// RUN: %backend -target x86_64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s
// RUN: %backend -target x86_64-unknown-linux-gnu -emit=asm -o - %s | %FileCheck %s --check-prefix=ASM
// RUN: %backend -target x86_64-unknown-linux-gnu -mcpu=x86-64-v3 -emit=llvm -o - %s | %FileCheck %s --check-prefix=V3
// RUN: %backend -target aarch64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s --check-prefix=ARM

// A function with line info and disable-tail-calls (codegen sets it when the
// function calls recover): the dispatcher keeps its subprogram, gives the
// calls a line, and its musttail calls still compile to jumps.
// RUN: %backend -target x86_64-unknown-linux-gnu -emit=llvm -o - %s | %FileCheck %s --check-prefix=DBG
// DBG: define {{.*}}float @{{"?}}main.mdg{{"?}}(float {{.*}}!dbg ![[MSP:[0-9]+]]
// DBG: call i32 @rt_x86_level(){{.*}}!dbg
// DBG: musttail call {{.*}}float @"main.mdg%v3"({{.*}}!dbg
// DBG-NOT: main.mdg%v3.1
// DBG: ![[MSP]] = distinct !DISubprogram(name: "main.mdg"
// ASM-LABEL: main.mdg:
// ASM: jmp{{.*}}main.mdg%v3

// The pc table names the copies as the Go function.
// RUN: %pcln -names < %S/Inputs/directive-names.txt | %FileCheck %s --check-prefix=NAMES
// NAMES: main.madd
// NAMES-NEXT: main.madd
// NAMES-NEXT: p.(*T).Get-fm
// NAMES-NEXT: main.Gen[...]
// NAMES-NEXT: main.madd
// NAMES-NEXT: pkg.F[...]
// NAMES-NEXT: pkg.F[...]

// The dispatcher reads the level and tail calls a copy.
// CHECK-LABEL: define {{.*}}float @{{"?}}main.madd{{"?}}(float
// CHECK: call i32 @rt_x86_level()
// CHECK: musttail call {{.*}}float @"main.madd%v3"(
// CHECK-LABEL: define {{.*}}float @{{"?}}main.plain{{"?}}(float
// CHECK-NOT: contract
// CHECK: ret float
// A helper inlined into a fastmath function gets the flags.
// CHECK-LABEL: define {{.*}}float @{{"?}}main.inl{{"?}}(float
// CHECK: fmul contract float
// CHECK: fadd contract float
// CHECK-LABEL: define internal {{.*}}float @"main.madd%v3"(float
// CHECK-SAME: #[[COPY:[0-9]+]]
// CHECK: attributes #[[COPY]] = {{.*}}"target-cpu"="x86-64-v3"

// The v3 copy fuses; the function without the directive does not.
// ASM-LABEL: main.plain:
// ASM-NOT: vfmadd
// ASM: mulss
// ASM: addss
// ASM-LABEL: "main.madd%v3":
// ASM: vfmadd{{[0-9]+}}ss

// A build for v3 needs no copy; the flags stay.
// V3-NOT: main.madd%v3
// V3: fadd contract float

// Other targets: no copies, no reference to the level.
// ARM-NOT: rt_x86_level
// ARM-NOT: %v3
module {
  llvm.func @"main.madd"(%a: f32, %b: f32, %c: f32) -> f32 attributes {no_inline, passthrough = [["marmot-fastmath", "contract"], ["marmot-target", "x86-64-v3"]]} {
    %m = llvm.fmul %a, %b {fastmathFlags = #llvm.fastmath<contract>} : f32
    %s = llvm.fadd %m, %c {fastmathFlags = #llvm.fastmath<contract>} : f32
    llvm.return %s : f32
  }
  llvm.func @"main.mdg"(%a: f32, %b: f32, %c: f32) -> f32 attributes {no_inline, passthrough = [["disable-tail-calls", "true"], ["marmot-fastmath", "contract"], ["marmot-target", "x86-64-v3,x86-64-v3"]]} {
    %m = llvm.fmul %a, %b {fastmathFlags = #llvm.fastmath<contract>} : f32 loc("/src/p/main.go":21:7)
    %s = llvm.fadd %m, %c {fastmathFlags = #llvm.fastmath<contract>} : f32 loc("/src/p/main.go":21:11)
    llvm.return %s : f32 loc("/src/p/main.go":21:2)
  } loc("/src/p/main.go":20:6)
  llvm.func @"main.plain"(%a: f32, %b: f32, %c: f32) -> f32 attributes {no_inline} {
    %m = llvm.fmul %a, %b : f32
    %s = llvm.fadd %m, %c : f32
    llvm.return %s : f32
  }
  llvm.func internal @"main.mul"(%a: f32, %b: f32) -> f32 {
    %m = llvm.fmul %a, %b : f32
    llvm.return %m : f32
  }
  llvm.func @"main.inl"(%a: f32, %b: f32, %c: f32) -> f32 attributes {no_inline, passthrough = [["marmot-fastmath", "contract"]]} {
    %m = llvm.call @"main.mul"(%a, %b) : (f32, f32) -> f32
    %s = llvm.fadd %m, %c {fastmathFlags = #llvm.fastmath<contract>} : f32
    llvm.return %s : f32
  }
}
