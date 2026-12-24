# goradio

[![Build Status](https://github.com/charlysotelo/goradio/actions/workflows/tests.yaml/badge.svg?branch=main)](https://github.com/charlysotelo/goradio/actions/workflows/tests.yaml?query=branch%3Amain)
[![go.dev reference](https://pkg.go.dev/badge/github.com/charlysotelo/goradio)](https://pkg.go.dev/github.com/charlysotelo/goradio)
[![Go Report Card](https://goreportcard.com/badge/github.com/charlysotelo/goradio)](https://goreportcard.com/report/github.com/charlysotelo/goradio)
[![codecov](https://codecov.io/github/charlysotelo/goradio/graph/badge.svg)](https://codecov.io/github/charlysotelo/goradio)

A software-simulated radio link written from scratch in Go, built to learn how
wireless communication actually works. All DSP is hand-written with only the
standard library, and the code is commented to explain the *why*, not just the
*what*.

![Live scope: the received constellation blurs and sharpens as the noise changes, for BPSK, QPSK and 16-QAM](docs/demo.webp)

_`go run ./cmd/scope`: sweeping the noise level through BPSK, QPSK and 16-QAM._

The end goal: two Linux TAP interfaces that can `ping` each other, with every
Ethernet frame modulated, sent through a noisy simulated channel, and
demodulated on the other side.

## Roadmap

Each step ends in a program that runs on its own.

| Step | What it adds | Tool |
|------|--------------|------|
| 1 ✅ | BPSK / QPSK / 16-QAM over AWGN, BER vs theory | `cmd/bersim` |
| 1½ ✅ | Live scope in the browser, BER plot | `cmd/scope`, `bersim -svg` |
| 2 ✅ | Framing: preamble, header, CRC, scrambler; packet detection and phase correction | `cmd/linksim` |
| 3 ✅ | RRC pulse shaping, timing/frequency offset, fading, receiver sync | `cmd/linksim` |
| 3b | Multipath channel, then OFDM (IFFT/FFT, cyclic prefix, per-subcarrier EQ) | `cmd/linksim` |
| 4 ✅ | TAP interfaces bridged through the channel, Prometheus metrics + Grafana (docker compose) | `cmd/tapmodem` |

## Layout

```
bits/      bit helpers (one bit per byte), random bits, error counting
modem/     Modulator interface + registry; bpsk.go, qpsk.go, qam16.go
channel/   Channel interface, Chain; Ideal, AWGN, Gain, FreqOffset, Delay, RayleighBlock
theory/    math shared by closed-form BER formulas (Q function)
dsp/       hand-written FFT, power spectrum, FIR filters, RRC pulse, fractional delay,
           NCO/rotation, carrier upconversion
probe/     Probe interface: named test points any stage can publish samples to
viz/       web scope (constellation, spectrum, time trace, eye diagram), SVG BER plots
frame/     packet layout, CRC-32 / CRC-16, LFSR scrambler
detect/    Detector interface; segmented m-sequence correlator (finds packets; estimates
           timing, gain and frequency offset)
track/     PhaseTracker interface; decision-directed PLL
phy/       TX/RX: payload bytes ↔ IQ bursts, wiring frame + modem + detect
link/      one direction of a simulated link: packets in, survivors out; counters, metrics
tap/       Linux TAP devices
cmd/bersim BER-vs-Eb/N0 sweep
cmd/scope  live step 1 link in the browser
cmd/linksim packet error rate sweep, or live scope with -scope
cmd/tapmodem bridges two network interfaces through the link
deploy/    Prometheus and Grafana for tapmodem (docker compose)
```

Coming later: `ofdm/`.

## Step 1: try it

```sh
go test ./...
go run ./cmd/bersim                    # all schemes, 0..12 dB
go run ./cmd/bersim -mod qam16 -max 16
go run ./cmd/bersim -csv > ber.csv     # plot ber vs ebn0_db on a log axis
```

Things to notice in the output:

- **BPSK and QPSK have the same BER at the same Eb/N0.** QPSK is two BPSK
  signals on orthogonal axes, so it doubles throughput for free.
- **16-QAM needs about 4 dB more** for the same BER. Its points are packed
  closer together for the same average energy.
- **Each extra dB matters more as SNR rises.** BPSK goes from about 1e-3 at
  7 dB to about 4e-6 at 10 dB, because the Gaussian tail falls off so fast.

## Seeing it

```sh
go run ./cmd/scope          # open http://localhost:8080
go run ./cmd/bersim -svg ber.svg
```

![scope](docs/scope.png)

The scope runs the link continuously. Change the modulation and Eb/N0 on the
page and watch the live BER.

- **tx** shows the perfect constellation: every symbol lands exactly on one
  of 2, 4 or 16 points.
- **rx** shows the same constellation after noise. The clouds grow as Eb/N0
  drops, and bit errors are the dots that wander across a decision boundary
  (the axes, and for 16-QAM also the lines halfway between levels).
- **tx-passband** shows the first symbols mixed onto a carrier
  (`I·cos − Q·sin`), the way an antenna would see them. Watch for phase flips
  and, with 16-QAM, amplitude steps at each symbol boundary.
- **The spectrum is flat for now** because at one sample per symbol the
  symbols are white. Step 3's pulse shaping gives it a proper shape and
  bandwidth, and that's also when eye diagrams become meaningful.

All samples are complex baseband IQ, the same thing an SDR such as a HackRF
or USRP hands to software.

![BER curves](docs/ber.svg)

## Step 2: packets

```
┌──────────┬────────────────────────┬──────────────────────────────┐
│ preamble │ header (always BPSK)   │ payload (chosen modulation)  │
│ 63 syms  │ len·scheme·seq·CRC-16  │ scrambled(data + CRC-32)     │
└──────────┴────────────────────────┴──────────────────────────────┘
```

```sh
go run ./cmd/linksim                              # PER sweep, qpsk, 200-byte packets
go run ./cmd/linksim -mod qam16 -min 8 -max 16
go run ./cmd/linksim -mod qam16 -min 12 -max 12 -noeq   # receiver skips phase correction
go run ./cmd/linksim -scope localhost:8080 -ebn0 8      # watch it live
```

Each burst lands at a random spot in a noisy stream with a random phase. The
receiver has to find it by correlating against the preamble, measure the
channel's phase and gain from the correlation peak, undo them, decode the
BPSK header, then the payload, and check both CRCs.

Things to notice:

- **Measured PER follows the "PER if BER" column**, which is
  `1 − (1 − BER)^bits`. A 1,632-bit payload (200 bytes + CRC) needs a BER well under 1e-4 to
  get through reliably, so the PER cliff sits several dB to the right of where
  the BER curve starts looking "low".
- **Packets are never missed, even at 0 dB.** A 63-symbol preamble adds up
  63 samples coherently while the noise adds up incoherently. That's an
  18 dB "processing gain", so detection works far below the SNR needed to
  decode.
- **At low SNR, many failures are header errors.** The header is checked
  first, and even in BPSK its 48 bits don't survive 0 dB reliably. Once the
  header fails, the payload is never attempted.
- **`-noeq` breaks everything except tiny rotations.** In the scope, the
  **rx** constellation is rotated by the channel (the blob in the middle is
  the silence between packets), and **rx-eq** is the same symbols after the
  receiver divides by its gain estimate.

![linksim scope](docs/linksim.png)

## Step 3: a realistic receiver

The transmitter now sends a real waveform. Each symbol becomes a smooth
root-raised-cosine pulse at 8 samples per symbol, instead of one impulse per
symbol. On the way, the channel adds four things, each random per packet:

- **Timing offset:** a fractional-sample delay, so the receiver's samples
  don't line up with the symbol centres.
- **Frequency offset:** up to ±1% of the symbol rate, so the constellation
  spins.
- **Phase rotation:** a random starting phase.
- **Fading** (optional, `-fading`): a Rayleigh random gain.

The receiver undoes them in order:

1. **Matched filter.** The same RRC filter again. Together, the two halves
   form a raised cosine, which has zero interference between symbols at the
   right sampling instant.
2. **Detection, timing and frequency.** The preamble correlator runs on
   samples spaced one symbol apart. Its peak picks the sampling instant, and
   a parabola fit refines it to a fraction of a sample. It also splits the
   preamble into 3 segments: their magnitudes add up even while the
   constellation spins, and the angle from one segment to the next measures
   the spin rate. That gives the frequency offset, measurable up to about
   ±2.4% of the symbol rate.
3. **Correction.** Each symbol is read by interpolating at its exact
   position, de-rotated by the estimated frequency offset, and divided by the
   gain measured on the preamble.
4. **Phase tracking.** A decision-directed PLL (`track.DDPLL`) mops up the
   small leftover frequency error, which would otherwise spin long packets
   off the constellation.

```sh
go run ./cmd/linksim -scope localhost:8080 -mod qam16 -ebn0 14
go run ./cmd/linksim -mod qam16 -min 14 -max 14 -nopll    # no phase tracking
go run ./cmd/linksim -mod qam16 -min 14 -max 14 -cfo 0.03 # offset beyond what the preamble can measure
go run ./cmd/linksim -sps 1 -min 8 -max 8 -cfo 0          # no oversampling: fractional delay is fatal
go run ./cmd/linksim -fading -min 10 -max 30 -step 5      # Rayleigh fading
```

![step 3 scope](docs/step3.png)

What to look for in the scope:

- **tx spectrum.** The RRC pulse confines the signal to (1+β)/2 of the
  symbol rate, about 17% of the sample-rate span shown. Compare it with the
  flat spectrum of step 1's impulses.
- **tx eye vs mf-eq eye.** The transmitted waveform alone has a blurry eye,
  because an RRC is only half a Nyquist pulse. After the receiver's matched
  filter, the 16-QAM eye opens into four clean levels at the centre. That
  centre is the sampling instant the correlator found.
- **rx** is a spinning, noisy blob. **rx-eq** is the same packet after
  timing, frequency, gain and phase correction.

Results with 200-byte packets, 1000 per point. The QPSK row is from
`go run ./cmd/linksim -seed 1 -packets 1000`:

| | 8 dB | 10 dB |
|---|---|---|
| QPSK measured PER | 0.32 | 0.010 |
| ideal receiver (`PER if BER`) | 0.27 | 0.006 |

That's roughly 0.3 dB of "implementation loss", the price of estimating
everything from a 63-symbol preamble. Real modems typically lose 0.5 to 2 dB.
With fading, PER falls only 10× per 10 dB of extra SNR (0.45 at 10 dB, 0.008
at 30 dB, with `-packets 1000 -seed 1`), instead of off a cliff. That slope is the signature of a Rayleigh
channel.

## Step 4: real traffic

`tapmodem` creates two network interfaces and connects them with the simulated
radio. The kernel, and every program on it, believes they are joined by an
Ethernet cable. Linux only, and it needs root:

```sh
go build ./cmd/tapmodem
sudo ./tapmodem                                    # leave running
sudo ip netns exec goradio-a ping 10.77.0.2        # in another terminal
```

```
 namespace goradio-a                                    namespace goradio-b
┌───────────────────┐   modulate → channel → decode    ┌───────────────────┐
│ ping → TAP        │ ───────────────────────────────▶ │ TAP → kernel      │
│ 10.77.0.1         │ ◀─────────────────────────────── │ 10.77.0.2         │
└───────────────────┘   decode ← channel ← modulate    └───────────────────┘
```

Open http://localhost:8080 while it runs to watch the signal, and move the
Eb/N0 slider to see pings start to disappear. `ip netns exec` runs any program
on one end, so you can also try `iperf3`, `ssh` or a web server. Ctrl-C removes
everything again.

![tapmodem scope](docs/tapmodem.png)

Things to notice:

- **Each end needs its own network namespace.** With both addresses on one
  machine, Linux sees that it owns the destination and delivers the packet
  internally, so the ping succeeds without ever touching the radio.
- **Big packets die first.** One wrong bit spoils the whole packet, so more
  bits means more risk. QPSK, 100 pings each, lost there or on the way back:

  | Eb/N0 | 56-byte ping | 1400-byte ping |
  |---|---|---|
  | 8 dB | 41% lost | 99% lost |
  | 10 dB | 2% lost | 11% lost |
  | 14 dB | 0% | 0% |

- **There is a cliff.** At 6 dB, only 4 dB below a usable link, all 200 pings
  were lost.
- **TCP hides the losses, but pays for them.** The link itself never
  retransmits. TCP does, and takes every loss as a sign of congestion.
- **The CPU is the speed limit.** On a 2.1 GHz Xeon, `iperf3` measured about
  0.26 Mbit/s with QPSK and 0.65 Mbit/s with 16-QAM at 18 dB. 16-QAM is faster
  because it needs half as many samples for the same data.

Two simplifications: the directions are independent channels, so the ends never
collide, and the receiver only runs around each burst instead of listening to
noise all day.

For history and graphs, `tapmodem` serves Prometheus metrics at `/metrics`, and
this starts Prometheus and a Grafana dashboard at http://localhost:3000:

```sh
docker compose -f deploy/compose.yaml up
```

`go test -exec sudo ./cmd/tapmodem` runs the ping end to end; without root that
test is skipped.

## Extending it

The code is built around small interfaces so new pieces plug in without
touching the rest.

**A new modulation scheme** (say 8-PSK):

1. Add `modem/psk8.go` with a type that implements `modem.Modulator`
   (`Name`, `BitsPerSymbol`, `Modulate`, `Demodulate`). Keep Es = 1.
2. Register it: `func init() { modem.Register("8psk", func() modem.Modulator { return PSK8{} }) }`
   (inside the package, just `Register(...)`).
3. Optionally implement `modem.Theory` (`TheoreticalBER(ebN0 float64) float64`)
   so `bersim` prints the textbook curve beside your measurement.

That's all. `go run ./cmd/bersim -mod 8psk` works, and `go test ./modem`
checks round trip, unit energy, Gray coding and BER against theory for every
registered scheme. A scheme living outside this repository can register itself
the same way and be enabled with a blank import.

**A new test point to watch**: call `p.Observe("after-sync", samples)` from
any stage that holds a `probe.Probe`. It appears on the scope automatically.
Use `viz.Server.SetViews` to choose which plots it gets, `AddControl` to expose
a knob, and `AddStat` to show a live number.

**A new channel impairment** (say carrier frequency offset):

1. Add `channel/cfo.go` with a type that has
   `Apply(in []complex128) []complex128`, so it satisfies `channel.Channel`.
   Don't modify `in`.
2. Compose it with the others: `channel.Chain(cfo, awgn)`.

**A different preamble detector** (say Schmidl–Cox): implement
`detect.Detector` and set `phy.RX.Detector`.

**Something other than Ethernet over the link**: `link.Link.Pump` moves packets
from any `io.Reader` to any `io.Writer` that handle one packet per call.

**A different phase tracker** (say a Costas loop, or pilot symbols):
implement `track.PhaseTracker` and set `phy.RX.NewTracker`.

**A timing loop** (Gardner, Mueller–Muller) to follow clock drift: replace
the fixed `sps` stepping in `phy.RX.decodeAt`.

**A different scrambler**: implement `frame.Scrambler` and set
`phy.Config.NewScrambler`.

**A new payload scheme on the air**: register it with `modem` as above and
append its name to `phy.Config.Schemes`. That table maps the header's 8-bit
scheme ID to a modem, so both ends must share it. Only ever append to it.

## Conventions

- Bits are `[]byte` holding 0 or 1, one per element.
- Symbols are `complex128` baseband samples (real = I, imaginary = Q).
- Every constellation is normalised to average symbol energy Es = 1, so the
  channel can set noise power from the SNR alone.

## License

[MIT](LICENSE)
