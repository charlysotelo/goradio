package viz

import (
	"fmt"
	"math"
	"strings"
)

// Series is one line on a plot.
type Series struct {
	Name   string
	X, Y   []float64
	Dashed bool // dashed line without markers, e.g. for a theoretical curve
}

// palette gives each modulation its own colour; a measured series and its
// theory curve share a colour and differ by dash.
var palette = []string{"#2563eb", "#dc2626", "#16a34a", "#9333ea", "#ea580c", "#0891b2"}

// BERPlotSVG draws BER curves with a log-scale y axis, the standard way to
// show them: on a linear axis everything below 1e-2 would be squashed onto
// the x axis. Points with Y <= 0 (no errors seen) are skipped.
//
// colourOf maps a series to a palette slot so related series match.
func BERPlotSVG(title string, series []Series, colourOf func(Series) int) string {
	const W, H, L, R, T, B = 720, 480, 70, 150, 40, 50
	pw, ph := float64(W-L-R), float64(H-T-B)

	xmin, xmax := math.Inf(1), math.Inf(-1)
	ymin := 1.0
	for _, s := range series {
		for k := range s.X {
			xmin, xmax = math.Min(xmin, s.X[k]), math.Max(xmax, s.X[k])
			if s.Y[k] > 0 {
				ymin = math.Min(ymin, s.Y[k])
			}
		}
	}
	dmin := math.Floor(math.Log10(ymin)) // y axis spans 10^dmin .. 10^0
	if dmin > -1 {
		dmin = -1
	}
	px := func(x float64) float64 { return L + (x-xmin)/(xmax-xmin)*pw }
	py := func(y float64) float64 { return T + (0-math.Log10(y))/(0-dmin)*ph }

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" font-family="sans-serif" font-size="12">`, W, H)
	fmt.Fprintf(&b, `<rect width="100%%" height="100%%" fill="white"/>`)
	fmt.Fprintf(&b, `<text x="%d" y="24" font-size="15">%s</text>`, L, title)
	// Grid: one line per decade, one per x unit step.
	for d := 0.0; d >= dmin; d-- {
		y := py(math.Pow(10, d))
		fmt.Fprintf(&b, `<line x1="%d" x2="%.1f" y1="%.1f" y2="%.1f" stroke="#ddd"/>`, L, L+pw, y, y)
		fmt.Fprintf(&b, `<text x="%d" y="%.1f" text-anchor="end">1e%d</text>`, L-6, y+4, int(d))
	}
	for x := math.Ceil(xmin); x <= xmax; x++ {
		fmt.Fprintf(&b, `<line x1="%.1f" x2="%.1f" y1="%d" y2="%.1f" stroke="#eee"/>`, px(x), px(x), T, T+ph)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="middle">%g</text>`, px(x), T+ph+16, x)
	}
	fmt.Fprintf(&b, `<text x="%.1f" y="%d" text-anchor="middle">Eb/N0 (dB)</text>`, L+pw/2, H-10)
	fmt.Fprintf(&b, `<text transform="translate(18 %.1f) rotate(-90)" text-anchor="middle">bit error rate</text>`, T+ph/2)

	for i, s := range series {
		col := palette[colourOf(s)%len(palette)]
		var pts []string
		for k := range s.X {
			if s.Y[k] > 0 {
				pts = append(pts, fmt.Sprintf("%.1f,%.1f", px(s.X[k]), py(s.Y[k])))
			}
		}
		dash := ""
		if s.Dashed {
			dash = ` stroke-dasharray="6 4"`
		}
		fmt.Fprintf(&b, `<polyline fill="none" stroke="%s" stroke-width="2"%s points="%s"/>`, col, dash, strings.Join(pts, " "))
		if !s.Dashed {
			for _, p := range pts {
				var x, y float64
				fmt.Sscanf(p, "%f,%f", &x, &y)
				fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="3" fill="%s"/>`, x, y, col)
			}
		}
		ly := T + 10 + 20*i
		fmt.Fprintf(&b, `<line x1="%.1f" x2="%.1f" y1="%d" y2="%d" stroke="%s" stroke-width="2"%s/>`, L+pw+12, L+pw+36, ly, ly, col, dash)
		fmt.Fprintf(&b, `<text x="%.1f" y="%d">%s</text>`, L+pw+42, ly+4, s.Name)
	}
	b.WriteString(`</svg>`)
	return b.String()
}
