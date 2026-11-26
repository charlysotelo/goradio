// Package bits holds small helpers for working with bit streams.
//
// Throughout goradio a "bit" is stored as one byte holding 0 or 1. That wastes
// memory, but it keeps the DSP code readable: bits[i] is simply bit i, with no
// shifting and masking. Pack and Unpack convert to and from ordinary bytes at
// the edges of the system (e.g. when a frame's payload comes from a TAP device).
package bits

import "math/rand"

// Random returns n uniformly random bits drawn from rng.
func Random(n int, rng *rand.Rand) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(rng.Intn(2))
	}
	return out
}

// Unpack expands bytes into bits, most significant bit first.
// Unpack([]byte{0xA0}) == []byte{1,0,1,0,0,0,0,0}.
func Unpack(data []byte) []byte {
	out := make([]byte, 0, len(data)*8)
	for _, b := range data {
		for i := 7; i >= 0; i-- {
			out = append(out, (b>>uint(i))&1)
		}
	}
	return out
}

// Pack is the inverse of Unpack. If len(bits) is not a multiple of 8 the last
// byte is padded with zeros on the right.
func Pack(bits []byte) []byte {
	out := make([]byte, (len(bits)+7)/8)
	for i, b := range bits {
		out[i/8] |= (b & 1) << uint(7-i%8)
	}
	return out
}

// CountErrors returns how many positions differ between a and b. It compares
// only the overlapping prefix, so callers should pass equal-length slices.
func CountErrors(a, b []byte) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	errs := 0
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			errs++
		}
	}
	return errs
}
