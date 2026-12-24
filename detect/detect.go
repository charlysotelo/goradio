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
package detect

import "math"

// Detection is one packet found in a sample stream.
type Detection struct {
	Index  int        // sample index where the preamble starts
	Gain   complex128 // estimated channel gain (amplitude and phase)
	Metric float64    // normalised correlation, 0 (no match) .. 1 (perfect)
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
	// Threshold on the normalised metric. 0.5 means "at least half the
	// received energy in this window looks like the preamble". Lower finds
	// weaker packets but raises false alarms on pure noise.
	Threshold float64
}

// NewCorrelator returns a correlator for preamble with a sensible threshold.
func NewCorrelator(preamble []complex128) *Correlator {
	return &Correlator{Preamble: preamble, Threshold: 0.5}
}

func (c *Correlator) Len() int { return len(c.Preamble) }

// Detect scans samples and returns one Detection per preamble found.
//
// For each offset n it computes
//
//	corr(n)   = Σ r[n+k]·conj(p[k])
//	metric(n) = |corr(n)|² / (Σ|r[n+k]|² · Σ|p[k]|²)
//
// The metric is a squared cosine similarity: 1 when the window is an exact
// scaled copy of the preamble, about 1/L for random noise. Dividing by the
// window's energy makes it independent of signal strength. When the metric
// crosses the threshold we keep searching for one preamble length to land on
// the true peak, then jump past it.
func (c *Correlator) Detect(r []complex128) []Detection {
	L := len(c.Preamble)
	if len(r) < L {
		return nil
	}
	var pEnergy float64
	for _, p := range c.Preamble {
		pEnergy += real(p)*real(p) + imag(p)*imag(p)
	}
	// Running window energy, updated in O(1) per step.
	var wEnergy float64
	for k := 0; k < L; k++ {
		wEnergy += sq(r[k])
	}
	at := func(n int) (complex128, float64) {
		var corr complex128
		for k, p := range c.Preamble {
			corr += r[n+k] * complex(real(p), -imag(p))
		}
		return corr, sq(corr) / (wEnergy*pEnergy + 1e-30)
	}

	var out []Detection
	var best *Detection
	for n := 0; n+L <= len(r); n++ {
		if n > 0 {
			wEnergy += sq(r[n+L-1]) - sq(r[n-1])
			wEnergy = math.Max(wEnergy, 0) // guard against rounding drift
		}
		corr, m := at(n)
		switch {
		case best == nil && m >= c.Threshold:
			best = &Detection{Index: n, Gain: corr / complex(pEnergy, 0), Metric: m}
		case best != nil && m > best.Metric:
			*best = Detection{Index: n, Gain: corr / complex(pEnergy, 0), Metric: m}
		}
		// Once we have searched a full preamble length past the first
		// crossing, the peak is settled.
		if best != nil && n >= best.Index+L {
			out = append(out, *best)
			best = nil
		}
	}
	if best != nil {
		out = append(out, *best)
	}
	return out
}

func sq(z complex128) float64 { return real(z)*real(z) + imag(z)*imag(z) }
