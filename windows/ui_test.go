package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The popup opens, runs, finishes and leaves without a jump in height or fade.
// With PREVIEW set to a folder, it saves what it drew.
func TestPopupMovesSmoothly(t *testing.T) {
	const scale = 2
	ink, p := NewInk(scale, nil), NewPopup()
	w, h := WindowSize(scale)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	item := func(id, name string, from, end, ms int) (Download, bool) {
		if ms < from {
			return Download{}, false
		}
		d := Download{ID: id, Name: name, Started: at(from), Received: int64(min(ms, end)-from) * 3400, Speed: 3.4e6, grew: true, lastGrew: at(min(ms, end))}
		if ms >= end {
			d.Status, d.Speed, d.Ended = Done, 0, at(end)
		}
		return d, true
	}
	lastH, lastA, drawn := 0.0, 0.0, 0
	for ms := 0; ms <= 20000; ms += 33 {
		var list []Download
		if d, ok := item("a", "mountain-sunrise-timelapse-full-length.mp4", 100, 9000, ms); ok {
			list = append(list, d)
		}
		if d, ok := item("b", "wallpaper-pack.zip", 4000, 12000, ms); ok {
			list = append(list, d)
		}
		p.Update(list, at(ms))
		if !p.Step(at(ms)) {
			lastH, lastA = 0, p.Alpha()
			continue
		}
		drawn++
		if lastH > 0 && (p.height()-lastH > 12 || lastH-p.height() > 12) {
			t.Fatalf("height jumped at %d ms: %.1f to %.1f", ms, lastH, p.height())
		}
		if a := p.Alpha(); a-lastA > 0.2 || lastA-a > 0.2 {
			t.Fatalf("fade jumped at %d ms: %.2f to %.2f", ms, lastA, a)
		}
		lastH, lastA = p.height(), p.Alpha()
		if dir := os.Getenv("PREVIEW"); dir != "" && drawn%60 == 40 {
			p.Draw(img, ink)
			out, _ := os.Create(filepath.Join(dir, time.UnixMilli(int64(ms)).UTC().Format("05.000")+".png"))
			png.Encode(out, img)
			out.Close()
		}
	}
	if drawn < 400 || p.shown != 0 || len(p.rows) != 0 {
		t.Fatalf("drew %d frames, ended with %d rows at %.2f", drawn, len(p.rows), p.shown)
	}
}

func TestHideLastsUntilTheNextDownload(t *testing.T) {
	p := NewPopup()
	a, b := Download{ID: "a", Name: "a"}, Download{ID: "b", Name: "b"}
	now := t0
	run := func(list ...Download) bool {
		shown := false
		for range 40 {
			now = now.Add(33 * time.Millisecond)
			p.Update(list, now)
			shown = p.Step(now)
		}
		return shown
	}
	if !run(a) {
		t.Fatal("not shown")
	}
	p.Hide()
	if run(a) {
		t.Fatal("still there after Hide")
	}
	if !run(a, b) || len(p.rows) != 1 || p.rows[0].ID != "b" {
		t.Fatal("the next download did not bring it back alone")
	}
}

func BenchmarkDraw(b *testing.B) {
	ink, p := NewInk(1.5, nil), NewPopup()
	w, h := WindowSize(1.5)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	p.Update([]Download{{ID: "a", Name: "one.zip"}, {ID: "b", Name: "two.zip"}, {ID: "c", Name: "three.zip"}}, t0)
	for i := range 40 {
		p.Step(t0.Add(time.Duration(i) * 33 * time.Millisecond))
	}
	for b.Loop() {
		p.Draw(img, ink)
	}
}
