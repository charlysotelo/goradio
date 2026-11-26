// Package detect finds packets in a stream of received samples.
//
// The receiver has no idea when a packet starts: before it there is only
// noise. So every packet begins with a preamble, a fixed pattern both ends
// know. The receiver slides the pattern along the incoming samples and, at
// each position, measures how well they match (cross-correlation). Where a
// packet starts, the match is strong; elsewhere it is close to zero, provided
// the pattern has good autocorrelation, that is, it doesn't resemble shifted
// copies of itself. Maximal-length sequences (m-sequences) are the classic
// choice for exactly that reason.
//
// The correlation peak tells us more than where the packet is. Its complex
// value is the channel's gain: its angle is the phase rotation the channel
// applied, and its magnitude is the amplitude. Dividing the rest of the
// packet by that gain undoes both, which matters for QPSK and 16-QAM, where
// the phase and amplitude carry the bits.
//
// With a frequency offset the constellation spins during the preamble, and a
// single long correlation would add up vectors pointing in different
// directions and partly cancel. So the correlator splits the preamble into
// segments, correlates each one separately and adds their magnitudes. The
// angle between consecutive segments' results also measures the spin rate:
// that is the frequency offset estimate.
package detect

import (
	"math"
	"math/cmplx"
)

// Detection is one packet found in a sample stream.
type Detection struct {
	Index  int        // sample index where the preamble starts
	Frac   float64    // fractional refinement of Index, in (−0.5, 0.5)
	Ref    float64    // sample position the Gain refers to (preamble centre)
	Gain   complex128 // channel gain (amplitude and phase) at sample Ref
	CFO    float64    // frequency offset in radians per sample
	Metric float64    // normalised correlation, 0 (no match) .. 1 (perfect)
}

// Start is the refined preamble start position, Index + Frac.
func (d Detection) Start() float64 { return float64(d.Index) + d.Frac }

// Correct undoes the channel for a sample x taken at position pos, using the
// gain and frequency offset this detection measured: it removes the spin
// accumulated since Ref and divides by the gain.
func (d Detection) Correct(x complex128, pos float64) complex128 {
	return x * cmplx.Rect(1, -d.CFO*(pos-d.Ref)) / d.Gain
}

// Interp reads r at a fractional position by linear interpolation between
// the two nearest samples. With several samples per symbol the waveform is
// smooth enough that a straight line between neighbours is a good
// approximation; better interpolators (cubic, polyphase) are a drop-in
// upgrade.
func Interp(r []complex128, pos float64) complex128 {
	i := int(pos)
	if pos < 0 {
		i = int(pos) - 1
	}
	f := pos - float64(i)
	switch {
	case i < 0:
		return r[0]
	case i+1 >= len(r):
		return r[len(r)-1]
	}
	return r[i] + complex(f, 0)*(r[i+1]-r[i])
}

// Detector finds preambles in a block of samples.
type Detector interface {
	Detect(samples []complex128) []Detection
	// Len is the preamble length in samples, so callers know where the
	// header starts: Index + Len().
	Len() int
}

// MSequence63 returns a maximal-length ±1 sequence of length 2^6−1 = 63 from
// the LFSR x^6 + x^5 + 1, as BPSK symbols.
func MSequence63() []complex128 {
	state := byte(0x3F)
	out := make([]complex128, 63)
	for i := range out {
		bit := (state>>5 ^ state>>4) & 1 // taps 6 and 5
		state = (state<<1 | bit) & 0x3F
		out[i] = complex(float64(2*int(bit)-1), 0)
	}
	return out
}

// Correlator detects a known preamble by normalised cross-correlation.
type Correlator struct {
	Preamble []complex128
	// SPS is samples per symbol. The preamble's symbols are compared with
	// samples SPS apart, so after a matched filter the correlation peaks at
	// the best sampling instant: this is also our symbol timing estimate.
	SPS int
	// Segments splits the preamble for frequency-offset tolerance and
	// estimation (see the package comment). 1 disables both. With S
	// segments of length L/S symbols, offsets up to ±S/(2L) cycles per
	// symbol can be measured without ambiguity.
	Segments int
	// Threshold on the normalised metric. 0.5 means "at least half the
	// received energy in this window looks like the preamble". Lower finds
	// weaker packets but raises false alarms on pure noise.
	Threshold float64
}

// NewCorrelator returns a correlator for preamble with sensible defaults
// for one sample per symbol.
func NewCorrelator(preamble []complex128) *Correlator {
	return &Correlator{Preamble: preamble, SPS: 1, Segments: 3, Threshold: 0.5}
}

