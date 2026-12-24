// Package phy is the physical layer: it turns a payload (bytes) into a burst
// of IQ samples, and turns a stream of received IQ samples back into
// payloads. It wires together the pieces from the other packages:
//
//	TX: payload → frame (CRC, scramble) → modem → [preamble | header | payload]
//	    → upsample → RRC pulse shaping → samples
//	RX: samples → RRC matched filter → detect (find preamble: timing, gain,
//	    frequency offset) → correct → phase tracking → BPSK header
//	    → modem → frame (descramble, CRC) → payload
//
// Each piece is an interface (frame.Scrambler, detect.Detector,
// modem.Modulator, track.PhaseTracker, probe.Probe), so any of them can be
// swapped through Config or the TX/RX fields without touching this file.
package phy

import (
	"errors"
	"fmt"
	"math"

	"github.com/charlysotelo/goradio/detect"
	"github.com/charlysotelo/goradio/dsp"
	"github.com/charlysotelo/goradio/frame"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/probe"
	"github.com/charlysotelo/goradio/track"
)

// Config is everything both ends must agree on.
type Config struct {
	// Schemes maps the header's scheme ID (the index) to a modem name. Both
	// ends must use the same table; append to it, never reorder.
	Schemes []string
	// Preamble is the known pattern that starts every burst.
	Preamble []complex128
	// NewScrambler builds the scrambler for one packet from its sequence
	// number, so consecutive packets get different whitening.
	NewScrambler func(seq byte) frame.Scrambler

	// SPS is samples per symbol. 1 disables pulse shaping (step 2 style).
	SPS int
	// RollOff (β) and Span (in symbols) define the root-raised-cosine pulse.
	RollOff float64
	Span    int
}

// DefaultConfig is a sensible starting point: 8 samples per symbol with a
// β = 0.35 RRC pulse spanning 8 symbols.
func DefaultConfig() Config {
	return Config{
		Schemes:      []string{"bpsk", "qpsk", "qam16"},
		Preamble:     detect.MSequence63(),
		NewScrambler: func(seq byte) frame.Scrambler { return frame.LFSR{Seed: seq | 1} },
		SPS:          8,
		RollOff:      0.35,
		Span:         8,
	}
}

func (c Config) schemeID(name string) (byte, error) {
	for i, n := range c.Schemes {
		if n == name {
			return byte(i), nil
		}
	}
	return 0, fmt.Errorf("modulation %q is not in the scheme table %v", name, c.Schemes)
}

func (c Config) sps() int { return max(c.SPS, 1) }

// pulse returns the RRC filter, or nil at one sample per symbol.
func (c Config) pulse() *dsp.FIR {
	if c.sps() == 1 {
		return nil
	}
	return &dsp.FIR{Taps: dsp.RRC(c.RollOff, c.SPS, c.Span)}
}

// header is always BPSK so it can be read before the payload's scheme is known.
var header modem.Modulator = modem.BPSK{}

// TX builds bursts.
type TX struct {
	Config
	Probe probe.Probe // optional; sees "tx" bursts
}

// Burst returns the IQ samples for one packet.
func (t *TX) Burst(payload []byte, scheme string, seq byte) ([]complex128, error) {
	if len(payload) > frame.MaxPayload {
		return nil, fmt.Errorf("payload %d bytes exceeds %d", len(payload), frame.MaxPayload)
	}
	id, err := t.schemeID(scheme)
	if err != nil {
		return nil, err
	}
	m, err := modem.New(scheme)
	if err != nil {
		return nil, err
	}

	pb := frame.PayloadBits(payload, t.NewScrambler(seq))
	pb = pad(pb, m.BitsPerSymbol())

	syms := append([]complex128(nil), t.Preamble...)
	syms = append(syms, header.Modulate(frame.EncodeHeader(frame.Header{Length: len(payload), Scheme: id, Seq: seq}))...)
	syms = append(syms, m.Modulate(pb)...)

	burst := syms
	if f := t.pulse(); f != nil {
		// Upsampling leaves sps−1 zeros between symbols; the RRC filter
		// fills them in with a smooth, band-limited waveform.
		burst = f.Filter(dsp.Upsample(syms, t.SPS))
	}
	if t.Probe != nil {
		t.Probe.Observe("tx", burst)
	}
	return burst, nil
}

// pad appends zero bits so len is a multiple of k.
func pad(b []byte, k int) []byte {
	for len(b)%k != 0 {
		b = append(b, 0)
	}
	return b
}

// Packet is one received packet, or a failed attempt at one.
type Packet struct {
	frame.Header
	Data   []byte
	Start  int     // sample index of the preamble (after the matched filter)
	Metric float64 // detector confidence
	CFO    float64 // estimated frequency offset, cycles per symbol
	Err    error   // nil, or why the packet was dropped
}

// ErrTruncated means the stream ended before the packet did.
var ErrTruncated = errors.New("burst truncated")

