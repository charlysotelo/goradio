package dsp

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"
)

// naiveDFT is the textbook O(N²) definition, used as the reference.
func naiveDFT(x []complex128) []complex128 {
	n := len(x)
	out := make([]complex128, n)
	for k := range out {
		for i, v := range x {
			out[k] += v * cmplx.Exp(complex(0, -2*math.Pi*float64(k*i)/float64(n)))
		}
	}
	return out
}

func TestFFTMatchesDFT(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, n := range []int{1, 2, 8, 64, 256} {
		x := make([]complex128, n)
		for i := range x {
			x[i] = complex(rng.NormFloat64(), rng.NormFloat64())
		}
		want := naiveDFT(x)
		FFT(x)
		for k := range x {
			if cmplx.Abs(x[k]-want[k]) > 1e-9 {
				t.Fatalf("n=%d bin %d: got %v want %v", n, k, x[k], want[k])
			}
		}
	}
}

// A complex tone at +fs/8 should peak at the matching shifted bin.
func TestSpectrumPeak(t *testing.T) {
	const n = 64
	x := make([]complex128, n*8)
	for i := range x {
		x[i] = cmplx.Exp(complex(0, 2*math.Pi*float64(i)/8))
	}
	s := PowerSpectrumDB(x, n)
	best := 0
	for i := range s {
		if s[i] > s[best] {
			best = i
		}
	}
	if want := n/2 + n/8; best != want {
		t.Fatalf("peak at bin %d, want %d", best, want)
	}
}

// Mixing back down with cos and −sin and averaging over a symbol must recover
// the original I and Q: the carrier loses no information.
func TestUpconvertRecoverable(t *testing.T) {
	syms := []complex128{complex(1, 0), complex(-0.5, 0.7), complex(0.3, -1)}
	const sps, cyc = 32, 4
	x := Upconvert(syms, sps, cyc)
	w := 2 * math.Pi * cyc / sps
	for k, want := range syms {
		var i, q float64
		for n := k * sps; n < (k+1)*sps; n++ {
			i += 2 * x[n] * math.Cos(w*float64(n)) / sps
			q -= 2 * x[n] * math.Sin(w*float64(n)) / sps
		}
		if cmplx.Abs(complex(i, q)-want) > 1e-9 {
			t.Fatalf("symbol %d: recovered %v, want %v", k, complex(i, q), want)
		}
	}
}
