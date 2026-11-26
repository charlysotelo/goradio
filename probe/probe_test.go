package probe

import "testing"

func TestHubKeepsLatestTail(t *testing.T) {
	h := NewHub(2)
	buf := []complex128{1, 2, 3}
	h.Observe("rx", buf)
	buf[2] = 99 // caller reuses its slice; the hub must have copied
	h.Observe("tx", []complex128{5})
	got := h.Snapshot("rx")
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("Snapshot(rx) = %v, want [2 3]", got)
	}
	if p := h.Points(); len(p) != 2 || p[0] != "rx" || p[1] != "tx" {
		t.Fatalf("Points() = %v", p)
	}
	if h.Snapshot("nope") != nil && len(h.Snapshot("nope")) != 0 {
		t.Fatal("unknown point should be empty")
	}
}
