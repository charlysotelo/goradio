package phy

import (
	"bytes"
	"math/cmplx"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/channel"
)

// Three packets with different modulations, separated by silence, through a
// delayed, spinning, attenuating, noisy channel, must all come out intact.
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
		stream = append(stream, make([]complex128, 400+rng.Intn(800))...)
		stream = append(stream, b...)
		sent = append(sent, data)
	}
	stream = append(stream, make([]complex128, 400)...)

	// A rotating, attenuating channel with a frequency offset of ~1% of
	// the symbol rate and a timing offset of 3.37 samples.
	ch := channel.Chain(
		channel.Delay{Samples: 3.37},
		channel.FreqOffset{CyclesPerSample: 0.0012},
		channel.Gain{G: cmplx.Rect(0.5, 2.0)},
		channel.NewAWGNFromEsN0(30, rng), // 24 dB after the 0.5 gain
	)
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

// The step 2 configuration (one sample per symbol, no shaping) still works.
func TestOneSamplePerSymbol(t *testing.T) {
	cfg := DefaultConfig()
	cfg.SPS = 1
	tx, rx := &TX{Config: cfg}, &RX{Config: cfg}
	b, _ := tx.Burst([]byte("plain"), "qpsk", 3)
	stream := append(append(make([]complex128, 50), b...), make([]complex128, 50)...)
	got := rx.Receive(stream)
	if len(got) != 1 || got[0].Err != nil || string(got[0].Data) != "plain" {
		t.Fatalf("got %+v", got)
	}
}

func TestUnknownScheme(t *testing.T) {
	tx := &TX{Config: DefaultConfig()}
	if _, err := tx.Burst([]byte("x"), "nope", 0); err == nil {
		t.Fatal("expected error")
	}
}
