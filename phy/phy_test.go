package phy

import (
	"bytes"
	"math/cmplx"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/channel"
)

// Three packets with different modulations, separated by silence, through a
// rotating, attenuating, noisy channel, must all come out intact.
func TestLinkRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	cfg := DefaultConfig()
	tx, rx := &TX{Config: cfg}, &RX{Config: cfg}

	var stream []complex128
	var sent [][]byte
	for i, scheme := range cfg.Schemes {
		data := make([]byte, 100+50*i)
		rng.Read(data)
		b, err := tx.Burst(data, scheme, byte(i))
		if err != nil {
			t.Fatal(err)
		}
		stream = append(stream, make([]complex128, 200+rng.Intn(300))...)
		stream = append(stream, b...)
		sent = append(sent, data)
	}
	stream = append(stream, make([]complex128, 100)...)

	ch := channel.Chain(channel.Gain{G: cmplx.Rect(0.5, 2.0)}, channel.NewAWGNFromEsN0(30, rng) /* 24 dB after the 0.5 gain */)
	got := rx.Receive(ch.Apply(stream))

	if len(got) != len(sent) {
		t.Fatalf("received %d packets, want %d", len(got), len(sent))
	}
	for i := range sent {
		if got[i].Err != nil || !bytes.Equal(got[i].Data, sent[i]) || got[i].Seq != byte(i) {
			t.Errorf("packet %d: err=%v seq=%d match=%v", i, got[i].Err, got[i].Seq, bytes.Equal(got[i].Data, sent[i]))
		}
	}
}

func TestUnknownScheme(t *testing.T) {
	tx := &TX{Config: DefaultConfig()}
	if _, err := tx.Burst([]byte("x"), "nope", 0); err == nil {
		t.Fatal("expected error")
	}
}
