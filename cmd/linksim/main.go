// Command linksim sends whole packets through the simulated channel and
// reports how many arrive intact: the packet error rate (PER).
//
// Unlike bersim, the receiver is not told where packets start or what the
// channel did. Each burst is dropped into a stream at a random position,
// between stretches of pure noise, with a random phase, a random frequency
// offset and a random fractional timing offset (step 3), and optionally
// Rayleigh fading. The receiver must find it with the preamble correlator,
// estimate and undo all of that, track the residual phase, read the header
// and check the CRCs.
//
//	go run ./cmd/linksim                            # sweep Eb/N0 for qpsk
//	go run ./cmd/linksim -mod qam16 -min 6 -max 16
//	go run ./cmd/linksim -fading -max 30 -step 3    # Rayleigh fading
//	go run ./cmd/linksim -scope localhost:8080 -ebn0 8   # watch it live
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"math/cmplx"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/charlysotelo/goradio/channel"
	"github.com/charlysotelo/goradio/detect"
	"github.com/charlysotelo/goradio/frame"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/phy"
	"github.com/charlysotelo/goradio/probe"
	"github.com/charlysotelo/goradio/track"
	"github.com/charlysotelo/goradio/viz"
)

type opts struct {
	mod      string
	length   int
	packets  int
	minDB    float64
	maxDB    float64
	step     float64
	seed     int64
	scope    string
	ebN0     float64
	fixPhase bool
	sps      int
	beta     float64
	cfo      float64
	fading   bool
	noPLL    bool
}

func main() {
	var o opts
	flag.StringVar(&o.mod, "mod", "qpsk", "payload modulation")
	flag.IntVar(&o.length, "len", 200, "payload bytes per packet")
	flag.IntVar(&o.packets, "packets", 2000, "packets per Eb/N0 point")
	flag.Float64Var(&o.minDB, "min", 0, "lowest Eb/N0 in dB")
	flag.Float64Var(&o.maxDB, "max", 12, "highest Eb/N0 in dB")
	flag.Float64Var(&o.step, "step", 1, "Eb/N0 step in dB")
	flag.Int64Var(&o.seed, "seed", time.Now().UnixNano(), "random seed")
	flag.StringVar(&o.scope, "scope", "", "serve a live scope at this address instead of sweeping")
	flag.Float64Var(&o.ebN0, "ebn0", 8, "Eb/N0 in dB for -scope mode")
	flag.BoolVar(&o.fixPhase, "nophase", false, "channel applies no phase rotation")
	flag.IntVar(&o.sps, "sps", 8, "samples per symbol (1 = no pulse shaping, as in step 2)")
	flag.Float64Var(&o.beta, "beta", 0.35, "RRC roll-off")
	flag.Float64Var(&o.cfo, "cfo", 0.01, "max |frequency offset| as a fraction of the symbol rate (random per packet)")
	flag.BoolVar(&o.fading, "fading", false, "Rayleigh block fading (new random gain per packet)")
	flag.BoolVar(&o.noPLL, "nopll", false, "receiver skips phase tracking")
	noEq := flag.Bool("noeq", false, "receiver skips gain/phase correction (see phaseblind.go)")
	flag.Parse()
	if *noEq {
		equalise = false
	}

	m, err := modem.New(o.mod)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if o.scope != "" {
		runScope(o, m)
		return
	}
	sweep(o, m)
}

// equalise is cleared by -noeq to show what happens without phase correction.
var equalise = true

// result counts what happened to the packets at one Eb/N0.
type result struct {
	sent, ok, missed, hdrErr, crcErr, other int
}

func (r result) per() float64 { return 1 - float64(r.ok)/float64(r.sent) }

// runPoint sends packets one at a time and classifies each outcome.
func runPoint(o opts, m modem.Modulator, ebN0dB float64, rng *rand.Rand, p probe.Probe) result {
	cfg := phy.DefaultConfig()
	cfg.SPS, cfg.RollOff = o.sps, o.beta
	tx := &phy.TX{Config: cfg, Probe: p}
	c := detect.NewCorrelator(cfg.Preamble)
	c.SPS = max(o.sps, 1)
	var det detect.Detector = c
	if !equalise {
		// Pretend the channel did nothing; the receiver still finds the
		// packet but reads rotated symbols.
		det = phaseBlind{det}
	}
	rx := &phy.RX{Config: cfg, Detector: det, Probe: p}
	if o.noPLL {
		rx.NewTracker = func() track.PhaseTracker { return track.None{} }
	}
	var r result
	for i := 0; i < o.packets; i++ {
		data := make([]byte, o.length)
		rng.Read(data)
		burst, err := tx.Burst(data, m.Name(), byte(i))
		if err != nil {
			log.Fatal(err)
		}

		// Silence of random length before and after: the receiver does not
		// know where the burst is.
		sps := max(o.sps, 1)
		stream := make([]complex128, (50+rng.Intn(400))*sps)
		stream = append(stream, burst...)
		stream = append(stream, make([]complex128, (50+rng.Intn(400))*sps)...)

		phase := rng.Float64() * 2 * math.Pi
		if o.fixPhase {
			phase = 0
		}
		cfo := (2*rng.Float64() - 1) * o.cfo / float64(sps) // cycles per sample
		stages := []channel.Channel{
			channel.Delay{Samples: rng.Float64() * float64(sps)}, // off-grid timing
			channel.FreqOffset{CyclesPerSample: cfo},
			channel.Gain{G: cmplx.Rect(1, phase)},
		}
		if o.fading {
			stages = append(stages, channel.RayleighBlock{Rng: rng})
		}
		// AWGN last: noise is added in the receiver. Its per-sample power is
		// set so that, after the unit-energy matched filter, the symbol SNR
		// is exactly the requested Eb/N0 times bits per symbol.
		stages = append(stages, channel.NewAWGN(ebN0dB, m.BitsPerSymbol(), rng))
		ch := channel.Chain(stages...)
		rxd := ch.Apply(stream)
		pkts := rx.Receive(rxd)

		r.sent++
		switch {
		case len(pkts) == 0:
			r.missed++
		case pkts[0].Err == nil && bytes.Equal(pkts[0].Data, data):
			r.ok++
		case errors.Is(pkts[0].Err, frame.ErrHeaderCRC):
			r.hdrErr++
		case errors.Is(pkts[0].Err, frame.ErrPayloadCRC):
			r.crcErr++
		default:
			r.other++
		}
	}
	return r
}

