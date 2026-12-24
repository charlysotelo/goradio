// Command tapmodem joins two Linux network interfaces with the simulated
// radio link. Every Ethernet frame the kernel sends out of one is modulated,
// pushed through a noisy channel, demodulated and, if it survived, delivered
// to the other. Real programs can then talk over it: ping, ssh, iperf.
//
//	go build ./cmd/tapmodem
//	sudo ./tapmodem                                       # leave running
//	sudo ip netns exec goradio-a ping 10.77.0.2           # in another terminal
//
// Each interface goes in a network namespace of its own, goradio-a and
// goradio-b, which behave like two separate computers. That matters: with
// both addresses on one machine, Linux would notice that it owns the
// destination too and deliver the packets internally, never touching the
// radio.
//
// Turn the noise and modulation up and down at http://localhost:8080 while
// traffic flows. Prometheus metrics are at /metrics on the same address.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/charlysotelo/goradio/link"
	"github.com/charlysotelo/goradio/phy"
	"github.com/charlysotelo/goradio/probe"
	"github.com/charlysotelo/goradio/tap"
	"github.com/charlysotelo/goradio/viz"
)

type opts struct {
	ends    [2]end
	setup   bool
	http    string
	seed    int64
	link    link.Settings
	started func() // called once traffic can flow; used by the test
}

func main() {
	o := opts{ends: [2]end{
		{name: "goradio-a", cidr: "10.77.0.1/24"},
		{name: "goradio-b", cidr: "10.77.0.2/24"},
	}}
	flag.StringVar(&o.link.Scheme, "mod", "qpsk", "payload modulation")
	flag.Float64Var(&o.link.EbN0, "ebn0", 14, "Eb/N0 in dB")
	flag.Float64Var(&o.link.MaxCFO, "cfo", 0.01, "max |frequency offset| as a fraction of the symbol rate (random per packet)")
	flag.BoolVar(&o.link.Fading, "fading", false, "Rayleigh block fading (new random gain per packet)")
	flag.StringVar(&o.http, "http", "localhost:8080", "serve the scope and /metrics at this address (empty = off)")
	flag.Int64Var(&o.seed, "seed", time.Now().UnixNano(), "random seed")
	noSetup := flag.Bool("nosetup", false, "only create the interfaces; leave namespaces and addresses to you")
	flag.Parse()
	o.setup = !*noSetup

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		if errors.Is(err, os.ErrPermission) {
			err = fmt.Errorf("%w (creating interfaces needs root: try sudo)", err)
		}
		fmt.Fprintln(os.Stderr, "tapmodem:", err)
		os.Exit(1)
	}
}

// run bridges the two ends until ctx is cancelled, then cleans up.
func run(ctx context.Context, o opts) error {
	var devs [2]*tap.Device
	for i, e := range o.ends {
		d, err := tap.Open(e.name)
		if err != nil {
			return err
		}
		defer d.Close()
		devs[i] = d
	}
	if o.setup {
		for _, e := range o.ends {
			undo, err := e.setup()
			defer undo()
			if err != nil {
				return err
			}
		}
	}

	// Two independent links, one per direction. The scope watches the first.
	hub := probe.NewHub(4096)
	cfg := phy.DefaultConfig()
	ab, err := link.New(cfg, o.link, o.seed, hub)
	if err != nil {
		return err
	}
	ba, err := link.New(cfg, o.link, o.seed+1, nil)
	if err != nil {
		return err
	}
	links := []link.Named{{Name: "a_to_b", Link: ab}, {Name: "b_to_a", Link: ba}}

	// Listen before starting any traffic, so a busy port is an error at once.
	failed := make(chan error, 3)
	if o.http != "" {
		ln, err := net.Listen("tcp", o.http)
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: handler(hub, cfg, links)}
		defer srv.Close()
		go func() { failed <- srv.Serve(ln) }()
		log.Printf("scope at http://%s, metrics at http://%s/metrics", ln.Addr(), ln.Addr())
	}

	var wg sync.WaitGroup
	pump := func(l link.Named, dst, src *tap.Device) {
		defer wg.Done()
		// Writes fail while the interface is down. Like a real card with no
		// one listening, drop the frame and carry on, but say so once.
		var once sync.Once
		onDrop := func(err error) {
			if errors.Is(err, os.ErrClosed) {
				return // shutting down
			}
			once.Do(func() { log.Printf("%s: %s refused a frame: %v", l.Name, dst.Name, err) })
		}
		if err := l.Pump(dst, src, tap.MaxFrame, onDrop); err != nil {
			failed <- fmt.Errorf("%s: %w", l.Name, err)
		}
	}
	wg.Add(2)
	go pump(links[0], devs[1], devs[0])
	go pump(links[1], devs[0], devs[1])

	if o.setup {
		log.Printf("ready, try:  sudo ip netns exec %s ping %s", o.ends[0].name, o.ends[1].ip())
	} else {
		log.Printf("bridging %s and %s", o.ends[0].name, o.ends[1].name)
	}
	if o.started != nil {
		o.started()
	}

	select {
	case <-ctx.Done():
		err = nil
	case err = <-failed:
	}
	// Closing the devices wakes the pumps from Read.
	for _, d := range devs {
		d.Close()
	}
	wg.Wait()
	for _, l := range links {
		s := l.Stats()
		log.Printf("%s: %d sent, %d lost (%d missed, %d header CRC, %d payload CRC)", l.Name, s.Sent, s.Lost(), s.Missed, s.HeaderErr, s.PayloadErr)
	}
	return err
}

// handler serves the live scope, with controls that act on both directions,
// and the metrics.
func handler(hub *probe.Hub, cfg phy.Config, links []link.Named) http.Handler {
	srv := viz.NewServer(hub)
	srv.SetViews("tx", viz.ViewSpectrum, viz.ViewTime, viz.ViewEye)
	srv.SetViews("rx", viz.ViewConstellation, viz.ViewSpectrum)
	srv.SetViews("mf-eq", viz.ViewEye, viz.ViewTime)
	srv.SetViews("rx-eq", viz.ViewConstellation)
	srv.SetSPS("tx", cfg.SPS)
	srv.SetSPS("mf-eq", cfg.SPS)

	update := func(change func(*link.Settings)) error {
		for _, l := range links {
			if err := l.Update(change); err != nil {
				return err
			}
		}
		return nil
	}
	srv.AddControl(viz.Control{
		Name: "modulation", Options: cfg.Schemes,
		Get: func() string { return links[0].Settings().Scheme },
		Set: func(v string) error { return update(func(s *link.Settings) { s.Scheme = v }) },
	})
	srv.AddControl(viz.Control{
		Name: "Eb/N0 dB", Min: -2, Max: 20, Step: 0.5,
		Get: func() string { return strconv.FormatFloat(links[0].Settings().EbN0, 'f', 1, 64) },
		Set: func(v string) error {
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return err
			}
			return update(func(s *link.Settings) { s.EbN0 = f })
		},
	})
	for _, l := range links {
		srv.AddStat(l.Name+" sent", func() string { return strconv.FormatUint(l.Stats().Sent, 10) })
		srv.AddStat("lost", func() string { return strconv.FormatUint(l.Stats().Lost(), 10) })
	}

	mux := http.NewServeMux()
	mux.Handle("/", srv)
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		link.WriteMetrics(w, links...)
	})
	return mux
}
