package main

import "math"

// The pixel bar, the same picture as the Claude Code mod's: every pixel stays in
// place and glides through one loop of colours.

type rgb struct{ r, g, b float64 }

func hex(v uint32) rgb { return rgb{float64(v >> 16), float64(v >> 8 & 255), float64(v & 255)} }

func loop(vs ...uint32) []rgb {
	out := make([]rgb, len(vs))
	for i, v := range vs {
		out[i] = hex(v)
	}
	return out
}

var (
	rainbow = loop(0x8ffcff, 0x36dcff, 0x00a8fa, 0x0074c8, 0x0090b8, 0x10bfa6, 0x1fce74, 0x93dc4c,
		0xf2e14e, 0xffb648, 0xff7d3c, 0xff4a2e, 0xdd3350, 0xb5307f, 0x7d45c4, 0x4568ea, 0x2aa6fb, 0x5cdcff)
	mint   = loop(0xd8ffe4, 0x8dffb4, 0x35e07f, 0x10a862, 0x35e07f, 0x8dffb4)
	alarm  = loop(0xffd0c4, 0xff8a76, 0xf5433c, 0xb31b2c, 0xf5433c, 0xff8a76)
	trough = hex(0x14273b)
)

const (
	loopSeconds     = 24.0
	finishedSeconds = 6.0
	spread          = 0.42
	dissolve        = 0.07
	sweep           = 0.4
)

func clamp(n float64) float64 { return math.Min(1, math.Max(0, n)) }
func ease(n float64) float64  { n = clamp(n); return n * n * (3 - 2*n) }

func noise(x, y int) float64 {
	n := int32(x+17)*374761393 ^ int32(y+5)*668265263
	n = (n ^ int32(uint32(n)>>13)) * 1274126177
	return float64(uint32(n)^uint32(n)>>16) / 4294967296
}

func mix(a, b rgb, t float64) rgb {
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func colorAt(l []rgb, place float64) rgb {
	at := (place - math.Floor(place)) * float64(len(l))
	i := int(at)
	return mix(l[i%len(l)], l[(i+1)%len(l)], at-math.Floor(at))
}

func strayOf(x, y int) float64 {
	switch n := noise(x, y+31); {
	case n < 0.5:
		return 0
	case n < 0.7:
		return 0.035
	case n < 0.88:
		return -0.035
	}
	return 0.08
}

// Bar is one frame's state. Whole turns the sweeping comet into a full bar, 0 to 1.
type Bar struct {
	Columns, Rows int
	Seconds       float64
	Look          Status
	Whole         float64
	Turned        float64
	Presence      float64
}

func (b Bar) At(x, y int) rgb {
	place := float64(x) / float64(b.Columns)
	scatter := noise(x, y) * dissolve
	// The comet leaves at the right as it comes in at the left.
	behind := b.Seconds*0.32 - place - scatter
	behind -= math.Floor(behind)
	comet := clamp(behind/0.03) * clamp((sweep-behind)/0.08)
	// Finishing, the bar fills from the left.
	fill := clamp((b.Whole*(1+dissolve+0.03) - place - scatter) / 0.03)
	strength := math.Max(comet*(1-b.Whole), fill) * clamp(b.Presence*2-noise(x, y+67))
	if strength <= 0.02 {
		return trough
	}
	phase := math.Floor(place*50)/50*spread + strayOf(x, y)
	paint := colorAt(rainbow, phase-b.Seconds/loopSeconds)
	if b.Look == Done || b.Look == Canceled {
		own := mint
		if b.Look == Canceled {
			own = alarm
		}
		paint = mix(paint, colorAt(own, phase*2-b.Seconds/finishedSeconds), ease(b.Turned))
	}
	return mix(trough, paint, strength)
}
