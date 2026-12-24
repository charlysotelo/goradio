// Package link is a one-way simulated radio link that carries packets: bytes
// go in, are modulated, pass through a noisy channel, and come out the other
// end if the receiver managed to decode them.
//
// A two-way link is two of these, one per direction, each on its own
// frequency as far as the simulation is concerned (frequency-division
// duplex), so the two ends never collide.
//
// There is no retransmission. A packet that fails its CRC is simply gone, as
// on a bad cable, and it is up to TCP or the application to notice.
package link

import (
	"errors"
	"io"
	"math"
	"math/cmplx"
	"math/rand"
	"sync"
	"time"

	"github.com/charlysotelo/goradio/channel"
	"github.com/charlysotelo/goradio/frame"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/phy"
	"github.com/charlysotelo/goradio/probe"
)

// Settings are the knobs that can be turned while the link runs.
type Settings struct {
	Scheme string  // payload modulation, a name in phy.Config.Schemes
	EbN0   float64 // dB
	MaxCFO float64 // largest |frequency offset|, as a fraction of the symbol rate
	Fading bool    // Rayleigh block fading, a new gain for every packet
}

// Stats counts what happened to the packets sent so far.
// Sent = OK + Missed + HeaderErr + PayloadErr + Other.
type Stats struct {
	Sent       uint64 // packets transmitted
	OK         uint64 // decoded with a good CRC
	Missed     uint64 // preamble never detected
	HeaderErr  uint64 // header CRC failed
	PayloadErr uint64 // payload CRC failed
	Other      uint64 // anything else, such as a truncated burst

	SentBytes uint64 // payload bytes transmitted
	OKBytes   uint64 // payload bytes delivered

	Busy time.Duration // time spent simulating the radio
}

// Lost is the number of packets that did not make it.
func (s Stats) Lost() uint64 { return s.Sent - s.OK }

// Link is one direction of a radio link. Settings and Stats may be used from
// any goroutine; Send may not be called concurrently with itself.
type Link struct {
	cfg phy.Config
	tx  phy.TX
	rx  phy.RX
	rng *rand.Rand
	seq byte

	mu    sync.Mutex
	set   Settings
	stats Stats
}

// New returns a link. p optionally watches the signals; pass nil for none.
func New(cfg phy.Config, set Settings, seed int64, p probe.Probe) (*Link, error) {
	l := &Link{
		cfg: cfg,
		tx:  phy.TX{Config: cfg, Probe: p},
		rx:  phy.RX{Config: cfg, Probe: p},
		rng: rand.New(rand.NewSource(seed)),
	}
	return l, l.Update(func(s *Settings) { *s = set })
}

// Settings returns the current settings.
func (l *Link) Settings() Settings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.set
}

// Update changes the settings, effective from the next packet. Settings that
// make no sense are rejected and the old ones stay.
func (l *Link) Update(change func(*Settings)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.set
	change(&s)
	if math.IsNaN(s.EbN0) || math.IsInf(s.EbN0, 0) {
		return errors.New("link: Eb/N0 must be a finite number")
	}
	// A trial burst checks that the scheme exists and is in the table.
	if _, err := (&phy.TX{Config: l.cfg}).Burst(nil, s.Scheme, 0); err != nil {
		return err
	}
	l.set = s
	return nil
}

// Stats returns a snapshot of the counters.
func (l *Link) Stats() Stats {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats
}

// Send transmits data and returns what the receiver decoded, or ok = false if
// the packet was lost. An error means data could not be transmitted at all.
func (l *Link) Send(data []byte) (got []byte, ok bool, err error) {
	start := time.Now()
	set := l.Settings()
	burst, err := l.tx.Burst(data, set.Scheme, l.seq)
	if err != nil {
		return nil, false, err
	}
	m, err := modem.New(set.Scheme)
	if err != nil {
		return nil, false, err
	}
	l.seq++

	pkts := l.rx.Receive(l.air(set, m).Apply(l.surround(burst)))

	// The receiver may report a false detection as well as the real packet,
	// so take the first one that decoded.
	var fail error
	for _, p := range pkts {
		if p.Err == nil {
			got, ok = p.Data, true
			break
		}
		if fail == nil {
			fail = p.Err
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	st := &l.stats
	st.Sent++
	st.SentBytes += uint64(len(data))
	st.Busy += time.Since(start)
	switch {
	case ok:
		st.OK++
		st.OKBytes += uint64(len(got))
	case len(pkts) == 0:
		st.Missed++
	case errors.Is(fail, frame.ErrHeaderCRC):
		st.HeaderErr++
	case errors.Is(fail, frame.ErrPayloadCRC):
		st.PayloadErr++
	default:
		st.Other++
	}
	return got, ok, nil
}

// surround puts a short, random stretch of silence on both sides of a burst,
// so the receiver has to find it. A real receiver would listen all the time;
// simulating only the moments around a burst keeps an idle link free.
func (l *Link) surround(burst []complex128) []complex128 {
	sps := max(l.cfg.SPS, 1)
	before := (20 + l.rng.Intn(40)) * sps
	after := 40 * sps // room for the filters' tails and the channel's delay
	out := make([]complex128, before+len(burst)+after)
	copy(out[before:], burst)
	return out
}

// air builds the channel for one packet: a random timing offset, frequency
// offset and phase, optionally fading, and noise last.
func (l *Link) air(set Settings, m modem.Modulator) channel.Channel {
	sps := float64(max(l.cfg.SPS, 1))
	var stages []channel.Channel
	if l.cfg.SPS > 1 { // without oversampling the receiver can't undo a fractional delay
		stages = append(stages, channel.Delay{Samples: l.rng.Float64() * sps})
	}
	stages = append(stages,
		channel.FreqOffset{CyclesPerSample: (2*l.rng.Float64() - 1) * set.MaxCFO / sps},
		channel.Gain{G: cmplx.Rect(1, l.rng.Float64()*2*math.Pi)},
	)
	if set.Fading {
		stages = append(stages, channel.RayleighBlock{Rng: l.rng})
	}
	stages = append(stages, channel.NewAWGN(set.EbN0, m.BitsPerSymbol(), l.rng))
	return channel.Chain(stages...)
}

// Pump reads packets from src, sends each over the link and writes those that
// survive to dst, until src fails (for example because it was closed). Each
// Read must return one whole packet of at most maxPacket bytes, as a TAP
// device does. onDrop, if not nil, hears about packets dst refused, which a
// TAP device does while its interface is down.
func (l *Link) Pump(dst io.Writer, src io.Reader, maxPacket int, onDrop func(error)) error {
	buf := make([]byte, maxPacket)
	for {
		n, err := src.Read(buf)
		if err != nil {
			return err
		}
		got, ok, err := l.Send(buf[:n])
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if _, err := dst.Write(got); err != nil && onDrop != nil {
			onDrop(err)
		}
	}
}
