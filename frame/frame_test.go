package frame

import (
	"bytes"
	"hash/crc32"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/bits"
)

func TestCRC32MatchesStdlib(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 300; n += 37 {
		d := make([]byte, n)
		rng.Read(d)
		if CRC32(d) != crc32.ChecksumIEEE(d) {
			t.Fatalf("len %d: CRC32 differs from hash/crc32", n)
		}
	}
}

func TestCRC16KnownValue(t *testing.T) {
	// The standard check value for CRC-16/CCITT-FALSE.
	if got := CRC16([]byte("123456789")); got != 0x29B1 {
		t.Fatalf("CRC16 = %#04x, want 0x29b1", got)
	}
}

func TestScramblerIsInvolutionAndPeriodic(t *testing.T) {
	zeros := make([]byte, 254)
	LFSR{Seed: 0x5D}.Scramble(zeros) // scrambling zeros exposes the sequence
	for i := 0; i < 127; i++ {
		if zeros[i] != zeros[i+127] {
			t.Fatal("sequence should repeat every 127 bits")
		}
	}
	b := bits.Random(500, rand.New(rand.NewSource(2)))
	orig := append([]byte(nil), b...)
	s := LFSR{Seed: 9}
	s.Scramble(b)
	if bytes.Equal(b, orig) {
		t.Fatal("scrambling changed nothing")
	}
	s.Scramble(b)
	if !bytes.Equal(b, orig) {
		t.Fatal("scrambling twice should restore the input")
	}
}

func TestHeaderAndPayloadRoundTrip(t *testing.T) {
	h := Header{Length: 1500, Scheme: 2, Seq: 77}
	hb := EncodeHeader(h)
	if got, err := DecodeHeader(hb); err != nil || got != h {
		t.Fatalf("header round trip: %+v, %v", got, err)
	}
	hb[3] ^= 1
	if _, err := DecodeHeader(hb); err != ErrHeaderCRC {
		t.Fatalf("flipped bit: err = %v, want ErrHeaderCRC", err)
	}

	data := []byte("hello, air")
	pb := PayloadBits(data, LFSR{Seed: 77})
	if len(pb) != PayloadBitLen(len(data)) {
		t.Fatalf("payload bits %d, want %d", len(pb), PayloadBitLen(len(data)))
	}
	cp := append([]byte(nil), pb...)
	if got, err := ParsePayload(cp, LFSR{Seed: 77}); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("payload round trip: %q, %v", got, err)
	}
	pb[10] ^= 1
	if _, err := ParsePayload(pb, LFSR{Seed: 77}); err != ErrPayloadCRC {
		t.Fatalf("flipped bit: err = %v, want ErrPayloadCRC", err)
	}
}
