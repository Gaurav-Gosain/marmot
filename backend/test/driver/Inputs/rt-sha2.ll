; A runtime function with its own target feature (as crypto.c's
; __attribute__((target("sha2"))) sha256_block_arm) behind an importable
; dispatcher. For driver/target-features-merge.mlir.
target triple = "aarch64-unknown-linux-gnu"

define internal <4 x i32> @sha_arm(<4 x i32> %a, <4 x i32> %b, <4 x i32> %c) #0 {
  %r = call <4 x i32> @llvm.aarch64.crypto.sha256h(<4 x i32> %a, <4 x i32> %b, <4 x i32> %c)
  ret <4 x i32> %r
}

define <4 x i32> @rt_sha(<4 x i32> %a, i1 %has) #1 {
  br i1 %has, label %fast, label %slow
fast:
  %r = call <4 x i32> @sha_arm(<4 x i32> %a, <4 x i32> %a, <4 x i32> %a)
  ret <4 x i32> %r
slow:
  ret <4 x i32> %a
}

define i64 @rt_add(i64 %a, i64 %b) #1 {
  %r = add i64 %a, %b
  ret i64 %r
}

declare <4 x i32> @llvm.aarch64.crypto.sha256h(<4 x i32>, <4 x i32>, <4 x i32>)

attributes #0 = { nounwind "target-cpu"="generic" "target-features"="+fp-armv8,+neon,+sha2,+v8a" }
attributes #1 = { nounwind "target-cpu"="generic" "target-features"="+fp-armv8,+neon,+v8a" }
