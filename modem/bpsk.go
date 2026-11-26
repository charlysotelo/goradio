package modem

import (
	"math"

	"github.com/charlysotelo/goradio/theory"
)

// BPSK (binary phase shift keying) sends one bit per symbol by flipping the
// carrier's phase between 0° and 180°: bit 1 → +1, bit 0 → -1. Both points lie
// on the real axis, so the Q component is unused.
//
//	     Q
//	     |
//	0 ●--+--● 1   I
//	     |
//
// The receiver decides by the sign of the real part. Noise on the Q axis
// cannot cause an error, which is why BPSK is the most robust scheme here.
type BPSK struct{}

func init() { Register("bpsk", func() Modulator { return BPSK{} }) }

// TheoreticalBER for BPSK: points sit at ±sqrt(Eb), the noise on the real axis
// has standard deviation sqrt(N0/2), and an error happens when noise pushes
// the sample past 0. That probability is Q(sqrt(2 Eb/N0)).
func (BPSK) TheoreticalBER(ebN0 float64) float64 { return theory.Q(math.Sqrt(2 * ebN0)) }

func (BPSK) Name() string       { return "bpsk" }
func (BPSK) BitsPerSymbol() int { return 1 }

func (m BPSK) Modulate(bits []byte) []complex128 {
	checkLen(m, bits)
	out := make([]complex128, len(bits))
	for i, b := range bits {
		out[i] = complex(bipolar(b), 0) // |±1|² = 1, so Es = 1 already
	}
	return out
}

func (BPSK) Demodulate(symbols []complex128) []byte {
	out := make([]byte, len(symbols))
	for i, s := range symbols {
		out[i] = slice(real(s))
	}
	return out
}
