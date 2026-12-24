package link

import (
	"bytes"
	"errors"
	"io"
	"math/rand"
	"strings"
	"testing"

	"github.com/charlysotelo/goradio/phy"
)

func newLink(t testing.TB, set Settings) *Link {
	t.Helper()
	l, err := New(phy.DefaultConfig(), set, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func checkSum(t *testing.T, s Stats) {
	t.Helper()
	if s.OK+s.Missed+s.HeaderErr+s.PayloadErr+s.Other != s.Sent {
		t.Errorf("outcomes don't add up to packets sent: %+v", s)
	}
}

// With a strong signal every frame size Ethernet uses gets through unchanged,
// for every modulation, despite random timing, frequency and phase.
func TestCleanLinkDeliversEverything(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for _, scheme := range phy.DefaultConfig().Schemes {
		l := newLink(t, Settings{Scheme: scheme, EbN0: 20, MaxCFO: 0.01})
		for i, n := range []int{42, 60, 98, 590, 1514, 1514, 1514} {
			data := make([]byte, n)
			rng.Read(data)
			got, ok, err := l.Send(data)
			if err != nil || !ok || !bytes.Equal(got, data) {
				t.Errorf("%s packet %d (%d bytes): ok=%v err=%v match=%v", scheme, i, n, ok, err, bytes.Equal(got, data))
			}
		}
		checkSum(t, l.Stats())
	}
}

// At a hopeless SNR nothing gets through, and nothing corrupt does either.
func TestNoisyLinkDropsCleanly(t *testing.T) {
	l := newLink(t, Settings{Scheme: "qam16", EbN0: -5, MaxCFO: 0.01})
	for i := 0; i < 20; i++ {
		if _, ok, err := l.Send(make([]byte, 200)); ok || err != nil {
			t.Fatalf("packet %d: ok=%v err=%v", i, ok, err)
		}
	}
	s := l.Stats()
	if s.Lost() != 20 || s.OKBytes != 0 {
		t.Errorf("stats %+v", s)
	}
	checkSum(t, s)
}

func TestUpdateRejectsNonsense(t *testing.T) {
	l := newLink(t, Settings{Scheme: "qpsk", EbN0: 12})
	if err := l.Update(func(s *Settings) { s.Scheme = "nope"; s.EbN0 = 3 }); err == nil {
		t.Error("unknown scheme accepted")
	}
	if got := l.Settings(); got.Scheme != "qpsk" || got.EbN0 != 12 {
		t.Errorf("settings changed by a rejected update: %+v", got)
	}
}

// packets is a fake TAP device: one packet per Read, one per Write.
type packets struct {
	in   [][]byte
	out  [][]byte
	fail error
}

func (p *packets) Read(b []byte) (int, error) {
	if len(p.in) == 0 {
		return 0, io.EOF
	}
	n := copy(b, p.in[0])
	p.in = p.in[1:]
	return n, nil
}

func (p *packets) Write(b []byte) (int, error) {
	if p.fail != nil {
		return 0, p.fail
	}
	p.out = append(p.out, append([]byte(nil), b...))
	return len(b), nil
}

func TestPump(t *testing.T) {
	src := &packets{in: [][]byte{[]byte("first frame"), []byte("second"), []byte("third one")}}
	want := src.in
	dst := &packets{}
	l := newLink(t, Settings{Scheme: "qpsk", EbN0: 20})
	if err := l.Pump(dst, src, 1518, nil); err != io.EOF {
		t.Fatalf("err = %v, want EOF", err)
	}
	if len(dst.out) != len(want) {
		t.Fatalf("got %d packets, want %d", len(dst.out), len(want))
	}
	for i := range want {
		if !bytes.Equal(dst.out[i], want[i]) {
			t.Errorf("packet %d = %q, want %q", i, dst.out[i], want[i])
		}
	}
}

// A destination that refuses a packet must not stop the pump.
func TestPumpSurvivesWriteErrors(t *testing.T) {
	src := &packets{in: [][]byte{[]byte("a frame"), []byte("another")}}
	drops := 0
	l := newLink(t, Settings{Scheme: "bpsk", EbN0: 20})
	err := l.Pump(&packets{fail: errors.New("interface is down")}, src, 1518, func(error) { drops++ })
	if err != io.EOF || drops != 2 {
		t.Errorf("err=%v drops=%d, want EOF and 2", err, drops)
	}
}

func TestMetrics(t *testing.T) {
	l := newLink(t, Settings{Scheme: "qpsk", EbN0: 20})
	if _, ok, _ := l.Send(make([]byte, 100)); !ok {
		t.Fatal("packet lost")
	}
	var b strings.Builder
	WriteMetrics(&b, Named{"a_to_b", l})
	for _, want := range []string{
		"# TYPE goradio_packets_sent_total counter\n",
		"goradio_packets_sent_total{link=\"a_to_b\"} 1\n",
		"goradio_packets_total{link=\"a_to_b\",result=\"ok\"} 1\n",
		"goradio_received_bytes_total{link=\"a_to_b\"} 100\n",
		"goradio_ebn0_db{link=\"a_to_b\"} 20\n",
		"goradio_modulation_info{link=\"a_to_b\",scheme=\"qpsk\"} 1\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in:\n%s", want, b.String())
		}
	}
}

// One full-size Ethernet frame: this is what limits tapmodem's throughput.
func BenchmarkSend1514(b *testing.B) {
	l := newLink(b, Settings{Scheme: "qpsk", EbN0: 12, MaxCFO: 0.01})
	data := make([]byte, 1514)
	b.SetBytes(1514)
	for i := 0; i < b.N; i++ {
		l.Send(data)
	}
}
