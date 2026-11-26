package modem

import (
	"math"

	"github.com/charlysotelo/goradio/theory"
)

// QAM16 (16-point quadrature amplitude modulation) sends 4 bits per symbol.
// Two bits pick one of four amplitude levels on I and two more pick a level on
// Q, giving a 4×4 grid:
//
//	            Q
//	0010 0110 | 1110 1010     +3
//	0011 0111 | 1111 1011     +1
//	----------+---------- I
//	0001 0101 | 1101 1001     -1
//	0000 0100 | 1100 1000     -3
//	 -3   -1    +1   +3
//
// In each group of four bits, the first two choose the I level and the last
// two choose Q (the diagram is labelled I-bits then Q-bits). Both axes use the
// same Gray-coded table:
//
//	bits  level
//	 00    -3
//	 01    -1
//	 11    +1
//	 10    +3
//
// Neighbouring levels differ in one bit, so the grid as a whole is Gray coded.
//
// Packing more points into the plane brings them closer together for the same
// average energy, which is the price of higher throughput: 16-QAM needs about
// 4 dB more Eb/N0 than QPSK for the same bit error rate.
type QAM16 struct{}

func init() { Register("qam16", func() Modulator { return QAM16{} }) }

// TheoreticalBER for Gray-coded 16-QAM. Each axis is a 4-level signal; outer
// points can err in one direction and inner points in two, so on average 1.5
// nearest-neighbour errors per axis, each costing one of that axis's two bits.
// With the minimum distance set by Es = 1 this gives
// BER ≈ (3/4) Q(sqrt((4/5) Eb/N0)), very accurate above a few dB.
func (QAM16) TheoreticalBER(ebN0 float64) float64 { return 0.75 * theory.Q(math.Sqrt(0.8*ebN0)) }

func (QAM16) Name() string       { return "qam16" }
func (QAM16) BitsPerSymbol() int { return 4 }

// The raw levels ±1, ±3 have average energy per axis (1+9)/2 = 5, so 10 for a
// complex symbol. Dividing by √10 makes Es = 1.
var qam16Scale = 1 / math.Sqrt(10)

// qam16Level maps a Gray-coded bit pair to an amplitude level.
func qam16Level(b0, b1 byte) float64 {
	// b0 picks the sign, b1 picks inner (1) or outer (0) magnitude.
	mag := 3.0
	if b1 == 1 {
		mag = 1.0
	}
	return bipolar(b0) * mag
}

// qam16Bits is the inverse of qam16Level for a noisy, unscaled value x.
// The decision boundaries sit halfway between levels: at 0 and at ±2.
func qam16Bits(x float64) (b0, b1 byte) {
	b0 = slice(x)
	if math.Abs(x) < 2 {
		b1 = 1
	}
	return b0, b1
}

func (m QAM16) Modulate(bits []byte) []complex128 {
	checkLen(m, bits)
	out := make([]complex128, len(bits)/4)
	for i := range out {
		g := bits[4*i : 4*i+4]
		out[i] = complex(qam16Level(g[0], g[1])*qam16Scale, qam16Level(g[2], g[3])*qam16Scale)
	}
	return out
}

func (QAM16) Demodulate(symbols []complex128) []byte {
	out := make([]byte, 0, 4*len(symbols))
	for _, s := range symbols {
		// Undo the energy scaling so we can compare against ±2.
		i0, i1 := qam16Bits(real(s) / qam16Scale)
		q0, q1 := qam16Bits(imag(s) / qam16Scale)
		out = append(out, i0, i1, q0, q1)
	}
	return out
}
