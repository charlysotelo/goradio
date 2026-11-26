// Command scope runs the step 1 link continuously and shows it live in a
// browser: what leaves the transmitter, what arrives after the noisy channel,
// and what the transmitted symbols look like on a real carrier.
//
//	go run ./cmd/scope            # then open http://localhost:8080
//	go run ./cmd/scope -addr :9000 -mod qam16 -ebn0 12
//
// Modulation and Eb/N0 can be changed from the page while it runs. The page
// also prints the live bit error rate so you can connect the picture (how
// fuzzy the clouds are) to the number.
package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/charlysotelo/goradio/bits"
	"github.com/charlysotelo/goradio/channel"
	"github.com/charlysotelo/goradio/dsp"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/probe"
	"github.com/charlysotelo/goradio/viz"
)

// settings is shared between the simulation loop and the web controls.
type settings struct {
	mu   sync.Mutex
	mod  modem.Modulator
	ebN0 float64
	ber  float64
}

func main() {
	addr := flag.String("addr", "localhost:8080", "listen address")
	modName := flag.String("mod", "qpsk", "initial modulation")
	ebN0 := flag.Float64("ebn0", 10, "initial Eb/N0 in dB")
	symbols := flag.Int("symbols", 2048, "symbols per block")
	flag.Parse()

	m, err := modem.New(*modName)
	if err != nil {
		log.Fatal(err)
	}
	st := &settings{mod: m, ebN0: *ebN0}

	hub := probe.NewHub(4096)
	srv := viz.NewServer(hub)
	srv.SetViews("tx", viz.ViewConstellation, viz.ViewTime)
	srv.SetViews("rx", viz.ViewConstellation, viz.ViewSpectrum, viz.ViewTime)
	srv.SetViews("tx-passband", viz.ViewTime)
	addControls(srv, st)

	go simulate(st, hub, *symbols)

	log.Printf("scope running at http://%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, srv))
}

// simulate is the whole step 1 link in a loop, with probes at each stage.
func simulate(st *settings, p probe.Probe, nsym int) {
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	for range time.Tick(100 * time.Millisecond) {
		st.mu.Lock()
		m, ebN0 := st.mod, st.ebN0
		st.mu.Unlock()

		tx := bits.Random(nsym*m.BitsPerSymbol(), rng)
		syms := m.Modulate(tx)
		p.Observe("tx", syms)

		// A short stretch on a carrier: 8 symbols, 32 samples each, 2 cycles
		// per symbol. Stored as complex with zero Q so it fits the probe.
		pb := dsp.Upconvert(syms[:8], 32, 2)
		pbc := make([]complex128, len(pb))
		for i, v := range pb {
			pbc[i] = complex(v, 0)
		}
		p.Observe("tx-passband", pbc)

		var ch channel.Channel = channel.NewAWGN(ebN0, m.BitsPerSymbol(), rng)
		rxSyms := ch.Apply(syms)
		p.Observe("rx", rxSyms)

		rx := m.Demodulate(rxSyms)
		ber := float64(bits.CountErrors(tx, rx)) / float64(len(tx))
		st.mu.Lock()
		st.ber = 0.8*st.ber + 0.2*ber // smooth so the number is readable
		st.mu.Unlock()
	}
}

func addControls(srv *viz.Server, st *settings) {
	srv.AddControl(viz.Control{
		Name:    "modulation",
		Options: modem.Names(),
		Get:     func() string { st.mu.Lock(); defer st.mu.Unlock(); return st.mod.Name() },
		Set: func(v string) error {
			m, err := modem.New(v)
			if err != nil {
				return err
			}
			st.mu.Lock()
			st.mod, st.ber = m, 0
			st.mu.Unlock()
			return nil
		},
	})
	srv.AddControl(viz.Control{
		Name: "Eb/N0 dB", Min: -2, Max: 20, Step: 0.5,
		Get: func() string { st.mu.Lock(); defer st.mu.Unlock(); return strconv.FormatFloat(st.ebN0, 'f', 1, 64) },
		Set: func(v string) error {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return err
			}
			st.mu.Lock()
			st.ebN0 = f
			st.mu.Unlock()
			return nil
		},
	})
	srv.AddStat("BER", func() string {
		st.mu.Lock()
		defer st.mu.Unlock()
		return fmt.Sprintf("%.2e", st.ber)
	})
}
