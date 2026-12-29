package main

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type step struct {
	at    float64
	files []File
}

func play(steps ...step) (*Watcher, time.Time) {
	w := NewWatcher()
	now := t0
	for _, s := range steps {
		now = t0.Add(time.Duration(s.at * float64(time.Second)))
		w.Look("d", s.files, now)
	}
	return w, now
}

func f(id, name string, size int64) File { return File{ID: id, Name: name, Size: size} }

func only(t *testing.T, w *Watcher) *Download {
	t.Helper()
	if len(w.downloads) != 1 {
		t.Fatalf("want one download, got %d", len(w.downloads))
	}
	return w.downloads[0]
}

func TestBrowserDownloads(t *testing.T) {
	old := f("0", "old.zip", 5)
	cases := map[string]struct {
		steps []step
		name  string
		size  int64
	}{
		"chrome": {[]step{{0, []File{old}}, {1, []File{old, f("1", "Unconfirmed 512.crdownload", 0)}},
			{2, []File{old, f("1", "movie.mp4.crdownload", 1e6)}}, {3, []File{old, f("1", "movie.mp4.crdownload", 2e6)}},
			{4, []File{old, f("1", "movie.mp4", 3e6)}}}, "movie.mp4", 3e6},
		"firefox": {[]step{{0, nil}, {1, []File{f("1", "movie.mp4", 0), f("2", "movie.Ab12Cd3x.mp4.part", 1e6)}},
			{2, []File{f("1", "movie.mp4", 0), f("2", "movie.Ab12Cd3x.mp4.part", 2e6)}}, {3, []File{f("2", "movie.mp4", 3e6)}}}, "movie.mp4", 3e6},
		"copied to its name": {[]step{{0, nil}, {1, []File{f("1", "a.zip.part", 1e6)}}, {2, []File{f("1", "a.zip.part", 2e6)}},
			{2.3, []File{f("9", "a.zip", 2e6)}}}, "a.zip", 2e6},
		"grows under its own name": {[]step{{0, nil}, {1, []File{f("1", "clip.mp4", 0)}}, {2, []File{f("1", "clip.mp4", 1e6)}},
			{3, []File{f("1", "clip.mp4", 3e6)}}, {8, []File{f("1", "clip.mp4", 3e6)}}}, "clip.mp4", 3e6},
		"arrives whole": {[]step{{0, nil}, {1, []File{f("1", "fix.zip", 9e5)}}, {3, []File{f("1", "fix.zip", 9e5)}}}, "fix.zip", 9e5},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w, _ := play(c.steps[:len(c.steps)-1]...)
			if d := only(t, w); d.Over() {
				t.Fatalf("over too early: %+v", d)
			}
			w, _ = play(c.steps...)
			if d := only(t, w); d.Status != Done || d.Name != c.name || d.Received != c.size {
				t.Fatalf("got %+v", d)
			}
		})
	}
}

func TestSpeedPauseResumeCancel(t *testing.T) {
	w := NewWatcher()
	look := func(at float64, files ...File) { w.Look("d", files, t0.Add(time.Duration(at*1e9))) }
	look(0)
	for i := 1; i <= 20; i++ {
		look(float64(i)*0.25, f("1", "a.iso.crdownload", int64(i)*250_000))
	}
	d := only(t, w)
	if d.Speed < 0.95e6 || d.Speed > 1.05e6 {
		t.Fatalf("speed %v", d.Speed)
	}
	look(14, f("1", "a.iso.crdownload", 5e6))
	if d.Status != Paused {
		t.Fatalf("not paused: %+v", d)
	}
	look(15, f("1", "a.iso.crdownload", 6e6))
	if d.Status != Active {
		t.Fatalf("not resumed: %+v", d)
	}
	look(16)
	look(18)
	if d.Status != Canceled {
		t.Fatalf("not canceled: %+v", d)
	}
}

func TestLeavesOtherFilesAlone(t *testing.T) {
	doc, note := f("1", "report.docx", 100), f("2", "notes.txt", 10)
	w, _ := play(step{0, []File{doc, note}},
		step{1, []File{f("1", "report-final.docx", 100), f("2", "notes.txt", 50)}}, // renamed, edited
		step{2, []File{f("2", "notes.txt", 90), f("3", "desktop.ini", 5), f("4", "x.tmp", 5), f("5", "empty.txt", 0)}})
	if len(w.downloads) != 0 {
		t.Fatalf("got %+v", w.downloads[0])
	}
}
