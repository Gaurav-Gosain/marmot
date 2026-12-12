package top

import (
	"slices"
	"strconv"
	"time"
)

func fmtBytes(v uint64) string {
	switch {
	case v >= 1<<30:
		return strconv.FormatFloat(float64(v)/(1<<30), 'f', 1, 64) + " GB"
	case v >= 1<<20:
		return strconv.FormatFloat(float64(v)/(1<<20), 'f', 1, 64) + " MB"
	case v >= 1<<10:
		return strconv.FormatFloat(float64(v)/(1<<10), 'f', 0, 64) + " KB"
	}
	return strconv.FormatUint(v, 10) + " B"
}

func fmtDur(d time.Duration) string {
	switch {
	case d >= 10*time.Second:
		return strconv.FormatFloat(d.Seconds(), 'f', 1, 64) + " s"
	case d >= time.Second:
		return strconv.FormatFloat(d.Seconds(), 'f', 2, 64) + " s"
	case d >= 10*time.Millisecond:
		return strconv.FormatFloat(float64(d)/1e6, 'f', 0, 64) + " ms"
	case d >= time.Millisecond:
		return strconv.FormatFloat(float64(d)/1e6, 'f', 2, 64) + " ms"
	case d >= time.Microsecond:
		return strconv.FormatFloat(float64(d)/1e3, 'f', 0, 64) + " µs"
	case d <= 0:
		return "0"
	}
	return strconv.FormatInt(int64(d), 10) + " ns"
}

func commaInt(v int64) string {
	s := strconv.FormatInt(v, 10)
	if len(s) <= 3 {
		return s
	}
	b := make([]byte, 0, len(s)+len(s)/3)
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, s[i])
	}
	return string(b)
}

// stwP99 is the p99 and the longest stop-the-world pause of frames, from
// the 8 longest pauses each frame keeps (exact while the top 1% of the
// pauses fits in them).
// It collects the pauses in top and returns it for reuse.
func stwP99(frames []Frame, top []time.Duration) (p99, mx time.Duration, _ []time.Duration) {
	var n int32
	for i := range frames {
		n += frames[i].STWN
		for _, d := range frames[i].STWs {
			if d > 0 {
				top = append(top, d)
			}
		}
	}
	if n == 0 || len(top) == 0 {
		return 0, 0, top
	}
	slices.Sort(top)
	slices.Reverse(top)
	above := int(n) - (int(n)*99+99)/100 // pauses above the p99
	return top[min(above, len(top)-1)], top[0], top
}
