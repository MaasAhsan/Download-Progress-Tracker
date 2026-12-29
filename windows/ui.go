package main

import (
	"fmt"
	"image"
	"math"
	"time"
)

// Everything here is in pixels at 100% display scale.
const (
	cardWidth = 380.0
	margin    = 28.0 // room for the shadow
	padX      = 16.0
	padTop    = 13.0
	padBottom = 12.0
	headH     = 20.0
	headGap   = 7.0
	pixel     = 6.0
	barCols   = 58
	barRows   = 4
	barH      = pixel * barRows
	rowGap    = 14.0
	footGap   = 9.0
	footH     = 28.0
	maxRows   = 3

	lingerFor   = 5 * time.Second
	pausedFor   = 20 * time.Second
	rowSeconds  = 0.38
	cardSeconds = 0.34
	turnSeconds = 0.9
	slide       = 18.0
)

type Row struct {
	Download
	open   float64 // 0 to 1, before easing
	leave  bool
	whole  float64
	turned float64
}

// offset keeps bars side by side out of step.
func (r *Row) offset() float64 { return float64(r.Started.UnixMilli()%7000) / 1000 }

type Button struct {
	Label string
	Box   [4]float64 // left, top, right, bottom in the window, at 100%
}

// Popup is what the window shows and how it is moving. It knows nothing of Windows.
type Popup struct {
	rows    []*Row
	hidden  map[string]bool
	shown   float64
	total   int
	hiding  bool
	last    time.Time
	start   time.Time
	Still   bool // the person asked for less motion
	Hover   string
	buttons []Button
}

func NewPopup() *Popup { return &Popup{hidden: map[string]bool{}} }

func wanted(d *Download, now time.Time) bool {
	switch {
	case d.Over():
		return now.Sub(d.Ended) < lingerFor
	case d.Status == Paused:
		return now.Sub(d.lastGrew) < pausedFor
	}
	return true
}

// Update takes the watcher's downloads, oldest first.
func (p *Popup) Update(list []Download, now time.Time) {
	alive := map[string]bool{}
	var show []Download
	for _, d := range list {
		alive[d.ID] = true
		if wanted(&d, now) && !p.hidden[d.ID] {
			show = append(show, d)
		}
	}
	for id := range p.hidden {
		if !alive[id] {
			delete(p.hidden, id)
		}
	}
	p.total = len(show)
	if len(show) > maxRows {
		show = show[len(show)-maxRows:]
	}
	if len(show) > 0 {
		p.hiding = false
	}
	fresh := map[string]Download{}
	for _, d := range show {
		fresh[d.ID] = d
	}
	for _, row := range p.rows {
		d, ok := fresh[row.ID]
		row.leave = !ok
		if ok {
			row.Download = d
			delete(fresh, row.ID)
		}
	}
	for _, d := range show {
		if _, isNew := fresh[d.ID]; isNew {
			p.rows = append(p.rows, &Row{Download: d})
		}
	}
}

// Hide puts away what is there now; the next download brings the popup back.
func (p *Popup) Hide() {
	for _, row := range p.rows {
		p.hidden[row.ID] = true
		row.leave = true
	}
	p.hiding = true
}

// Reset shows again what Hide put away.
func (p *Popup) Reset() { p.hidden = map[string]bool{} }

func (p *Popup) Newest() *Row {
	for i := len(p.rows) - 1; i >= 0; i-- {
		if !p.rows[i].leave {
			return p.rows[i]
		}
	}
	return nil
}

func toward(v, goal, step float64) float64 {
	if v < goal {
		return math.Min(goal, v+step)
	}
	return math.Max(goal, v-step)
}

func goal(yes bool) float64 {
	if yes {
		return 1
	}
	return 0
}

// Step moves everything on to now, and says whether there is anything to draw.
func (p *Popup) Step(now time.Time) bool {
	if p.start.IsZero() {
		p.start = now
	}
	dt := math.Min(0.1, now.Sub(p.last).Seconds())
	p.last = now
	staying := 0
	for _, row := range p.rows {
		if !row.leave {
			staying++
		}
	}
	p.shown = toward(p.shown, goal(staying > 0), dt/cardSeconds)
	if p.Still {
		p.shown = goal(staying > 0)
	}
	kept := p.rows[:0]
	for _, row := range p.rows {
		// The first row comes with the card, and the last one goes with it.
		alone := staying == 0 || p.shown < 1 && row.open == 0
		switch {
		case alone && !row.leave, p.Still && !row.leave:
			row.open = 1
		case staying > 0:
			row.open = toward(row.open, goal(!row.leave), dt/rowSeconds)
		}
		row.whole += (goal(row.Status == Done) - row.whole) * (1 - math.Exp(-dt*7))
		row.turned = toward(row.turned, goal(row.Over()), dt/turnSeconds)
		if row.leave && (p.shown == 0 || row.open == 0) {
			continue
		}
		kept = append(kept, row)
	}
	p.rows = kept
	return len(p.rows) > 0 && p.shown > 0
}

