// Package modem maps bits to complex baseband symbols and back.
//
// A digital modulation scheme is just a lookup table (the "constellation")
// from groups of k bits to points in the complex plane. The real part is the
// in-phase (I) component and the imaginary part the quadrature (Q) component.
// A real radio would multiply I by cos(2πft) and Q by sin(2πft) to put the
// signal on a carrier; in a baseband simulation we skip that step and work
// directly with the complex numbers, which is mathematically equivalent.
//
// Every constellation here is scaled so the average symbol energy
// Es = E[|s|²] is 1. That convention lets the channel package compute noise
// power from the SNR without knowing which modulation is in use.
//
// # Adding a scheme
//
// Implement Modulator in a new file and register it from an init function:
//
//	func init() { Register("8psk", func() Modulator { return PSK8{} }) }
//
// It then shows up in Names(), New("8psk") and every command's -mod flag.
// Implementing the optional Theory interface as well lets cmd/bersim print
// the textbook curve next to the measurement, and the shared tests in
// modem_test.go check round trip, unit energy and Gray coding automatically.
package modem

import (
	"fmt"
	"sort"
	"strings"
)

// Modulator converts between bits (one per byte, values 0 or 1) and symbols.
type Modulator interface {
	// Name is a short identifier such as "qpsk".
	Name() string
	// BitsPerSymbol is k = log2(M) for an M-point constellation.
	BitsPerSymbol() int
	// Modulate maps bits to symbols. len(bits) must be a multiple of
	// BitsPerSymbol().
	Modulate(bits []byte) []complex128
	// Demodulate makes a hard decision for each received symbol, picking the
	// nearest constellation point, and returns the bits it stands for.
	Demodulate(symbols []complex128) []byte
}

// Theory is an optional interface for schemes with a known closed-form bit
// error rate over AWGN. ebN0 is a linear ratio, not dB.
type Theory interface {
	TheoreticalBER(ebN0 float64) float64
}

// registry maps a scheme's name to a function that builds it. A factory (not
// a shared instance) is stored so that schemes with internal state, such as
// a differential encoder, start fresh for every user.
var registry = map[string]func() Modulator{}

// Register makes a scheme available by name. It panics on a duplicate name,
// because that is always a programming mistake.
func Register(name string, factory func() Modulator) {
	name = strings.ToLower(name)
	if _, dup := registry[name]; dup {
		panic("modem: Register called twice for " + name)
	}
	registry[name] = factory
}

// New builds a registered scheme by name (case insensitive).
func New(name string) (Modulator, error) {
	f, ok := registry[strings.ToLower(name)]
	if !ok {
		return nil, fmt.Errorf("unknown modulation %q (have %s)", name, strings.Join(Names(), ", "))
	}
	return f(), nil
}

// Names lists registered schemes, ordered by bits per symbol and then name.
func Names() []string {
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		ki, kj := registry[names[i]]().BitsPerSymbol(), registry[names[j]]().BitsPerSymbol()
		if ki != kj {
			return ki < kj
		}
		return names[i] < names[j]
	})
	return names
}

// All builds one instance of every registered scheme, in Names() order.
func All() []Modulator {
	var out []Modulator
	for _, n := range Names() {
		m, _ := New(n)
		out = append(out, m)
	}
	return out
}

// checkLen panics with a helpful message when the bit count does not fill a
// whole number of symbols. Callers are expected to pad before modulating.
func checkLen(m Modulator, bits []byte) {
	if len(bits)%m.BitsPerSymbol() != 0 {
		panic(fmt.Sprintf("%s: %d bits is not a multiple of %d", m.Name(), len(bits), m.BitsPerSymbol()))
	}
}

// bipolar maps bit 0 to -1 and bit 1 to +1. This is the building block of
// BPSK and of each axis of QPSK.
func bipolar(b byte) float64 {
	return float64(2*int(b) - 1)
}

// slice returns the bit a bipolar value most likely carried: 1 if positive.
func slice(x float64) byte {
	if x > 0 {
		return 1
	}
	return 0
}
