package gpu

import "math"

// Math functions on float32 that a kernel may call. Each has a WGSL built
// in function of the same name. On the CPU device they compute in float64
// and round to float32. GPUs compute some of them with less precision.

func Sqrt(x float32) float32  { return float32(math.Sqrt(float64(x))) }
func Abs(x float32) float32   { return float32(math.Abs(float64(x))) }
func Floor(x float32) float32 { return float32(math.Floor(float64(x))) }
func Ceil(x float32) float32  { return float32(math.Ceil(float64(x))) }
func Sin(x float32) float32   { return float32(math.Sin(float64(x))) }
func Cos(x float32) float32   { return float32(math.Cos(float64(x))) }
func Exp(x float32) float32   { return float32(math.Exp(float64(x))) }
func Log(x float32) float32   { return float32(math.Log(float64(x))) }
func Tanh(x float32) float32  { return float32(math.Tanh(float64(x))) }
func Pow(x, y float32) float32 {
	return float32(math.Pow(float64(x), float64(y)))
}
