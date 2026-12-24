// Package phy is the physical layer: it turns a payload (bytes) into a burst
// of IQ samples, and turns a stream of received IQ samples back into
// payloads. It wires together the pieces from the other packages:
//
//	TX: payload → frame (CRC, scramble) → modem → [preamble | header | payload]
//	RX: samples → detect (find preamble, estimate gain) → equalise
//	    → BPSK header → modem → frame (descramble, CRC) → payload
//
// Each piece is an interface (frame.Scrambler, detect.Detector,
// modem.Modulator, probe.Probe), so any of them can be swapped through
// Config without touching this file.
package phy

import (
	"errors"
	"fmt"

	"github.com/charlysotelo/goradio/detect"
	"github.com/charlysotelo/goradio/frame"
	"github.com/charlysotelo/goradio/modem"
	"github.com/charlysotelo/goradio/probe"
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
}

// DefaultConfig is a sensible starting point.
func DefaultConfig() Config {
	return Config{
		Schemes:      []string{"bpsk", "qpsk", "qam16"},
		Preamble:     detect.MSequence63(),
		NewScrambler: func(seq byte) frame.Scrambler { return frame.LFSR{Seed: seq | 1} },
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

	burst := append([]complex128(nil), t.Preamble...)
	burst = append(burst, header.Modulate(frame.EncodeHeader(frame.Header{Length: len(payload), Scheme: id, Seq: seq}))...)
	burst = append(burst, m.Modulate(pb)...)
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
	Start  int     // sample index of the preamble
	Metric float64 // detector confidence
	Err    error   // nil, or why the packet was dropped
}

// ErrTruncated means the stream ended before the packet did.
var ErrTruncated = errors.New("burst truncated")

// RX decodes packets from a sample stream.
type RX struct {
	Config
	Detector detect.Detector // defaults to a correlator on Config.Preamble
	Probe    probe.Probe     // optional; sees "rx" and "rx-eq" samples
}

// Receive finds and decodes every packet in samples. Packets whose header or
// payload fail their CRC are returned with Err set, so callers can count
// failures by kind.
func (r *RX) Receive(samples []complex128) []Packet {
	if r.Detector == nil {
		r.Detector = detect.NewCorrelator(r.Preamble)
	}
	if r.Probe != nil {
		r.Probe.Observe("rx", samples)
	}
	var out []Packet
	busyUntil := 0 // ignore detections inside a packet we already decoded
	for _, d := range r.Detector.Detect(samples) {
		if d.Index < busyUntil {
			continue
		}
		p, end := r.decodeAt(samples, d)
		out = append(out, p)
		if p.Err == nil {
			busyUntil = end
		}
	}
	return out
}

// decodeAt decodes one packet whose preamble starts at d.Index and returns
// it along with the sample index just past its end.
func (r *RX) decodeAt(s []complex128, d detect.Detection) (Packet, int) {
	p := Packet{Start: d.Index, Metric: d.Metric}
	pos := d.Index + r.Detector.Len()

	// Equalise: divide by the channel gain measured on the preamble, which
	// undoes its phase rotation and amplitude scaling.
	eq := func(from, n int) []complex128 {
		out := make([]complex128, n)
		for i := range out {
			out[i] = s[from+i] / d.Gain
		}
		return out
	}

	if pos+frame.HeaderBits > len(s) {
		p.Err = ErrTruncated
		return p, len(s)
	}
	h, err := frame.DecodeHeader(header.Demodulate(eq(pos, frame.HeaderBits)))
	if err != nil {
		p.Err = err
		return p, pos
	}
	p.Header = h
	pos += frame.HeaderBits

	if int(h.Scheme) >= len(r.Schemes) {
		p.Err = fmt.Errorf("unknown scheme ID %d", h.Scheme)
		return p, pos
	}
	m, err := modem.New(r.Schemes[h.Scheme])
	if err != nil {
		p.Err = err
		return p, pos
	}
	nbits := frame.PayloadBitLen(h.Length)
	nsym := (nbits + m.BitsPerSymbol() - 1) / m.BitsPerSymbol()
	if pos+nsym > len(s) {
		p.Err = ErrTruncated
		return p, len(s)
	}
	syms := eq(pos, nsym)
	if r.Probe != nil {
		r.Probe.Observe("rx-eq", syms)
	}
	b := m.Demodulate(syms)[:nbits] // drop the padding
	p.Data, p.Err = frame.ParsePayload(b, r.NewScrambler(h.Seq))
	return p, pos + nsym
}
