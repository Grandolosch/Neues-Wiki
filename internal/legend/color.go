package legend

import (
	"fmt"
	"math"
)

// Helligkeit und Buntheit der Abstufungen im hellen Design, wie in farben.css.
var tones = [Tones][2]float64{{.62, .14}, {.42, .11}, {.8, .1}, {.55, .045}}

// Hex nennt die Grundfarbe im hellen Design, umgerechnet aus dem Farbraum OKLCH.
func (s Style) Hex() string {
	l, c, h := tones[s.Tone][0], tones[s.Tone][1], float64(s.Hue)*math.Pi/180
	a, b := c*math.Cos(h), c*math.Sin(h)
	cube := func(v float64) float64 { return v * v * v }
	x := cube(l + 0.3963377774*a + 0.2158037573*b)
	y := cube(l - 0.1055613458*a - 0.0638541728*b)
	z := cube(l - 0.0894841775*a - 1.291485548*b)
	channel := func(v float64) int {
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		return int(math.Round(255 * min(1, max(0, v))))
	}
	return fmt.Sprintf("#%02X%02X%02X",
		channel(4.0767416621*x-3.3077115913*y+0.2309699292*z),
		channel(-1.2684380046*x+2.6097574011*y-0.3413193965*z),
		channel(-0.0041960863*x-0.7034186147*y+1.707614701*z))
}
