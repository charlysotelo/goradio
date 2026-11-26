package dsp

import (
	"math"
	"math/cmplx"
	"testing"
)

// RRC convolved with itself is a raised cosine: 1 at the centre and zero at
// every other multiple of sps (zero inter-symbol interference).
func TestRRCIsNyquist(t *testing.T) {
	const sps, span = 8, 10
	h := RRC(0.35, sps, span)
	x := make([]complex128, len(h))
	for i, v := range h {
		x[i] = complex(v, 0)
	}
	rc := FIR{Taps: h}.Filter(x)
	mid := len(rc) / 2
	if math.Abs(real(rc[mid])-1) > 1e-3 {
		t.Fatalf("peak %v, want 1", rc[mid])
	}
	for k := 1; k < span; k++ {
		for _, i := range []int{mid + k*sps, mid - k*sps} {
			if math.Abs(real(rc[i])) > 0.01 {
				t.Errorf("ISI at %d symbols: %v", k, rc[i])
			}
		}
	}
}

func TestFIRMatchesConvolution(t *testing.T) {
	x := []complex128{1, 2i, -1, 3}
	y := FIR{Taps: []float64{0.5, -1, 2}}.Filter(x)
	want := []complex128{0.5, -1 + 1i, 1.5 - 2i, 2.5 + 4i, -5, 6}
	for i := range want {
		if cmplx.Abs(y[i]-want[i]) > 1e-12 {
			t.Fatalf("y[%d] = %v, want %v", i, y[i], want[i])
		}
	}
}

// Delaying a slow tone by a fraction of a sample should shift its phase by
// exactly that fraction.
func TestFractionalDelay(t *testing.T) {
	const n, frac, w = 31, 0.3, 0.2
	x := make([]complex128, 400)
	for i := range x {
		x[i] = cmplx.Rect(1, w*float64(i))
	}
	y := FIR{Taps: FractionalDelay(frac, n)}.Filter(x)
	d := float64(n-1)/2 + frac
	for i := 100; i < 300; i++ {
		want := cmplx.Rect(1, w*(float64(i)-d))
		if cmplx.Abs(y[i]-want) > 2e-3 {
			t.Fatalf("sample %d: %v, want %v", i, y[i], want)
		}
	}
}
