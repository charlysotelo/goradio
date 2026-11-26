// Package channel simulates what happens to a signal between the transmit and
// receive antennas.
//
// Every model implements the Channel interface, so impairments can be stacked
// with Chain. A realistic link in step 3 will look something like
//
//	ch := channel.Chain(fading, freqOffset, awgn)
//
// Put AWGN last: thermal noise is added in the receiver, after the signal has
// travelled through the air.
//
// # Adding an impairment
//
// Write a type with an Apply method in a new file of this package (for
// example cfo.go for carrier frequency offset) and give it a constructor.
// Apply must not modify its input, so the same transmitted burst can be
// pushed through several channels for comparison.
package channel

import "math"

// Channel transforms a block of complex baseband samples.
type Channel interface {
	// Apply returns the received samples for the transmitted samples in.
	// It must not modify in.
	Apply(in []complex128) []complex128
}

// Chain applies channels in order: the output of each feeds the next.
func Chain(stages ...Channel) Channel { return chain(stages) }

type chain []Channel

func (c chain) Apply(in []complex128) []complex128 {
	out := in
	for _, st := range c {
		out = st.Apply(out)
	}
	if len(c) == 0 { // honour "must not modify in" even for an empty chain
		out = append([]complex128(nil), in...)
	}
	return out
}

// Ideal is a perfect channel: the receiver gets exactly what was sent.
// It is handy for tests and as a baseline.
type Ideal struct{}

func (Ideal) Apply(in []complex128) []complex128 { return append([]complex128(nil), in...) }

// DBToLinear converts a power ratio in decibels to a plain ratio.
// 10 dB → 10, 3 dB → about 2, 0 dB → 1.
func DBToLinear(db float64) float64 {
	return math.Pow(10, db/10)
}
