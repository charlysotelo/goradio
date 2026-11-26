package dsp

import "math"

// FIR is a finite impulse response filter: each output sample is a weighted
// sum of the last len(Taps) input samples,
//
//	y[n] = Σ_k Taps[k] · x[n−k]
//
// which is the convolution of x with Taps. Every filter in goradio (pulse
// shaping, matched filtering, fractional delay) is one of these with
// different taps.
type FIR struct {
	Taps []float64
}

// Filter returns the full convolution of x with the taps, of length
// len(x)+len(Taps)−1. A symmetric filter delays the signal by
// (len(Taps)−1)/2 samples; Delay reports that.
func (f FIR) Filter(x []complex128) []complex128 {
	if len(x) == 0 || len(f.Taps) == 0 {
		return nil
	}
	out := make([]complex128, len(x)+len(f.Taps)-1)
	// Loop over taps on the outside: for each tap, add a scaled, shifted
	// copy of the whole input. Same result as the formula, friendlier to the
	// CPU cache.
	for k, h := range f.Taps {
		if h == 0 {
			continue
		}
		hc := complex(h, 0)
		for n, v := range x {
			out[n+k] += hc * v
		}
	}
	return out
}

// Delay is the group delay of a symmetric (linear-phase) FIR, in samples.
func (f FIR) Delay() int { return (len(f.Taps) - 1) / 2 }

// Upsample inserts sps−1 zeros after every sample. Followed by a pulse-shaping
// filter, this turns one value per symbol into a smooth waveform with sps
// samples per symbol.
func Upsample(x []complex128, sps int) []complex128 {
	out := make([]complex128, len(x)*sps)
	for i, v := range x {
		out[i*sps] = v
	}
	return out
}

// RRC returns root-raised-cosine filter taps spanning span symbols at sps
// samples per symbol, normalised to unit energy (Σ h² = 1).
//
// Why this shape: sending rectangular pulses (what step 1 implicitly did)
// makes the spectrum a sinc that spreads energy far into neighbouring
// channels. A raised-cosine pulse is band-limited to (1+β)/2 × the symbol
// rate, yet still crosses zero at every other symbol instant, so symbols
// don't interfere with each other when sampled at the right moment (the
// Nyquist ISI criterion). β, the roll-off, trades bandwidth (small β) for
// tolerance to timing error (large β); 0.35 is a common choice.
//
// We split the raised cosine into two halves, a "root" at the transmitter
// and an identical one at the receiver. The receiver's half is then the
// matched filter, which maximises SNR at the sampling instant, and the two
// together make the full raised cosine with its zero-ISI property.
func RRC(beta float64, sps, span int) []float64 {
	n := span*sps + 1
	taps := make([]float64, n)
	mid := float64(n-1) / 2
	var energy float64
	for i := range taps {
		t := (float64(i) - mid) / float64(sps) // time in symbol periods
		var h float64
		switch {
		case t == 0:
			h = 1 - beta + 4*beta/math.Pi
		case beta > 0 && math.Abs(math.Abs(4*beta*t)-1) < 1e-9:
			// The general formula is 0/0 at t = ±1/(4β); this is its limit.
			h = beta / math.Sqrt2 * ((1+2/math.Pi)*math.Sin(math.Pi/(4*beta)) + (1-2/math.Pi)*math.Cos(math.Pi/(4*beta)))
		default:
			num := math.Sin(math.Pi*t*(1-beta)) + 4*beta*t*math.Cos(math.Pi*t*(1+beta))
			den := math.Pi * t * (1 - (4*beta*t)*(4*beta*t))
			h = num / den
		}
		taps[i] = h
		energy += h * h
	}
	norm := 1 / math.Sqrt(energy)
	for i := range taps {
		taps[i] *= norm
	}
	return taps
}

// FractionalDelay returns taps that delay a signal by frac of a sample
// (0 ≤ frac < 1), plus a fixed (n−1)/2 samples, using a Hann-windowed sinc.
// The ideal fractional delay is a sinc shifted by frac; windowing truncates
// it to n taps without much ripple.
func FractionalDelay(frac float64, n int) []float64 {
	taps := make([]float64, n)
	mid := float64(n-1) / 2
	var sum float64
	for i := range taps {
		x := float64(i) - mid - frac
		s := 1.0
		if x != 0 {
			s = math.Sin(math.Pi*x) / (math.Pi * x)
		}
		w := 0.5 + 0.5*math.Cos(2*math.Pi*x/float64(n))
		taps[i] = s * w
		sum += taps[i]
	}
	for i := range taps {
		taps[i] /= sum // unity gain at DC
	}
	return taps
}
