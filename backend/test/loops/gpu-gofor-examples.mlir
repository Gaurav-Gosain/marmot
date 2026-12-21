// Every go for example under examples/mgo prints, when built with -gpu,
// what it prints when built without -gpu, and its out.golden on x86_64. On
// arm64 marmot fuses multiply-adds as gc does, so mandelbrot's total
// differs from the amd64 golden there (as with gc). With a GPU and MARMOT_GPU_FORCE=1, at least one of its loops
// runs on the GPU and the output does not change. An example that claims a
// parallel loop but never reaches the GPU runtime fails here (gofor, 65536
// iterations, ran serially before: under the CPU's work floor).
// REQUIRES: nvptx
// RUN: for e in gofor saxpy mandelbrot; do (cd %S/../../../examples/mgo/$e && MARMOT_MGO=1 %marmot build -nocache -release -gpu -o %t.$e .) || exit 1; done
// RUN: for e in gofor saxpy mandelbrot; do (cd %S/../../../examples/mgo/$e && MARMOT_MGO=1 %marmot build -nocache -release -o %t.$e.plain .) || exit 1; done
// RUN: for e in gofor saxpy mandelbrot; do %t.$e.plain > %t.$e.want 2>&1 && MARMOT_GPU=0 %t.$e > %t.$e.cpu 2>&1 && diff %t.$e.cpu %t.$e.want || exit 1; done
// RUN: if [ "$(uname -m)" = x86_64 ]; then for e in gofor saxpy mandelbrot; do diff %t.$e.cpu %S/../../../examples/mgo/$e/out.golden || exit 1; done; fi
// RUN: if nvidia-smi -L > /dev/null 2>&1; then for e in gofor saxpy mandelbrot; do MARMOT_GPU=1 MARMOT_GPU_WAIT=1 MARMOT_GPU_FORCE=1 MARMOT_GPUTRACE=1 %t.$e > %t.$e.trace 2>&1 || exit 1; grep -q " on the GPU, " %t.$e.trace || { echo "$e: no loop ran on the GPU"; exit 1; }; grep -v "^gpu: " %t.$e.trace | diff - %t.$e.want || exit 1; done; fi
