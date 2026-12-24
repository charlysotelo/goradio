package dsp

import (
	"math"
	"math/cmplx"
)

// Rotate multiplies x[n] by e^(j(phase0 + step·n)), shifting the signal in
// frequency by step radians per sample. It is the software version of a
// numerically controlled oscillator (NCO) and mixer.
//
// A transmitter and receiver never share a clock exactly. If their carrier
// oscillators differ by Δf, the received baseband signal is the transmitted
// one times e^(j2πΔf·t): the constellation spins. Rotate with a positive
// step simulates that; the receiver calls it with the negative of its
// estimate to stop the spin.
func Rotate(x []complex128, step, phase0 float64) []complex128 {
	out := make([]complex128, len(x))
	for n, v := range x {
		out[n] = v * cmplx.Rect(1, phase0+step*float64(n))
	}
	return out
}

// WrapPhase maps an angle to (−π, π].
func WrapPhase(p float64) float64 {
	return math.Remainder(p, 2*math.Pi)
}
