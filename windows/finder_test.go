package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// drive is a pretend drive that tells the finder what changes on it.
type drive struct {
	f     *Finder
	w     *Watcher
	now   time.Time
	files map[string]File
	marks map[string]bool
}

func newDrive() *drive {
	d := &drive{w: NewWatcher(), now: t0, files: map[string]File{}, marks: map[string]bool{}}
	d.f = NewFinder(func(p string) (File, error) {
		f, ok := d.files[p]
		if !ok {
			return File{}, errors.New("gone")
		}
		return f, nil
	}, func(p string) bool { return d.marks[p] })
	return d
}

func (d *drive) write(path, id string, size int64) {
	_, had := d.files[path]
	d.files[path] = File{ID: id, Size: size, Modified: d.now}
	d.f.Note(Change{Path: path, Added: !had}, d.now)
}

func (d *drive) rename(from, to string, told bool) {
	d.files[to] = d.files[from]
	delete(d.files, from)
	if told {
		d.f.Note(Change{Path: to, Old: from}, d.now)
	}
}

func (d *drive) wait(seconds float64) {
	for range int(seconds * 4) {
		d.now = d.now.Add(250 * time.Millisecond)
		d.f.Look(d.w, []string{p("/u/Downloads")}, d.now)
	}
}

func p(path string) string { return filepath.FromSlash(path) }

func TestFindsUnfinishedDownloadsAnywhere(t *testing.T) {
	for _, told := range []bool{true, false} {
		d := newDrive()
		for i := 1; i <= 12; i++ {
			d.write(p("/u/Desktop/movie.mp4.crdownload"), "1", int64(i)*1e6)
			d.wait(0.5)
		}
		if one := only(t, d.w); one.Over() || one.Speed < 1.5e6 || one.Speed > 2.5e6 {
			t.Fatalf("while running: %+v", one)
		}
		d.rename(p("/u/Desktop/movie.mp4.crdownload"), p("/u/Desktop/movie.mp4"), told)
		d.wait(1)
		if one := only(t, d.w); one.Status != Done || one.Path() != p("/u/Desktop/movie.mp4") {
			t.Fatalf("at the end (told %v): %+v", told, one)
		}
		d.wait(75)
		if len(d.w.downloads)+len(d.f.spots) != 0 {
			t.Fatal("not forgotten afterwards")
		}
	}
}

func TestFindsMarkedFiles(t *testing.T) {
	d := newDrive()
	d.write(p("/u/Pictures/a.tmp"), "1", 5e5)
	d.rename(p("/u/Pictures/a.tmp"), p("/u/Pictures/cat.png"), true)
	d.marks[p("/u/Pictures/cat.png")] = true
	d.wait(3)
	if one := only(t, d.w); one.Status != Done || one.Name != "cat.png" {
		t.Fatalf("got %+v", one)
	}
	// Moving it is not another download.
	d.files[p("/u/Desktop/cat.png")] = d.files[p("/u/Pictures/cat.png")]
	d.marks[p("/u/Desktop/cat.png")] = true
	delete(d.files, p("/u/Pictures/cat.png"))
	d.f.Note(Change{Path: p("/u/Desktop/cat.png"), Added: true}, d.now)
	d.wait(6)
	only(t, d.w)
}

func TestFinderLeavesOtherFilesAlone(t *testing.T) {
	d := newDrive()
	d.write(p("/u/Documents/letter.docx"), "1", 100) // saved by the person
	d.files[p("/u/Documents/unzipped.txt")] = File{ID: "2", Size: 9, Modified: t0.Add(-time.Hour)}
	d.marks[p("/u/Documents/unzipped.txt")] = true
	d.f.Note(Change{Path: p("/u/Documents/unzipped.txt"), Added: true}, d.now)
	d.files[p("/u/Documents/old.pdf")] = File{ID: "3", Size: 9, Modified: d.now} // an old download, edited
	d.marks[p("/u/Documents/old.pdf")] = true
	d.f.Note(Change{Path: p("/u/Documents/old.pdf")}, d.now)
	d.write(p("/u/Downloads/x.zip.crdownload"), "4", 9) // the folder is watched whole already
	d.wait(8)
	if len(d.w.downloads) != 0 {
		t.Fatalf("got %+v", d.w.downloads[0])
	}
	for path, want := range map[string]bool{
		`Users\me\Desktop\a.zip`: false, `Games\mod.zip`: false, `Users\me\AppData\Local\Temp\a.part`: true,
		`Windows\a.part`: true, `Users\me\.cache\a.part`: true, `$Recycle.Bin\x\a.zip`: true, `code\node_modules\a.part`: true,
	} {
		if offLimits(path) != want {
			t.Errorf("offLimits(%q) is %v", path, !want)
		}
	}
}
