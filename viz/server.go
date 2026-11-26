// Package viz shows what the radio is doing, live, in a web browser.
//
// It serves one self-contained page (no external scripts) that polls a
// probe.Hub and draws, for every test point:
//   - a constellation: each sample as a dot on the I/Q plane, the single most
//     useful picture in digital comms. Noise shows up as fuzz around each
//     point, a frequency offset as rotation, a gain error as scaling.
//   - a power spectrum: how the signal's power is spread over frequency.
//   - a time trace: I and Q (or a real passband signal) against sample index.
//   - an eye diagram: the I waveform cut into two-symbol slices and overlaid.
//     Where the "eye" is open, the receiver can tell symbols apart; noise
//     and timing jitter close it. Needs SetSPS.
//
// SetViews picks which of these a point shows; a real-valued passband signal,
// for instance, only makes sense as a time trace.
//
// Commands can also expose knobs (modulation, SNR, ...) as Controls, which
// the page renders as form fields so you can change the simulation while you
// watch it.
package viz

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"sync"

	"github.com/charlysotelo/goradio/dsp"
	"github.com/charlysotelo/goradio/probe"
)

//go:embed static
var static embed.FS

// SpectrumSize is the FFT length used for the spectrum plot.
const SpectrumSize = 256

// Control is a knob shown on the page. If Options is non-empty it is drawn as
// a drop-down; otherwise as a number slider from Min to Max.
type Control struct {
	Name           string   `json:"name"`
	Options        []string `json:"options,omitempty"`
	Min, Max, Step float64  `json:"-"`
	// Get returns the current value as text; Set parses and applies a new one.
	Get func() string      `json:"-"`
	Set func(string) error `json:"-"`
}

// Server is an http.Handler serving the page and its JSON API.
type Server struct {
	Hub *probe.Hub
	mux *http.ServeMux

	mu       sync.Mutex
	controls []Control
	stats    []stat
	views    map[string][]string
	sps      map[string]int
}

// The views a point can show. A point with no SetViews call shows all three.
const (
	ViewConstellation = "constellation"
	ViewSpectrum      = "spectrum"
	ViewTime          = "time"
	ViewEye           = "eye"
)

// SetSPS tells the page how many samples per symbol point carries, which the
// eye diagram needs to slice the waveform.
func (s *Server) SetSPS(point string, sps int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sps[point] = sps
}

// stat is a read-only live value, such as the measured BER.
type stat struct {
	name string
	get  func() string
}

// AddStat shows a live read-only value on the page, refreshed with the plots.
func (s *Server) AddStat(name string, get func() string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stats = append(s.stats, stat{name, get})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type kv struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	out := []kv{}
	for _, st := range s.stats {
		out = append(out, kv{st.name, st.get()})
	}
	writeJSON(w, out)
}

// SetViews chooses which plots the page draws for point.
func (s *Server) SetViews(point string, views ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.views[point] = views
}

// NewServer builds a server that reads snapshots from hub.
func NewServer(hub *probe.Hub) *Server {
	s := &Server{Hub: hub, mux: http.NewServeMux(), views: map[string][]string{}, sps: map[string]int{}}
	page, _ := fs.Sub(static, "static")
	s.mux.Handle("/", http.FileServer(http.FS(page)))
	s.mux.HandleFunc("/api/points", s.handlePoints)
	s.mux.HandleFunc("/api/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("/api/controls", s.handleControls)
	s.mux.HandleFunc("/api/stats", s.handleStats)
	return s
}

// AddControl exposes a knob on the page.
func (s *Server) AddControl(c Control) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.controls = append(s.controls, c)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// handlePoints lists test points and the views each one should show.
func (s *Server) handlePoints(w http.ResponseWriter, r *http.Request) {
	type pt struct {
		Name  string   `json:"name"`
		Views []string `json:"views"`
		SPS   int      `json:"sps,omitempty"`
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []pt{}
	for _, p := range s.Hub.Points() {
		v := s.views[p]
		if v == nil {
			v = []string{ViewConstellation, ViewSpectrum, ViewTime}
		}
		out = append(out, pt{p, v, s.sps[p]})
	}
	writeJSON(w, out)
}

// snapshot is the JSON shape the page draws from.
type snapshot struct {
	I        []float64 `json:"i"`
	Q        []float64 `json:"q"`
	Spectrum []float64 `json:"spectrum"` // dB, DC in the middle
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	x := s.Hub.Snapshot(r.URL.Query().Get("point"))
	snap := snapshot{I: make([]float64, len(x)), Q: make([]float64, len(x))}
	for k, v := range x {
		snap.I[k], snap.Q[k] = real(v), imag(v)
	}
	if len(x) >= SpectrumSize {
		snap.Spectrum = dsp.PowerSpectrumDB(x, SpectrumSize)
	}
	writeJSON(w, snap)
}

// GET lists controls with their current values; POST {"name":..,"value":..}
// changes one.
func (s *Server) handleControls(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == http.MethodPost {
		var req struct{ Name, Value string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, c := range s.controls {
			if c.Name == req.Name {
				if err := c.Set(req.Value); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
				}
				return
			}
		}
		http.Error(w, fmt.Sprintf("no control %q", req.Name), http.StatusNotFound)
		return
	}
	type view struct {
		Control
		Value string  `json:"value"`
		Min   float64 `json:"min"`
		Max   float64 `json:"max"`
		Step  float64 `json:"step"`
	}
	out := []view{}
	for _, c := range s.controls {
		out = append(out, view{Control: c, Value: c.Get(), Min: c.Min, Max: c.Max, Step: c.Step})
	}
	writeJSON(w, out)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
