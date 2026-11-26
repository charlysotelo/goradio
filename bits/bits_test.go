package bits

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestPackUnpackRoundTrip(t *testing.T) {
	data := []byte{0x00, 0xFF, 0xA5, 0x3C}
	if got := Pack(Unpack(data)); !bytes.Equal(got, data) {
		t.Fatalf("round trip: got %x want %x", got, data)
	}
	if got := Unpack([]byte{0xA0}); !bytes.Equal(got, []byte{1, 0, 1, 0, 0, 0, 0, 0}) {
		t.Fatalf("Unpack(0xA0) = %v", got)
	}
}

func TestRandomIsBalanced(t *testing.T) {
	b := Random(100000, rand.New(rand.NewSource(1)))
	ones := 0
	for _, v := range b {
		ones += int(v)
	}
	if ones < 49000 || ones > 51000 {
		t.Fatalf("expected about half ones, got %d of %d", ones, len(b))
	}
}
