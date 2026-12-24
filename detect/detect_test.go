package detect

import (
	"math"
	"math/cmplx"
	"math/rand"
	"testing"

	"github.com/charlysotelo/goradio/channel"
)

func TestMSequenceAutocorrelation(t *testing.T) {
	p := MSequence63()
	// An m-sequence's periodic autocorrelation is L at shift 0 and −1 at
	// every other shift: the property that makes the peak unmistakable.
	for shift := 0; shift < 63; shift++ {
		var s float64
		for k := range p {
			s += real(p[k]) * real(p[(k+shift)%63])
		}
		want := -1.0
		if shift == 0 {
			want = 63
		}
		if s != want {
			t.Fatalf("shift %d: autocorrelation %v, want %v", shift, s, want)
		}
	}
}

func TestFindsPreambleAndGainInNoise(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	p := MSequence63()
	g := cmplx.Rect(0.8, 1.1) // attenuate and rotate by 1.1 rad
	stream := make([]complex128, 1000)
	starts := []int{137, 600}
	for _, s := range starts {
		for k, v := range p {
			stream[s+k] = v * g
		}
	}
	stream = channel.NewAWGNFromEsN0(3, rng).Apply(stream)

	d := NewCorrelator(p).Detect(stream)
	if len(d) != len(starts) {
		t.Fatalf("found %d preambles, want %d: %+v", len(d), len(starts), d)
	}
	for i, s := range starts {
		if d[i].Index != s {
			t.Errorf("detection %d at %d, want %d", i, d[i].Index, s)
		}
		if math.Abs(cmplx.Phase(d[i].Gain)-1.1) > 0.15 || math.Abs(cmplx.Abs(d[i].Gain)-0.8) > 0.1 {
			t.Errorf("gain estimate %v, want about %v", d[i].Gain, g)
		}
	}
}

func TestNoFalseAlarmsOnNoise(t *testing.T) {
	noise := channel.NewAWGNFromEsN0(0, rand.New(rand.NewSource(2))).Apply(make([]complex128, 200000))
	if d := NewCorrelator(MSequence63()).Detect(noise); len(d) != 0 {
		t.Fatalf("%d false alarms on pure noise", len(d))
	}
}

// With 8 samples per symbol and a frequency offset, the correlator must
// still find the preamble and measure the offset.
func TestFrequencyOffsetEstimate(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	p := MSequence63()
	const sps, start = 8, 300
	cfo := 2 * math.Pi * 0.0015 // radians per sample, ~1.2% of symbol rate
	stream := make([]complex128, 2000)
	for k, v := range p {
		stream[start+k*sps] = v // impulses; enough for the correlator
	}
	stream = channel.Chain(channel.FreqOffset{CyclesPerSample: 0.0015}, channel.Gain{G: cmplx.Rect(1, 0.4)}).Apply(stream)
	stream = channel.NewAWGNFromEsN0(20, rng).Apply(stream)

	c := NewCorrelator(p)
	c.SPS = sps
	d := c.Detect(stream)
	if len(d) != 1 || d[0].Index != start {
		t.Fatalf("detections %+v, want one at %d", d, start)
	}
	if math.Abs(d[0].CFO-cfo)/cfo > 0.05 {
		t.Fatalf("CFO estimate %.5f rad/sample, want %.5f", d[0].CFO, cfo)
	}
	// After correction, a preamble sample should come back to ±1.
	if z := d[0].Correct(stream[start+40*sps], float64(start+40*sps)); cmplx.Abs(z-p[40]) > 0.3 {
		t.Fatalf("corrected sample %v, want %v", z, p[40])
	}
}
