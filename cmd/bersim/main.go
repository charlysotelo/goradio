// Command bersim measures bit error rate versus Eb/N0 over an AWGN channel and
// prints it next to the theoretical value.
//
// This is step 1 of goradio: the whole transmit → channel → receive chain at
// one sample per symbol, with no framing or synchronisation yet. If the
// measured and theoretical columns agree, the modulator, the noise model and
// the demodulator are all correct.
//
// Usage:
//
//	go run ./cmd/bersim                       # all schemes, 0..12 dB
//	go run ./cmd/bersim -mod qam16 -max 16    # one scheme, wider range
//	go run ./cmd/bersim -csv > ber.csv        # for your own plotting
//	go run ./cmd/bersim -svg ber.svg          # ready-made log-scale plot
package main

import (
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"time"

	"github.com/charlysotelo/goradio/bits"
	"github.com/charlysotelo/goradio/channel"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/viz"
)

func main() {
	modName := flag.String("mod", "all", "modulation: "+strings.Join(modem.Names(), ", ")+" or all")
	minDB := flag.Float64("min", 0, "lowest Eb/N0 in dB")
	maxDB := flag.Float64("max", 12, "highest Eb/N0 in dB")
	step := flag.Float64("step", 1, "Eb/N0 step in dB")
	maxBits := flag.Int("bits", 10_000_000, "stop after this many bits per point")
	minErrs := flag.Int("errors", 200, "stop a point early once this many bit errors are seen")
	seed := flag.Int64("seed", time.Now().UnixNano(), "random seed")
	csv := flag.Bool("csv", false, "print CSV instead of a table")
	svgPath := flag.String("svg", "", "also write a BER plot to this SVG file")
	flag.Parse()

	mods := modem.All()
	if *modName != "all" {
		m, err := modem.New(*modName)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		mods = []modem.Modulator{m}
	}

	rng := rand.New(rand.NewSource(*seed))
	var plot []viz.Series // filled as we go when -svg is set
	if *csv {
		fmt.Println("modulation,ebn0_db,bits,errors,ber,theory")
	}
	for _, m := range mods {
		if !*csv {
			fmt.Printf("\n%s (%d bit/symbol)\n", m.Name(), m.BitsPerSymbol())
			fmt.Printf("%8s %12s %10s %12s %12s\n", "Eb/N0", "bits", "errors", "BER", "theory")
		}
		meas := viz.Series{Name: m.Name()}
		theo := viz.Series{Name: m.Name() + " theory", Dashed: true}
		for db := *minDB; db <= *maxDB+1e-9; db += *step {
			n, errs := runPoint(m, db, *maxBits, *minErrs, rng)
			ber := float64(errs) / float64(n)
			th := math.NaN() // printed as NaN when a scheme has no formula
			if t, ok := m.(modem.Theory); ok {
				th = t.TheoreticalBER(channel.DBToLinear(db))
			}
			if *csv {
				fmt.Printf("%s,%g,%d,%d,%g,%g\n", m.Name(), db, n, errs, ber, th)
			} else {
				fmt.Printf("%6.1f dB %12d %10d %12.3e %12.3e\n", db, n, errs, ber, th)
			}
			meas.X, meas.Y = append(meas.X, db), append(meas.Y, ber)
			theo.X, theo.Y = append(theo.X, db), append(theo.Y, th)
		}
		plot = append(plot, meas)
		if !math.IsNaN(theo.Y[0]) {
			plot = append(plot, theo)
		}
	}
	if *svgPath != "" {
		writePlot(*svgPath, plot)
	}
}

// writePlot saves the curves, giving a scheme's measurement and theory the
// same colour.
func writePlot(path string, series []viz.Series) {
	slot := map[string]int{}
	colour := func(s viz.Series) int {
		base := strings.TrimSuffix(s.Name, " theory")
		if _, ok := slot[base]; !ok {
			slot[base] = len(slot)
		}
		return slot[base]
	}
	svg := viz.BERPlotSVG("Bit error rate over AWGN", series, colour)
	if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "wrote", path)
}

// runPoint pushes random bits through modulate → AWGN → demodulate in blocks
// until it has seen enough errors for a stable estimate or hit the bit budget.
func runPoint(m modem.Modulator, ebN0dB float64, maxBits, minErrs int, rng *rand.Rand) (n, errs int) {
	const block = 100_000 // divisible by every BitsPerSymbol
	// Any channel.Channel works here; step 3 will chain impairments before
	// the noise.
	var ch channel.Channel = channel.NewAWGN(ebN0dB, m.BitsPerSymbol(), rng)
	for n < maxBits && errs < minErrs {
		tx := bits.Random(block, rng)
		rx := m.Demodulate(ch.Apply(m.Modulate(tx)))
		errs += bits.CountErrors(tx, rx)
		n += block
	}
	return n, errs
}
