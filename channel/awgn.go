// AWGN, additive white Gaussian noise, is the first and most fundamental
// channel model: every received sample is the transmitted sample plus an
// independent complex Gaussian random number. Thermal noise in a real receiver
// behaves almost exactly like this, which is why every textbook BER curve is
// drawn for an AWGN channel.

package channel

import (
	"math"
	"math/rand"
)

// AWGN adds complex Gaussian noise to symbols. It implements Channel.
type AWGN struct {
	// N0 is the noise power spectral density. With one sample per symbol it
	// is also the total noise power per complex sample: E[|n|²] = N0.
	N0  float64
	rng *rand.Rand
}

// NewAWGN builds an AWGN channel from a target Eb/N0 in dB.
//
// Eb/N0 is the energy per *bit* divided by the noise density. It is the fair
// way to compare schemes that carry different numbers of bits per symbol.
// The modem package normalises symbols to Es = 1, and each symbol carries
// bitsPerSymbol bits, so
//
//	Eb = Es / bitsPerSymbol = 1 / bitsPerSymbol
//	N0 = Eb / (Eb/N0)
func NewAWGN(ebN0dB float64, bitsPerSymbol int, rng *rand.Rand) *AWGN {
	eb := 1.0 / float64(bitsPerSymbol)
	return &AWGN{N0: eb / DBToLinear(ebN0dB), rng: rng}
}

// NewAWGNFromEsN0 builds an AWGN channel from a target symbol SNR (Es/N0) in
// dB. With Es = 1 this is simply N0 = 1 / (Es/N0).
func NewAWGNFromEsN0(esN0dB float64, rng *rand.Rand) *AWGN {
	return &AWGN{N0: 1 / DBToLinear(esN0dB), rng: rng}
}

// Apply returns a noisy copy of in; the input slice is left untouched.
//
// Complex noise is two independent real Gaussians, one for I and one for Q.
// The total power N0 is split evenly, so each has variance N0/2 and standard
// deviation sqrt(N0/2).
func (c *AWGN) Apply(in []complex128) []complex128 {
	sigma := math.Sqrt(c.N0 / 2)
	out := make([]complex128, len(in))
	for i, s := range in {
		out[i] = s + complex(sigma*c.rng.NormFloat64(), sigma*c.rng.NormFloat64())
	}
	return out
}
