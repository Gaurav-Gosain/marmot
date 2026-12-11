//go:build race

package gpu

// raceEnabled: the program is built with -race, so the CPU device
// emulates the GPU (emulate) and the race detector checks every kernel.
const raceEnabled = true
