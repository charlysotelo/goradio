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
| 3 | RRC pulse shaping, timing/frequency offset, fading, receiver sync | `cmd/linksim` |
| 4 | TAP interfaces bridged through the channel, Prometheus metrics + Grafana (docker compose) | `cmd/tapmodem` |

## Layout

```
bits/      bit helpers (one bit per byte), random bits, error counting
modem/     Modulator interface + registry; bpsk.go, qpsk.go, qam16.go
channel/   Channel interface, Chain, Ideal, AWGN
theory/    math shared by closed-form BER formulas (Q function)
dsp/       hand-written FFT, power spectrum, carrier upconversion
probe/     Probe interface: named test points any stage can publish samples to
viz/       web scope (constellation, spectrum, time trace) and SVG BER plots
frame/     packet layout, CRC-32 / CRC-16, LFSR scrambler
detect/    Detector interface; m-sequence preamble correlator (finds packets, estimates gain)
phy/       TX/RX: payload bytes ↔ IQ bursts, wiring frame + modem + detect
cmd/bersim BER-vs-Eb/N0 sweep
cmd/scope  live step 1 link in the browser
cmd/linksim packet error rate sweep, or live scope with -scope
```

Coming later: more `dsp/` (filters, RRC, NCO), `sync/` (frequency and
timing recovery) and `tap/`.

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

**A different preamble detector** (say a Schmidl–Cox detector, which also
estimates frequency offset): implement `detect.Detector` and set
`phy.RX.Detector`.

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
