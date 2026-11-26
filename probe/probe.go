// Package probe lets any stage of the radio publish what it is doing, without
// knowing who (if anyone) is watching.
//
// A probe is like the test point on a circuit board where you clip an
// oscilloscope. The transmitter, the channel and the receiver each call
// Observe at interesting points ("tx", "rx", later "after-sync", ...). A
// viewer such as the viz package subscribes to a Hub and draws the samples.
// When nothing is attached, pass Nop{} and the cost is a single method call.
package probe

import "sync"

// Probe receives a copy of samples flowing past a named test point.
// Implementations must not keep a reference to samples past the call, because
// the caller may reuse the slice.
type Probe interface {
	Observe(point string, samples []complex128)
}

// Nop discards everything. Use it when no viewer is attached.
type Nop struct{}

func (Nop) Observe(string, []complex128) {}

// Hub remembers the most recent block seen at each test point, so a viewer
// can poll for snapshots at its own pace. It is safe for concurrent use.
type Hub struct {
	// MaxSamples caps how much of each block is kept. A constellation plot
	// does not need more than a few thousand points to look right.
	MaxSamples int

	mu     sync.Mutex
	latest map[string][]complex128
	order  []string // points in first-seen order, for stable UI listing
}

// NewHub returns a Hub keeping at most maxSamples per test point.
func NewHub(maxSamples int) *Hub {
	return &Hub{MaxSamples: maxSamples, latest: map[string][]complex128{}}
}

// Observe stores a copy of (the tail of) samples under point.
func (h *Hub) Observe(point string, samples []complex128) {
	if len(samples) > h.MaxSamples {
		samples = samples[len(samples)-h.MaxSamples:]
	}
	cp := append([]complex128(nil), samples...)
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, seen := h.latest[point]; !seen {
		h.order = append(h.order, point)
	}
	h.latest[point] = cp
}

// Points lists the test points seen so far.
func (h *Hub) Points() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.order...)
}

// Snapshot returns the latest block for point, or nil if none was seen.
// The returned slice is the caller's to keep.
func (h *Hub) Snapshot(point string) []complex128 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]complex128(nil), h.latest[point]...)
}

// Tee sends every observation to several probes, for example a Hub for the
// web view and a recorder writing samples to disk.
func Tee(ps ...Probe) Probe { return tee(ps) }

type tee []Probe

func (t tee) Observe(point string, samples []complex128) {
	for _, p := range t {
		p.Observe(point, samples)
	}
}
