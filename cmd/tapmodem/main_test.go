package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/charlysotelo/goradio/link"
)

// The whole project in one test: the kernel pings itself across the radio.
// It needs root, so plain "go test" skips it. Run it with
//
//	go test -exec sudo ./cmd/tapmodem
func TestPingAcrossRadio(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	for _, tool := range []string{"ip", "ping"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}
	if _, err := os.Stat("/dev/net/tun"); err != nil {
		t.Skip(err)
	}

	for _, tc := range []struct {
		name string
		ebN0 float64
		want string
	}{
		{"strong signal", 20, " 0% packet loss"},
		{"buried in noise", -10, " 100% packet loss"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			ready, done := make(chan struct{}), make(chan error, 1)
			o := opts{
				ends:    [2]end{{"grtest-a", "10.78.0.1/24"}, {"grtest-b", "10.78.0.2/24"}},
				setup:   true,
				seed:    1,
				link:    link.Settings{Scheme: "qpsk", EbN0: tc.ebN0, MaxCFO: 0.01},
				started: func() { close(ready) },
			}
			go func() { done <- run(ctx, o) }()
			select {
			case <-ready:
			case err := <-done:
				t.Fatal(err)
			}

			// 1400 bytes as well, to cover nearly full-size frames. One ping
			// a second leaves room for a slow, busy machine: the simulation
			// can take a good fraction of a second under the race detector.
			for _, size := range []string{"56", "1400"} {
				out, _ := exec.Command("ip", "netns", "exec", "grtest-a",
					"ping", "-c", "3", "-i", "1", "-W", "3", "-s", size, "10.78.0.2").CombinedOutput()
				if !strings.Contains(string(out), tc.want) {
					t.Errorf("size %s: want %q in:\n%s", size, tc.want, out)
				}
			}

			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("did not shut down")
			}
			if out, _ := exec.Command("ip", "netns", "list").Output(); strings.Contains(string(out), "grtest-") {
				t.Errorf("namespaces left behind:\n%s", out)
			}
		})
	}
}
