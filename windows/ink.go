package main

import (
	_ "embed"
	"image"
	"math"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/Inter-Medium.otf
var interMedium []byte

//go:embed assets/Inter-SemiBold.otf
var interSemi []byte

var (
	colCard        = hex(0x222222)
	colEdge        = hex(0x3a3a3a)
	colText        = hex(0xededed)
	colDim         = hex(0xa0a0a0)
	colDone        = hex(0x5fdc97)
	colFail        = hex(0xff7a70)
	colButton      = hex(0x333333)
	colButtonHover = hex(0x444444)
)

const textSize = 13.5

type typeface struct {
	font *sfnt.Font
	face font.Face
}

// Ink draws at one display scale.
type Ink struct {
	scale        float64
	medium, semi []typeface // the first is Inter, the rest cover what it lacks
	base         *image.RGBA
	baseTop      float64
	buf          sfnt.Buffer
}

func NewInk(scale float64, fallback []*sfnt.Font) *Ink {
	load := func(data []byte) []typeface {
		f, err := opentype.Parse(data)
		if err != nil {
			panic(err)
		}
		var out []typeface
		for _, one := range append([]*sfnt.Font{f}, fallback...) {
			face, err := opentype.NewFace(one, &opentype.FaceOptions{Size: textSize * scale, DPI: 72, Hinting: font.HintingNone})
			if err == nil {
				out = append(out, typeface{one, face})
			}
		}
		return out
	}
	return &Ink{scale: scale, medium: load(interMedium), semi: load(interSemi)}
}

func (k *Ink) pick(faces []typeface, r rune) typeface {
	for _, t := range faces {
		if i, err := t.font.GlyphIndex(&k.buf, r); err == nil && i != 0 {
			return t
		}
	}
	return faces[0]
}

// drawable leaves out marks that could reorder or hide part of a file's name.
func drawable(r rune) bool { return unicode.IsPrint(r) }

func (k *Ink) width(s string, faces []typeface) float64 {
	var w fixed.Int26_6
	for _, r := range s {
		if drawable(r) {
			a, _ := k.pick(faces, r).face.GlyphAdvance(r)
			w += a
		}
	}
	return float64(w) / 64 / k.scale
}

// fit shortens a name in its middle, so its ending still shows.
func (k *Ink) fit(s string, faces []typeface, room float64) string {
	if k.width(s, faces) <= room {
		return s
	}
	r := []rune(s)
	for keep := len(r) - 1; keep > 1; keep-- {
		tail := min(keep/2, 9)
		short := string(r[:keep-tail]) + "…" + string(r[len(r)-tail:])
		if k.width(short, faces) <= room {
			return short
		}
	}
	return "…"
}

func over(p []uint8, c rgb, a float64) {
	b := 1 - a
	p[0] = uint8(c.r*a + float64(p[0])*b + 0.5)
	p[1] = uint8(c.g*a + float64(p[1])*b + 0.5)
	p[2] = uint8(c.b*a + float64(p[2])*b + 0.5)
	p[3] = uint8(255*a + float64(p[3])*b + 0.5)
}

// text draws s with its capitals centred on y, and nothing below clip.
func (k *Ink) text(img *image.RGBA, s string, faces []typeface, x, y, clip float64, c rgb, alpha float64) {
	if alpha <= 0 {
		return
	}
	dot := fixed.Point26_6{X: fixed.Int26_6(x * k.scale * 64), Y: fixed.Int26_6(math.Round((y+textSize*0.364)*k.scale) * 64)}
	limit := min(float64(img.Rect.Max.Y), clip*k.scale)
	for _, r := range s {
		if !drawable(r) {
			continue
		}
		face := k.pick(faces, r).face
		box, mask, at, advance, ok := face.Glyph(dot, r)
		dot.X += advance
		if !ok {
			continue
		}
		box2 := box.Intersect(img.Rect)
		for py := box2.Min.Y; py < box2.Max.Y && float64(py) < limit; py++ {
			for px := box2.Min.X; px < box2.Max.X; px++ {
				_, _, _, a := mask.At(at.X+px-box.Min.X, at.Y+py-box.Min.Y).RGBA()
				if a > 0 {
					over(img.Pix[img.PixOffset(px, py):], c, float64(a)/65535*alpha)
				}
			}
		}
	}
}

// fill paints a square-cornered box on whole screen pixels.
func (k *Ink) fill(img *image.RGBA, x, y, w, h, clip float64, c rgb, alpha float64) {
	at := func(v float64) int { return int(math.Round(v * k.scale)) }
	box := image.Rect(at(x), at(y), at(x+w), min(at(y+h), at(math.Min(clip, 1e6)))).Intersect(img.Rect)
	for py := box.Min.Y; py < box.Max.Y; py++ {
		for px := box.Min.X; px < box.Max.X; px++ {
			over(img.Pix[img.PixOffset(px, py):], c, alpha)
		}
	}
}

// distance to a rounded box's edge: negative inside.
func distance(px, py, x, y, w, h, r float64) float64 {
	dx := math.Abs(px-x-w/2) - w/2 + r
	dy := math.Abs(py-y-h/2) - h/2 + r
	return math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - r
}

func (k *Ink) round(img *image.RGBA, x, y, w, h, r float64, c rgb) {
	s := k.scale
	box := image.Rect(int(x*s)-1, int(y*s)-1, int((x+w)*s)+2, int((y+h)*s)+2).Intersect(img.Rect)
	for py := box.Min.Y; py < box.Max.Y; py++ {
		for px := box.Min.X; px < box.Max.X; px++ {
			d := distance(float64(px)+0.5, float64(py)+0.5, x*s, y*s, w*s, h*s, r*s)
			if a := clamp(0.5 - d); a > 0 {
				over(img.Pix[img.PixOffset(px, py):], c, a)
			}
		}
	}
}

// card clears img and draws the empty card with its shadow, kept while its height stays.
func (k *Ink) card(img *image.RGBA, x, y, w, h float64) {
	if k.base == nil || k.base.Rect != img.Rect || k.baseTop != y {
		if k.base == nil || k.base.Rect != img.Rect {
			k.base = image.NewRGBA(img.Rect)
		}
		k.baseTop = y
		clear(k.base.Pix)
		s := k.scale
		const radius, reach = 12.0, 24.0
		black := rgb{}
		for py := range k.base.Rect.Dy() {
			if float64(py) < (y-margin)*s {
				continue
			}
			for px := range k.base.Rect.Dx() {
				fx, fy := float64(px)+0.5, float64(py)+0.5
				p := k.base.Pix[k.base.PixOffset(px, py):]
				d := distance(fx, fy, x*s, y*s, w*s, h*s, radius*s)
				if d > -1 {
					fall := clamp(1 - distance(fx, fy, x*s, (y+3)*s, w*s, h*s, radius*s)/(reach*s))
					if fall > 0 {
						over(p, black, 0.34*fall*fall*fall)
					}
				}
				if a := clamp(0.5 - d); a > 0 {
					over(p, colEdge, a)
				}
				if a := clamp(0.5 - d - s); a > 0 {
					over(p, colCard, a)
				}
			}
		}
	}
	copy(img.Pix, k.base.Pix)
}
