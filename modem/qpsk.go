package modem

import (
	"math"

	"github.com/charlysotelo/goradio/theory"
)

// QPSK (quadrature phase shift keying) is two BPSK signals side by side: the
// first bit of each pair drives I and the second drives Q. Because cos and sin
// are orthogonal, the two axes do not interfere, so QPSK carries twice the
// bits of BPSK in the same bandwidth with the same bit error rate for a given
// Eb/N0.
//
//	     Q
//	01 ● | ● 11
//	-----+----- I
//	00 ● | ● 10
//
// Adjacent points differ in exactly one bit (Gray coding), so the most likely
// error, slipping to a neighbour, costs only one bit.
type QPSK struct{}

func init() { Register("qpsk", func() Modulator { return QPSK{} }) }

// TheoreticalBER for QPSK equals BPSK's: it is two independent BPSK streams,
// each getting half the symbol energy, which is exactly Eb.
func (QPSK) TheoreticalBER(ebN0 float64) float64 { return theory.Q(math.Sqrt(2 * ebN0)) }

func (QPSK) Name() string       { return "qpsk" }
func (QPSK) BitsPerSymbol() int { return 2 }

// Each point is (±1 ± j)/√2, so |s|² = (1+1)/2 = 1.
var qpskScale = 1 / math.Sqrt2

func (m QPSK) Modulate(bits []byte) []complex128 {
	checkLen(m, bits)
	out := make([]complex128, len(bits)/2)
	for i := range out {
		out[i] = complex(bipolar(bits[2*i])*qpskScale, bipolar(bits[2*i+1])*qpskScale)
	}
	return out
}

func (QPSK) Demodulate(symbols []complex128) []byte {
	out := make([]byte, 0, 2*len(symbols))
	for _, s := range symbols {
		// The scale does not change the sign, so we slice directly.
		out = append(out, slice(real(s)), slice(imag(s)))
	}
	return out
}
