package dsp

import "math"

// Upconvert turns baseband symbols into the real-valued signal a transmitter
// would actually put on the antenna, purely so you can look at it.
//
// Each symbol is held for samplesPerSymbol samples (a rectangular pulse; step
// 3 replaces this with a smooth root-raised-cosine pulse), and the result is
// mixed onto a carrier:
//
//	s(t) = I(t)·cos(2π·fc·t) − Q(t)·sin(2π·fc·t)
//
// fc is given in carrier cycles per symbol, so cyclesPerSymbol = 2 draws two
// sine periods per symbol. With BPSK you will see the sine flip upside down
// (a 180° phase jump) whenever the bit changes; with 16-QAM both the phase
// and the amplitude jump.
//
// Why this equation: I·cos and Q·sin are orthogonal, so the receiver can
// separate them again by multiplying by cos and −sin and low-pass filtering.
// That is why a complex baseband sample loses no information compared with
// the real carrier, and why the rest of goradio can skip this step.
func Upconvert(symbols []complex128, samplesPerSymbol int, cyclesPerSymbol float64) []float64 {
	out := make([]float64, len(symbols)*samplesPerSymbol)
	w := 2 * math.Pi * cyclesPerSymbol / float64(samplesPerSymbol) // radians per sample
	for n := range out {
		s := symbols[n/samplesPerSymbol]
		ph := w * float64(n)
		out[n] = real(s)*math.Cos(ph) - imag(s)*math.Sin(ph)
	}
	return out
}
