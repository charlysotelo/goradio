package main

import "github.com/charlysotelo/goradio/detect"

// phaseBlind wraps a detector and throws away its gain estimate, as if the
// receiver assumed the channel did nothing to the signal. Run linksim with
// -noeq to see the result: BPSK survives a rotation under 90°, QPSK one under
// 45°, and 16-QAM fails almost always. That is why every real receiver
// estimates the channel from a known preamble.
type phaseBlind struct{ detect.Detector }

func (p phaseBlind) Detect(s []complex128) []detect.Detection {
	ds := p.Detector.Detect(s)
	for i := range ds {
		ds[i].Gain = 1
	}
	return ds
}
