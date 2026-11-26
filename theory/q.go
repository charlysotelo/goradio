// Package theory holds math shared by closed-form error rate formulas.
// Each modulation scheme provides its own formula (see modem.Theory); this
// package only supplies the building blocks.
package theory

import "math"

// Q is the Gaussian tail probability: the chance that a standard normal
// random variable exceeds x. Most BER formulas are written in terms of it.
func Q(x float64) float64 {
	return 0.5 * math.Erfc(x/math.Sqrt2)
}