func (c *Correlator) Len() int { return len(c.Preamble) * max(c.SPS, 1) }

// at evaluates the detector at sample offset n. It returns the metric and,
// only when wantEst is set, the gain and frequency offset estimates.
//
// For segment s covering preamble symbols k in [a, b):
//
//	corr_s = Σ r[n + k·sps]·conj(p[k])
//
// and the metric is
//
//	(Σ_s |corr_s|)² / (Σ_k |r[n + k·sps]|² · Σ_k |p[k]|²)
//
// which is at most 1 (Cauchy–Schwarz) and reaches 1 only when the samples
// are a scaled, possibly spinning, copy of the preamble.
func (c *Correlator) at(r []complex128, n float64, wantEst bool) (metric float64, gain complex128, cfo float64) {
	sps, L := max(c.SPS, 1), len(c.Preamble)
	S := max(c.Segments, 1)
	var wEnergy, pEnergy, sumAbs float64
	corrs := make([]complex128, S)
	sample := func(k int) complex128 {
		if n == float64(int(n)) {
			return r[int(n)+k*sps]
		}
		return Interp(r, n+float64(k*sps))
	}
	for k, p := range c.Preamble {
		x := sample(k)
		corrs[k*S/L] += x * cmplx.Conj(p)
		wEnergy += sq(x)
		pEnergy += sq(p)
	}
	for _, cs := range corrs {
		sumAbs += cmplx.Abs(cs)
	}
	metric = sumAbs * sumAbs / (wEnergy*pEnergy + 1e-30)
	if !wantEst {
		return metric, 0, 0
	}

	// Frequency offset: average the rotation from one segment to the next.
	// Summing the products (instead of averaging angles) weights stronger
	// segments more and avoids wrap-around trouble.
	var turn complex128
	for s := 1; s < S; s++ {
		turn += corrs[s] * cmplx.Conj(corrs[s-1])
	}
	segSamples := float64(L) / float64(S) * float64(sps)
	if S > 1 {
		cfo = cmplx.Phase(turn) / segSamples
	}

	// Gain: correlate again with the spin removed, so all symbols add up
	// coherently. The phase is referenced to the preamble's centre sample,
	// not its start: any error in the frequency estimate then tilts the
	// phase equally in both directions and cancels out of the gain.
	var g complex128
	mid := (L - 1) / 2 * sps
	for k, p := range c.Preamble {
		g += sample(k) * cmplx.Rect(1, -cfo*float64(k*sps-mid)) * cmplx.Conj(p)
	}
	return metric, g / complex(pEnergy, 0), cfo
}

// refOffset is where, relative to Index, the gain estimate is referenced.
func (c *Correlator) refOffset() int { return (len(c.Preamble) - 1) / 2 * max(c.SPS, 1) }

// Detect scans samples and returns one Detection per preamble found. When
// the metric crosses the threshold, it keeps searching for one preamble
// length to land on the true peak, then moves on.
//
// The peak is then refined below one sample by fitting a parabola through
// the metric at the peak and its two neighbours. At 8 samples per symbol,
// sampling up to half a sample (1/16 symbol) off the ideal instant leaks
// enough inter-symbol interference to cost 16-QAM about a dB; the
// refinement recovers most of that.
func (c *Correlator) Detect(r []complex128) []Detection {
	span := c.Len() - max(c.SPS, 1) + 1 // samples covered by one evaluation
	if len(r) < span {
		return nil
	}
	var out []Detection
	bestN, bestM := -1, 0.0
	flush := func() {
		frac := 0.0
		if c.SPS > 1 && bestN > 0 && bestN+1+span <= len(r) {
			ml, _, _ := c.at(r, float64(bestN-1), false)
			mr, _, _ := c.at(r, float64(bestN+1), false)
			if den := ml - 2*bestM + mr; den < 0 {
				frac = math.Max(-0.5, math.Min(0.5, 0.5*(ml-mr)/den))
			}
		}
		start := float64(bestN) + frac
		_, g, f := c.at(r, start, true)
		out = append(out, Detection{Index: bestN, Frac: frac, Ref: start + float64(c.refOffset()), Gain: g, CFO: f, Metric: bestM})
		bestN = -1
	}
	for n := 0; n+span <= len(r); n++ {
		m, _, _ := c.at(r, float64(n), false)
		if m >= c.Threshold && (bestN < 0 || m > bestM) {
			bestN, bestM = n, m
		}
		if bestN >= 0 && n >= bestN+c.Len() {
			flush()
		}
	}
	if bestN >= 0 {
		flush()
	}
	return out
}

func sq(z complex128) float64 { return real(z)*real(z) + imag(z)*imag(z) }
