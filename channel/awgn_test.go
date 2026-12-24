package channel

import (
	"math"
	"math/rand"
	"testing"
)

// The measured noise power should match N0.
func TestAWGNPower(t *testing.T) {
	c := NewAWGNFromEsN0(10, rand.New(rand.NewSource(1))) // N0 = 0.1
	zeros := make([]complex128, 200000)
	var p float64
	for _, n := range c.Apply(zeros) {
		p += real(n)*real(n) + imag(n)*imag(n)
	}
	p /= float64(len(zeros))
	if math.Abs(p-0.1)/0.1 > 0.02 {
		t.Fatalf("noise power %.4f, want 0.1", p)
	}
}

func TestChainOrderAndIdeal(t *testing.T) {
	in := []complex128{1, 2, 3}
	out := Chain(Ideal{}, Ideal{}).Apply(in)
	for i := range in {
		if out[i] != in[i] {
			t.Fatalf("ideal chain changed sample %d: %v", i, out[i])
		}
	}
	out[0] = 99
	if in[0] != 1 {
		t.Fatal("chain output aliases its input")
	}
}

func TestDelayIntegerAndFraction(t *testing.T) {
	in := make([]complex128, 64)
	in[10] = 1
	out := Delay{Samples: 5}.Apply(in)
	if math.Abs(real(out[15])-1) > 1e-9 {
		t.Fatalf("integer delay: out[15] = %v", out[15])
	}
	out = Delay{Samples: 5.5}.Apply(in)
	if math.Abs(real(out[15])-real(out[16])) > 1e-9 || real(out[15]) < 0.5 {
		t.Fatalf("half-sample delay should split the impulse evenly: %v %v", out[15], out[16])
	}
}
