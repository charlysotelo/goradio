package frame

import (
	"errors"
	"fmt"

	"github.com/charlysotelo/goradio/bits"
)

// A packet on the air looks like this:
//
//	┌──────────┬────────────────────────┬──────────────────────────────┐
//	│ preamble │ header (always BPSK)   │ payload (chosen modulation)  │
//	│ 63 syms  │ len·scheme·seq·CRC-16  │ scrambled(data + CRC-32)     │
//	└──────────┴────────────────────────┴──────────────────────────────┘
//
// The preamble is a known pattern the receiver searches for (see package
// detect). The header is sent with BPSK, the most robust scheme, because the
// receiver must decode it before it knows which modulation the payload uses.
// The header has its own small CRC so a corrupted length is caught before we
// try to read a bogus number of payload symbols.

// HeaderBits is the number of header bits on the air: 16-bit payload length,
// 8-bit scheme ID, 8-bit sequence number, 16-bit CRC.
const HeaderBits = 48

// MaxPayload is the largest payload the 16-bit length field can describe.
const MaxPayload = 0xFFFF

// Header is the decoded packet header.
type Header struct {
	Length int  // payload length in bytes, excluding the CRC-32
	Scheme byte // index into the Schemes table shared by both ends
	Seq    byte // sequence number, also seeds the scrambler
}

// Errors the deframer can report, so callers can count them separately.
var (
	ErrHeaderCRC  = errors.New("header CRC mismatch")
	ErrPayloadCRC = errors.New("payload CRC mismatch")
)

// EncodeHeader returns the 48 header bits.
func EncodeHeader(h Header) []byte {
	raw := []byte{byte(h.Length >> 8), byte(h.Length), h.Scheme, h.Seq}
	c := CRC16(raw)
	return bits.Unpack(append(raw, byte(c>>8), byte(c)))
}

// DecodeHeader parses 48 header bits and checks the CRC.
func DecodeHeader(b []byte) (Header, error) {
	if len(b) != HeaderBits {
		return Header{}, fmt.Errorf("header: got %d bits, want %d", len(b), HeaderBits)
	}
	raw := bits.Pack(b)
	if CRC16(raw[:4]) != uint16(raw[4])<<8|uint16(raw[5]) {
		return Header{}, ErrHeaderCRC
	}
	return Header{Length: int(raw[0])<<8 | int(raw[1]), Scheme: raw[2], Seq: raw[3]}, nil
}

// PayloadBits appends a CRC-32 to data, expands it to bits and scrambles them.
// The result is ready to pad and modulate.
func PayloadBits(data []byte, s Scrambler) []byte {
	c := CRC32(data)
	withCRC := append(append([]byte(nil), data...), byte(c>>24), byte(c>>16), byte(c>>8), byte(c))
	b := bits.Unpack(withCRC)
	s.Scramble(b)
	return b
}

// PayloadBitLen is how many bits PayloadBits produces for n bytes of data.
func PayloadBitLen(n int) int { return (n + 4) * 8 }

// ParsePayload undoes PayloadBits on exactly PayloadBitLen(n) received bits
// and verifies the CRC-32. b is modified in place.
func ParsePayload(b []byte, s Scrambler) ([]byte, error) {
	s.Scramble(b)
	raw := bits.Pack(b)
	n := len(raw) - 4
	data, tail := raw[:n], raw[n:]
	got := uint32(tail[0])<<24 | uint32(tail[1])<<16 | uint32(tail[2])<<8 | uint32(tail[3])
	if CRC32(data) != got {
		return data, ErrPayloadCRC
	}
	return data, nil
}
