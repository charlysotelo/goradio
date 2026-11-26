package channel

import (
	"math"
	"math/rand"

	"github.com/charlysotelo/goradio/dsp"
)

// FreqOffset spins the signal by a constant frequency, modelling a
// transmitter and receiver whose oscillators disagree. Offset is in cycles
// per sample: with 8 samples per symbol, 0.001 is 0.8% of the symbol rate.
// For scale, two 20 ppm crystals at 2.4 GHz can be 96 kHz apart, which is
// about 10% of a 1 Msym/s symbol rate, so real receivers first do a coarse
// correction in hardware and leave software a smaller residual like this.
type FreqOffset struct {
	CyclesPerSample float64
}

func (f FreqOffset) Apply(in []complex128) []complex128 {
	return dsp.Rotate(in, 2*math.Pi*f.CyclesPerSample, 0)
}

// Delay shifts the signal later by a possibly fractional number of samples,
// keeping the output the same length as the input (the tail falls off).
// Fractional delays are what make timing recovery necessary: the receiver's
// sample clock does not line up with the transmitter's symbol boundaries.
type Delay struct {
	Samples float64
}

// delayTaps is the length of the fractional-delay filter; longer is more
// accurate and slower.
const delayTaps = 31

func (d Delay) Apply(in []complex128) []complex128 {
	whole := math.Floor(d.Samples)
	frac := d.Samples - whole
	f := dsp.FIR{Taps: dsp.FractionalDelay(frac, delayTaps)}
	y := f.Filter(in)
	// The filter adds Delay() samples of its own; drop them and add the
	// integer part instead.
	shift := int(whole) - f.Delay()
	out := make([]complex128, len(in))
	for n := range out {
		if j := n - shift; j >= 0 && j < len(y) {
			out[n] = y[j]
		}
	}
	return out
}

// RayleighBlock multiplies each block passed to Apply by a fresh random
// complex gain h with E[|h|²] = 1, whose real and imaginary parts are
// independent Gaussians. That is the classic model of a signal reaching the
// receiver over many scattered paths with no line of sight: they add with
// random phases, so the total amplitude follows a Rayleigh distribution.
//
// Most of the time |h| is near 1, but sometimes the paths nearly cancel and
// the packet arrives 10 or 20 dB weaker (a "deep fade"). Averaged over many
// packets, fading costs far more than its average power suggests. That is
// the motivation for diversity, coding and retransmission.
//
// "Block" means the gain is constant within one call, modelling a channel
// that changes slowly compared with a packet.
type RayleighBlock struct {
	Rng *rand.Rand
}

func (r RayleighBlock) Apply(in []complex128) []complex128 {
	s := 1 / math.Sqrt2
	h := complex(s*r.Rng.NormFloat64(), s*r.Rng.NormFloat64())
	return Gain{G: h}.Apply(in)
}
