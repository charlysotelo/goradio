// Package track keeps the receiver locked to the signal while a packet is
// being decoded.
//
// The preamble gives a good first estimate of phase and frequency offset, but
// not a perfect one. A residual frequency error of just 0.0005 cycles per
// symbol turns into 0.0005 × 2π × 3000 ≈ 9 radians over a 3000-symbol packet:
// enough to spin a 16-QAM constellation round more than once. So the receiver
// keeps adjusting as it goes, using the data itself.
package track

import (
	"math"
	"math/cmplx"

	"github.com/charlysotelo/goradio/modem"
)

// PhaseTracker removes slowly varying phase from a stream of symbols. Process
// is called once per symbol with the modulation that symbol uses (the header
// and payload can differ) and returns the corrected symbol.
type PhaseTracker interface {
	Process(sym complex128, m modem.Modulator) complex128
}

// None is a PhaseTracker that does nothing, for comparison.
type None struct{}

func (None) Process(sym complex128, _ modem.Modulator) complex128 { return sym }

// DDPLL is a decision-directed phase-locked loop.
//
// For each symbol it
//  1. rotates the symbol by the current phase estimate θ,
//  2. decides which constellation point it most likely is (the "decision"),
//  3. measures the angle between the symbol and that point (the phase error),
//  4. nudges θ to shrink that error.
//
// Step 4 is a second-order loop filter. Alpha corrects the phase directly;
// Beta accumulates error into a frequency term ν so a constant frequency
// offset is tracked with no steady-state lag:
//
//	ν ← ν + β·e
//	θ ← θ + α·e + ν
//
// Larger gains lock faster but let more noise through. Because the error is
// measured against decisions, the loop only works while most decisions are
// right, which is why it starts from the preamble's estimate rather than
// from zero.
type DDPLL struct {
	Alpha, Beta float64
	theta, nu   float64
}

// NewDDPLL returns a loop with gains suited to the packet lengths here.
func NewDDPLL() *DDPLL { return &DDPLL{Alpha: 0.01, Beta: 0.0001} }

func (p *DDPLL) Process(sym complex128, m modem.Modulator) complex128 {
	y := sym * cmplx.Rect(1, -p.theta)
	d := m.Modulate(m.Demodulate([]complex128{y}))[0]
	e := cmplx.Phase(y * cmplx.Conj(d))
	p.nu += p.Beta * e
	p.theta = math.Remainder(p.theta+p.Alpha*e+p.nu, 2*math.Pi)
	return y
}
