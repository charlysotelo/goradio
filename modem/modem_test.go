package modem

import (
	"bytes"
	"math"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/bits"
	"github.com/charlysotelo/goradio/channel"
)

func TestRegistry(t *testing.T) {
	if got := Names(); len(got) < 3 || got[0] != "bpsk" {
		t.Fatalf("Names() = %v", got)
	}
	if _, err := New("QPSK"); err != nil {
		t.Fatal(err)
	}
	if _, err := New("nope"); err == nil {
		t.Fatal("expected error for unknown scheme")
	}
}

// The tests below loop over All(), so a newly registered scheme is checked
// automatically.

// Without noise, demodulation must return exactly the bits we sent.
func TestNoiselessRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, m := range All() {
		tx := bits.Random(4000, rng)
		if rx := m.Demodulate(m.Modulate(tx)); !bytes.Equal(tx, rx) {
			t.Errorf("%s: %d bit errors without noise", m.Name(), bits.CountErrors(tx, rx))
		}
	}
}

// Every constellation must be normalised to average symbol energy 1.
func TestUnitEnergy(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for _, m := range All() {
		syms := m.Modulate(bits.Random(400000, rng))
		var e float64
		for _, s := range syms {
			e += real(s)*real(s) + imag(s)*imag(s)
		}
		e /= float64(len(syms))
		if math.Abs(e-1) > 0.01 {
			t.Errorf("%s: average energy %.4f, want 1", m.Name(), e)
		}
	}
}

// Nearest points must differ in exactly one bit (Gray coding).
func TestGrayCoding(t *testing.T) {
	for _, m := range All() {
		k := m.BitsPerSymbol()
		var pts []complex128
		var labels [][]byte
		for v := 0; v < 1<<k; v++ {
			b := make([]byte, k)
			for i := range b {
				b[i] = byte(v>>(k-1-i)) & 1
			}
			pts = append(pts, m.Modulate(b)[0])
			labels = append(labels, b)
		}
		// Minimum distance between any two points.
		dmin := math.Inf(1)
		for i := range pts {
			for j := i + 1; j < len(pts); j++ {
				dmin = math.Min(dmin, cabs(pts[i]-pts[j]))
			}
		}
		for i := range pts {
			for j := i + 1; j < len(pts); j++ {
				if cabs(pts[i]-pts[j]) < dmin*1.01 && bits.CountErrors(labels[i], labels[j]) != 1 {
					t.Errorf("%s: neighbours %v and %v differ in more than one bit", m.Name(), labels[i], labels[j])
				}
			}
		}
	}
}

// The simulated BER over AWGN should land close to the theoretical curve.
func TestBERMatchesTheory(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	const ebN0dB = 6.0
	for _, m := range All() {
		tx := bits.Random(400000, rng)
		ch := channel.NewAWGN(ebN0dB, m.BitsPerSymbol(), rng)
		rx := m.Demodulate(ch.Apply(m.Modulate(tx)))
		got := float64(bits.CountErrors(tx, rx)) / float64(len(tx))
		th, ok := m.(Theory)
		if !ok {
			continue // no closed form to compare against
		}
		want := th.TheoreticalBER(channel.DBToLinear(ebN0dB))
		if math.Abs(got-want)/want > 0.15 {
			t.Errorf("%s at %.0f dB: BER %.3g, theory %.3g", m.Name(), ebN0dB, got, want)
		}
	}
}

func cabs(z complex128) float64 { return math.Hypot(real(z), imag(z)) }
