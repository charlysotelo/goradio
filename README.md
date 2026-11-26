# goradio

A software-simulated radio link written from scratch in Go, built to learn how
wireless communication actually works. All DSP is hand-written with only the
standard library, and the code is commented to explain the *why*, not just the
*what*.

The end goal: two Linux TAP interfaces that can `ping` each other, with every
Ethernet frame modulated, sent through a noisy simulated channel, and
demodulated on the other side.

## Roadmap

Each step ends in a program that runs on its own.

| Step | What it adds | Tool |
|------|--------------|------|
| 1 ✅ | BPSK / QPSK / 16-QAM over AWGN, BER vs theory | `cmd/bersim` |
| 2 | Framing: scrambler, preamble, header, CRC-32 | `cmd/linksim` |
| 3 | RRC pulse shaping, timing/frequency offset, fading, receiver sync | `cmd/linksim` |
| 4 | TAP interfaces bridged through the channel | `cmd/tapmodem` |

## Layout

```
bits/      bit helpers (one bit per byte), random bits, error counting
modem/     Modulator interface + registry; bpsk.go, qpsk.go, qam16.go
channel/   Channel interface, Chain, Ideal, AWGN
theory/    math shared by closed-form BER formulas (Q function)
cmd/bersim BER-vs-Eb/N0 sweep
```

Coming later: `dsp/` (filters, RRC, correlation, NCO), `frame/`, `sync/`,
`phy/` (bytes ↔ samples) and `tap/`.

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

**A new channel impairment** (say carrier frequency offset):

1. Add `channel/cfo.go` with a type that has
   `Apply(in []complex128) []complex128`, so it satisfies `channel.Channel`.
   Don't modify `in`.
2. Compose it with the others: `channel.Chain(cfo, awgn)`.

Later steps follow the same pattern: `frame` (framer/deframer), `sync`
(frame detection, frequency and timing recovery) and `phy` (bytes ↔ samples)
will each be an interface with interchangeable implementations.

## Conventions

- Bits are `[]byte` holding 0 or 1, one per element.
- Symbols are `complex128` baseband samples (real = I, imaginary = Q).
- Every constellation is normalised to average symbol energy Es = 1, so the
  channel can set noise power from the SNR alone.