func sweep(o opts, m modem.Modulator) {
	rng := rand.New(rand.NewSource(o.seed))
	payloadBits := frame.PayloadBitLen(o.length)
	fmt.Printf("%s payload, %d bytes (+4 CRC), %d packets per point, %d samples/symbol, CFO up to ±%g of symbol rate, fading=%v\n",
		m.Name(), o.length, o.packets, o.sps, o.cfo, o.fading)
	fmt.Printf("%8s %8s %8s %8s %8s %8s %10s %12s\n", "Eb/N0", "ok", "missed", "hdr-err", "crc-err", "other", "PER", "PER if BER")
	for db := o.minDB; db <= o.maxDB+1e-9; db += o.step {
		r := runPoint(o, m, db, rng, nil)
		// Reference: if bit errors were independent at the theoretical BER,
		// a packet survives only if every payload bit does. (Not meaningful
		// with fading, where the SNR differs from packet to packet.)
		ref := math.NaN()
		if t, ok := m.(modem.Theory); ok && !o.fading {
			ref = 1 - math.Pow(1-t.TheoreticalBER(channel.DBToLinear(db)), float64(payloadBits))
		}
		fmt.Printf("%6.1f dB %8d %8d %8d %8d %8d %10.3e %12.3e\n", db, r.ok, r.missed, r.hdrErr, r.crcErr, r.other, r.per(), ref)
	}
}

// runScope runs the link forever and serves the scope.
func runScope(o opts, m modem.Modulator) {
	var mu sync.Mutex
	ebN0, mod := o.ebN0, m
	var last result

	hub := probe.NewHub(4096)
	srv := viz.NewServer(hub)
	srv.SetViews("tx", viz.ViewSpectrum, viz.ViewTime, viz.ViewEye)
	srv.SetViews("rx", viz.ViewConstellation, viz.ViewSpectrum)
	srv.SetViews("mf-eq", viz.ViewEye, viz.ViewTime)
	srv.SetViews("rx-eq", viz.ViewConstellation)
	srv.SetSPS("tx", o.sps)
	srv.SetSPS("mf-eq", o.sps)
	srv.AddControl(viz.Control{
		Name: "modulation", Options: modem.Names(),
		Get: func() string { mu.Lock(); defer mu.Unlock(); return mod.Name() },
		Set: func(v string) error {
			nm, err := modem.New(v)
			if err == nil {
				mu.Lock()
				mod = nm
				mu.Unlock()
			}
			return err
		},
	})
	srv.AddControl(viz.Control{
		Name: "Eb/N0 dB", Min: -2, Max: 20, Step: 0.5,
		Get: func() string { mu.Lock(); defer mu.Unlock(); return strconv.FormatFloat(ebN0, 'f', 1, 64) },
		Set: func(v string) error {
			f, err := strconv.ParseFloat(v, 64)
			if err == nil {
				mu.Lock()
				ebN0 = f
				mu.Unlock()
			}
			return err
		},
	})
	srv.AddStat("PER", func() string { mu.Lock(); defer mu.Unlock(); return fmt.Sprintf("%.3f", last.per()) })
	srv.AddStat("missed", func() string { mu.Lock(); defer mu.Unlock(); return strconv.Itoa(last.missed) })
	srv.AddStat("hdr-err", func() string { mu.Lock(); defer mu.Unlock(); return strconv.Itoa(last.hdrErr) })
	srv.AddStat("crc-err", func() string { mu.Lock(); defer mu.Unlock(); return strconv.Itoa(last.crcErr) })

	go func() {
		rng := rand.New(rand.NewSource(o.seed))
		po := o
		po.packets = 20 // stats over a rolling batch of 20 packets
		for range time.Tick(200 * time.Millisecond) {
			mu.Lock()
			db, mm := ebN0, mod
			mu.Unlock()
			r := runPoint(po, mm, db, rng, hub)
			mu.Lock()
			last = r
			mu.Unlock()
		}
	}()
	log.Printf("scope running at http://%s", o.scope)
	log.Fatal(http.ListenAndServe(o.scope, srv))
}
