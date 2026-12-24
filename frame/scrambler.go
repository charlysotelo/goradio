package frame

// Scrambler whitens a bit stream so it looks random on the air, then undoes
// that at the receiver.
//
// Why bother? Real payloads are full of long runs (zero padding, repeated
// bytes). Long runs of identical symbols put spikes in the spectrum and, in
// step 3, starve the timing-recovery loop of the symbol transitions it locks
// onto. XORing with a pseudo-random sequence fixes both, and because XOR is
// its own inverse, the same operation descrambles.
type Scrambler interface {
	// Scramble XORs bits in place with the scrambler's sequence. Calling it
	// twice with the same state restores the original bits.
	Scramble(bits []byte)
}

// LFSR is an additive scrambler built from a linear feedback shift register,
// the same design as IEEE 802.11a/g: polynomial x^7 + x^4 + 1, which cycles
// through all 127 non-zero 7-bit states before repeating.
//
// Each step XORs register bits 7 and 4 (the "taps") to make a new bit. That
// bit is both shifted into the register and XORed onto the data. The receiver
// runs an identical register from the same seed, produces the same sequence,
// and XORs it off again.
type LFSR struct {
	Seed byte // 7-bit starting state; must be non-zero
}

func (l LFSR) Scramble(bits []byte) {
	state := l.Seed & 0x7F
	if state == 0 {
		state = 0x7F // an all-zero register would output zeros forever
	}
	for i := range bits {
		fb := (state>>6 ^ state>>3) & 1 // taps at positions 7 and 4
		state = (state<<1 | fb) & 0x7F
		bits[i] ^= fb
	}
}
