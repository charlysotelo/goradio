// Package dsp holds hand-written signal processing building blocks.
package dsp

import (
	"math"
	"math/bits"
	"math/cmplx"
)

// FFT computes the discrete Fourier transform of x in place, using the
// iterative radix-2 Cooley–Tukey algorithm. len(x) must be a power of two.
//
// The DFT is X[k] = Σ x[n]·e^(−j2πkn/N). Computed directly that costs N²
// multiplications. Cooley–Tukey notices that the sum over all n splits into a
// sum over even n and a sum over odd n, each of which is itself a DFT of half
// the length. Recursing log2(N) times gives N·log2(N) work: for N = 4096
// that is about 49 000 operations instead of 16.7 million.
//
// The iterative form below does the same thing bottom-up:
//  1. Reorder x so element n moves to position reverse_bits(n). After this,
//     every pair of neighbours is an (even, odd) pair of the first split.
//  2. Combine blocks of size 2, then 4, 8, ... N with "butterflies":
//     a' = a + w·b, b' = a − w·b, where w is a twiddle factor e^(−j2πk/size).
func FFT(x []complex128) {
	n := len(x)
	if n <= 1 {
		return
	}
	if n&(n-1) != 0 {
		panic("dsp.FFT: length must be a power of two")
	}

	// Step 1: bit-reversal permutation.
	shift := 64 - uint(bits.TrailingZeros(uint(n)))
	for i := 0; i < n; i++ {
		j := int(bits.Reverse64(uint64(i)) >> shift)
		if j > i {
			x[i], x[j] = x[j], x[i]
		}
	}

	// Step 2: butterflies.
	for size := 2; size <= n; size <<= 1 {
		half := size / 2
		step := cmplx.Exp(complex(0, -2*math.Pi/float64(size))) // twiddle increment
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := 0; k < half; k++ {
				a, b := x[start+k], w*x[start+k+half]
				x[start+k], x[start+k+half] = a+b, a-b
				w *= step
			}
		}
	}
}

// PowerSpectrumDB estimates the power spectrum of x in dB, averaging FFTs of
// consecutive length-n segments (Welch's method without overlap). A Hann
// window tapers each segment so the abrupt ends do not smear energy across
// the spectrum. The result is shifted so DC sits in the middle: index 0 is
// −fs/2 and index n−1 is just below +fs/2.
func PowerSpectrumDB(x []complex128, n int) []float64 {
	psd := make([]float64, n)
	win := make([]float64, n)
	var wpow float64
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n))
		wpow += win[i] * win[i]
	}
	buf := make([]complex128, n)
	segs := 0
	for off := 0; off+n <= len(x); off += n {
		for i := range buf {
			buf[i] = x[off+i] * complex(win[i], 0)
		}
		FFT(buf)
		for i, v := range buf {
			psd[i] += real(v)*real(v) + imag(v)*imag(v)
		}
		segs++
	}
	out := make([]float64, n)
	for i := range psd {
		p := psd[i] / (float64(max(segs, 1)) * wpow)
		out[(i+n/2)%n] = 10 * math.Log10(p+1e-20) // fftshift + dB
	}
	return out
}
