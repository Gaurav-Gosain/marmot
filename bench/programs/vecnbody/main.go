// vecnbody: particles that move, pull toward a neighbor and turn, in the
// forms of the vec package (Vec3 and Mat4 values through small functions),
// as a physics or graphics loop runs them. Positions and velocities hold
// small integers and the turn is a signed permutation with an integer
// offset, so every float32 result is exact and the checksum does not depend
// on rounding or fused multiply-adds.
package main

import "github.com/Gaurav-Gosain/marmot/vec"

const (
	n     = 1024
	steps = 20000
	half  = 512 // positions stay in [-half, half)
)

// wrap brings each coordinate of p back into [-half, half).
//
//go:noinline
func wrap(p vec.Vec3) vec.Vec3 {
	for k := range 3 {
		if p[k] >= half {
			p[k] -= 2 * half
		} else if p[k] < -half {
			p[k] += 2 * half
		}
	}
	return p
}

// pull changes v by one step toward q in each coordinate, and keeps each
// coordinate of the velocity in [-4, 4].
//
//go:noinline
func pull(v, p, q vec.Vec3) vec.Vec3 {
	d := q.Sub(p)
	var s vec.Vec3
	for k := range 3 {
		if d[k] > 0 {
			s[k] = 1
		} else if d[k] < 0 {
			s[k] = -1
		}
	}
	v = v.Add(s)
	for k := range 3 {
		if v[k] > 4 {
			v[k] -= 8
		} else if v[k] < -4 {
			v[k] += 8
		}
	}
	return v
}

// turn moves p by m, a signed permutation with an integer offset.
//
//go:noinline
func turn(m vec.Mat4, p vec.Vec3) vec.Vec3 {
	return m.MulVec(p.Vec4(1)).Vec3()
}

func main() {
	m := vec.Mat4{{0, 1, 0, 0}, {0, 0, -1, 0}, {1, 0, 0, 0}, {3, -5, 7, 1}}
	pos := make([]vec.Vec3, n)
	vel := make([]vec.Vec3, n)
	for i := range n {
		pos[i] = vec.Vec3{float32(i*37%1024 - half), float32(i*101%1024 - half), float32(i*233%1024 - half)}
		vel[i] = vec.Vec3{float32(i%9 - 4), float32(i/9%9 - 4), float32(i/81%9 - 4)}
	}
	var energy int64
	for s := 0; s < steps; s++ {
		for i := range n {
			vel[i] = pull(vel[i], pos[i], pos[(i+1)%n])
			pos[i] = wrap(pos[i].Add(vel[i]))
			energy += int64(vel[i].Dot(vel[i]))
		}
		if s%16 == 15 {
			for i := range n {
				pos[i] = wrap(turn(m, pos[i]))
			}
		}
	}
	var sum int64
	for i := range n {
		sum += int64(i+1) * (int64(pos[i][0]) + 3*int64(pos[i][1]) + 7*int64(pos[i][2]))
	}
	println("vecnbody", sum, energy)
}
