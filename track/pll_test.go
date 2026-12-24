package track

import (
	"math/cmplx"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/bits"
	"github.com/charlysotelo/goradio/modem"
)

// A 16-QAM stream with a slow residual frequency offset is unreadable without
// tracking and clean with it.
func TestDDPLLTracksResidualFrequency(t *testing.T) {
	m := modem.QAM16{}
	tx := bits.Random(4*3000, rand.New(rand.NewSource(1)))
	syms := m.Modulate(tx)
	for i := range syms {
		syms[i] *= cmplx.Rect(1, 0.002*float64(i)) // 0.002 rad/symbol drift
	}

	errs := func(pt PhaseTracker) int {
		out := make([]complex128, len(syms))
		for i, s := range syms {
			out[i] = pt.Process(s, m)
		}
		return bits.CountErrors(tx, m.Demodulate(out))
	}
	if e := errs(None{}); e < len(tx)/10 {
		t.Fatalf("without tracking expected many errors, got %d", e)
	}
	if e := errs(NewDDPLL()); e > 10 {
		t.Fatalf("with DD-PLL got %d bit errors", e)
	}
}