// RX decodes packets from a sample stream.
type RX struct {
	Config
	// Detector defaults to a segmented correlator on Config.Preamble.
	Detector detect.Detector
	// NewTracker builds a phase tracker for each packet; defaults to a
	// decision-directed PLL. Return track.None{} to disable tracking.
	NewTracker func() track.PhaseTracker
	// Probe optionally sees "rx" (raw input), "mf-eq" (the packet's matched
	// filter waveform with gain and frequency offset removed, which is what
	// an eye diagram should be drawn from) and "rx-eq" (payload symbols after
	// all corrections).
	Probe probe.Probe
}

// Receive finds and decodes every packet in samples. Packets whose header or
// payload fail their CRC are returned with Err set, so callers can count
// failures by kind.
func (r *RX) Receive(samples []complex128) []Packet {
	if r.Detector == nil {
		c := detect.NewCorrelator(r.Preamble)
		c.SPS = r.sps()
		r.Detector = c
	}
	if r.NewTracker == nil {
		r.NewTracker = func() track.PhaseTracker { return track.NewDDPLL() }
	}
	if r.Probe != nil {
		r.Probe.Observe("rx", samples)
	}

	// Matched filter: the same RRC as the transmitter. It rejects noise
	// outside the signal's band and completes the raised-cosine pulse, so
	// sampling once per symbol at the right instant has no ISI.
	mf := samples
	if f := r.pulse(); f != nil {
		mf = f.Filter(samples)
	}

	var out []Packet
	busyUntil := 0 // ignore detections inside a packet we already decoded
	for _, d := range r.Detector.Detect(mf) {
		if d.Index < busyUntil {
			continue
		}
		p, end := r.decodeAt(mf, d)
		out = append(out, p)
		if p.Err == nil {
			busyUntil = end
		}
	}
	return out
}

// eyeSymbols is how many symbols of each packet the "mf-eq" probe shows.
const eyeSymbols = 256

// decodeAt decodes one packet whose preamble starts at d.Index and returns
// it along with the sample index just past its end.
//
// The correlator picked d.Index as the sample with the strongest match, so
// symbols are read every sps samples from there, refined to a fraction of a
// sample by interpolation: that is the timing recovery. It assumes both ends'
// sample clocks run at the same rate; tracking clock drift over long packets
// would need a timing loop such as Gardner or Mueller–Muller.
func (r *RX) decodeAt(s []complex128, d detect.Detection) (Packet, int) {
	sps := r.sps()
	p := Packet{Start: d.Index, Metric: d.Metric, CFO: d.CFO * float64(sps) / (2 * math.Pi)}
	pos := d.Start() + float64(r.Detector.Len()) // first header sample, fractional
	pt := r.NewTracker()

	// symbols reads n symbols starting at position from, interpolating
	// between samples for the fractional timing, undoing the channel gain and
	// frequency offset measured on the preamble, and then letting the phase
	// tracker remove what is left.
	symbols := func(from float64, n int, m modem.Modulator) []complex128 {
		out := make([]complex128, n)
		for i := range out {
			at := from + float64(i*sps)
			out[i] = pt.Process(d.Correct(detect.Interp(s, at), at), m)
		}
		return out
	}
	fits := func(from float64, n int) bool { return int(from)+(n-1)*sps+1 < len(s) }

	if !fits(pos, frame.HeaderBits) {
		p.Err = ErrTruncated
		return p, len(s)
	}
	h, err := frame.DecodeHeader(header.Demodulate(symbols(pos, frame.HeaderBits, header)))
	if err != nil {
		p.Err = err
		return p, int(pos)
	}
	p.Header = h
	pos += float64(frame.HeaderBits * sps)

	if int(h.Scheme) >= len(r.Schemes) {
		p.Err = fmt.Errorf("unknown scheme ID %d", h.Scheme)
		return p, int(pos)
	}
	m, err := modem.New(r.Schemes[h.Scheme])
	if err != nil {
		p.Err = err
		return p, int(pos)
	}
	nbits := frame.PayloadBitLen(h.Length)
	nsym := (nbits + m.BitsPerSymbol() - 1) / m.BitsPerSymbol()
	if !fits(pos, nsym) {
		p.Err = ErrTruncated
		return p, len(s)
	}
	syms := symbols(pos, nsym, m)
	if r.Probe != nil {
		r.Probe.Observe("rx-eq", syms)
		// The corrected waveform, starting on a symbol instant so the eye
		// diagram lines up. Only the start of the packet: this waveform has
		// not been through the phase tracker, so in a long packet the small
		// leftover frequency error would turn it and smear the eye shut.
		wave := make([]complex128, min(nsym, eyeSymbols)*sps)
		for i := range wave {
			at := pos + float64(i)
			wave[i] = d.Correct(detect.Interp(s, at), at)
		}
		r.Probe.Observe("mf-eq", wave)
	}
	b := m.Demodulate(syms)[:nbits] // drop the padding
	p.Data, p.Err = frame.ParsePayload(b, r.NewScrambler(h.Seq))
	return p, int(pos) + nsym*sps
}