// Alpha and Drop are the card's fade and how far below its place it is.
func (p *Popup) Alpha() float64 { return ease(p.shown) }
func (p *Popup) Drop() float64  { return (1 - ease(p.shown)) * slide }

func (p *Popup) height() float64 {
	h := padTop + footGap + footH + padBottom
	above := 0.0
	for _, row := range p.rows {
		h += (rowHeight + rowGap*math.Min(1, above)) * ease(row.open)
		above += ease(row.open)
	}
	return h
}

const rowHeight = headH + headGap + barH

// WindowSize is fixed, so only the picture in it changes.
func WindowSize(scale float64) (int, int) {
	h := padTop + footGap + footH + padBottom + (maxRows+1)*(rowHeight+rowGap)
	return int(math.Ceil((cardWidth + 2*margin) * scale)), int(math.Ceil((h + 2*margin) * scale))
}

func (p *Popup) footer() string {
	if len(p.rows) == 1 {
		return figures(&p.rows[0].Download, p.last)
	}
	speed, live := 0.0, 0
	for _, row := range p.rows {
		speed += row.Speed
		if !row.leave {
			live++
		}
	}
	text := fmt.Sprintf("%d downloads", live)
	if live == 1 {
		text = "1 download"
	}
	if p.total > live {
		text = fmt.Sprintf("%d of %d downloads", live, p.total)
	}
	if speed > 0 {
		text += " · " + formatBytes(speed) + "/s"
	}
	return text
}

// Draw paints the popup into img, whose size is WindowSize(ink.scale).
func (p *Popup) Draw(img *image.RGBA, ink *Ink) {
	h := p.height()
	bottom := float64(img.Rect.Dy())/ink.scale - margin
	left, top := margin, bottom-h
	ink.card(img, left, top, cardWidth, h)

	x0, x1 := left+padX, left+cardWidth-padX
	y := top + padTop
	seconds := 0.0
	if !p.Still {
		seconds = p.last.Sub(p.start).Seconds()
	}
	above := 0.0
	for _, row := range p.rows {
		open := ease(row.open)
		at := y + rowGap*math.Min(1, above)
		clip := y + (at-y+rowHeight)*open
		above += open
		note := headline(&row.Download)
		color := colText
		switch row.Status {
		case Done:
			color = colDone
		case Canceled:
			color = colFail
		case Paused:
			color = colDim
		}
		fade := open * open
		noteW := ink.width(note, ink.medium)
		ink.text(img, note, ink.medium, x1-noteW, at+headH/2, clip, color, fade)
		name := ink.fit(row.Name, ink.semi, x1-x0-noteW-16)
		ink.text(img, name, ink.semi, x0, at+headH/2, clip, colText, fade)

		barY := at + headH + headGap
		look := row.Status
		bar := Bar{Columns: barCols, Rows: barRows, Seconds: seconds + row.offset(), Look: look, Whole: row.whole, Turned: row.turned, Presence: 1}
		if look == Canceled {
			// Where the comet was stays, turned red and still.
			bar.Whole = math.Max(row.whole, ease(row.turned)*0.35)
		}
		if p.Still && !row.Over() {
			bar.Whole = 0.5
		}
		for by := range barRows {
			for bx := range barCols {
				ink.fill(img, x0+float64(bx)*pixel, barY+float64(by)*pixel, pixel, pixel, clip, bar.At(bx, by), 1)
			}
		}
		y = clip
	}

	mid := y + footGap + footH/2
	p.buttons = p.buttons[:0]
	right := x1
	for _, label := range []string{"Hide", "Show file"} {
		w := ink.width(label, ink.medium) + 24
		b := Button{label, [4]float64{right - w, mid - footH/2, right, mid + footH/2}}
		p.buttons = append(p.buttons, b)
		back := colButton
		if p.Hover == label {
			back = colButtonHover
		}
		ink.round(img, b.Box[0], b.Box[1], w, footH, 7, back)
		ink.text(img, label, ink.medium, b.Box[0]+12, mid, 1e9, colText, 1)
		right -= w + 6
	}
	ink.text(img, ink.fit(p.footer(), ink.medium, right-x0-8), ink.medium, x0, mid, 1e9, colDim, 1)
}

// Hit names the button at a place in the window, given at 100%.
func (p *Popup) Hit(x, y float64) string {
	for _, b := range p.buttons {
		if x >= b.Box[0] && x < b.Box[2] && y >= b.Box[1] && y < b.Box[3] {
			return b.Label
		}
	}
	return ""
}
