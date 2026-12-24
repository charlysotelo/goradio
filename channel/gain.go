package channel

// Gain multiplies every sample by one complex number. Its magnitude is the
// path loss (how much weaker the signal arrives) and its angle is the phase
// shift from the propagation delay and from the two radios' oscillators not
// being in phase. This is the simplest "flat" channel; step 3 makes the gain
// change over time (fading) and rotate steadily (frequency offset).
type Gain struct {
	G complex128
}

func (g Gain) Apply(in []complex128) []complex128 {
	out := make([]complex128, len(in))
	for i, s := range in {
		out[i] = s * g.G
	}
	return out
}
