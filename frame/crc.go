// Package frame turns a payload into the exact bit sequence sent over the
// air, and back: error-detecting checksums, a scrambler, and the packet
// layout (preamble, header, payload).
package frame

// A CRC (cyclic redundancy check) treats the message as one huge binary
// polynomial and divides it by a fixed "generator" polynomial, using XOR in
// place of subtraction. The remainder is the checksum. The receiver does the
// same division; if its remainder differs, the packet was corrupted. A 32-bit
// CRC catches every burst error up to 32 bits long and all but about one in
// 4 billion random corruptions.
//
// Both CRCs below are computed one byte at a time with a 256-entry table:
// the table holds the remainder for every possible top byte, so each input
// byte costs one lookup and one XOR instead of eight shift/XOR steps.

// crc32Table is built for the reflected IEEE 802.3 polynomial 0xEDB88320
// (Ethernet, zip, PNG all use this one).
var crc32Table = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i)
		for k := 0; k < 8; k++ {
			if c&1 == 1 {
				c = c>>1 ^ 0xEDB88320
			} else {
				c >>= 1
			}
		}
		t[i] = c
	}
	return
}()

// CRC32 returns the IEEE CRC-32 of data (same result as hash/crc32).
func CRC32(data []byte) uint32 {
	c := ^uint32(0) // start with all ones so leading zero bytes still count
	for _, b := range data {
		c = crc32Table[byte(c)^b] ^ c>>8
	}
	return ^c
}

// CRC16 returns the CRC-16/CCITT-FALSE of data (polynomial 0x1021, initial
// value 0xFFFF). It protects the short header, where 32 bits would be a lot
// of overhead.
func CRC16(data []byte) uint16 {
	c := uint16(0xFFFF)
	for _, b := range data {
		c ^= uint16(b) << 8
		for k := 0; k < 8; k++ {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}
