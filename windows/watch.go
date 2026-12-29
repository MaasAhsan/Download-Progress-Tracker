package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// File is one entry of a watched folder. ID stays the same when the file is renamed,
// which is how a browser's temporary file is followed to its final name.
type File struct {
	ID       string
	Name     string
	Size     int64
	Modified time.Time
}

type Status int

const (
	Active Status = iota
	Paused
	Done
	Canceled
)

type Download struct {
	ID       string
	Folder   string
	Name     string
	Status   Status
	Received int64
	Speed    float64 // bytes a second
	Started  time.Time
	Ended    time.Time

	fileName  string
	partial   bool
	grew      bool
	lastGrew  time.Time
	missingAt time.Time
	marks     []mark
}

type mark struct {
	at   time.Time
	size int64
}

func (d *Download) Over() bool { return d.Status == Done || d.Status == Canceled }

const (
	speedWindow = 3 * time.Second
	// A whole file that appears at once is done after this long without growing.
	settleNew = 1200 * time.Millisecond
	// A file that was growing under its own name is done after this long without growing.
	settleGrown = 4 * time.Second
	pauseAfter  = 8 * time.Second
	// A temporary file may be gone for a moment while it is renamed or replaced.
	goneAfter = 1500 * time.Millisecond
	keepOver  = time.Minute
)

var partials = []string{".crdownload", ".part", ".partial", ".opdownload", ".download", ".fdmdownload", ".filepart"}

var unconfirmed = regexp.MustCompile(`(?i)^(unconfirmed \d+|\{?[0-9a-f-]{30,}\}?)$`)

// cleanName gives the name to show, and whether the file is a browser's unfinished one.
func cleanName(name string) (string, bool) {
	lower := strings.ToLower(name)
	for _, ext := range partials {
		if strings.HasSuffix(lower, ext) {
			base := name[:len(name)-len(ext)]
			if base == "" || unconfirmed.MatchString(base) {
				return "Download", true
			}
			// Firefox: "photo.Ab12Cd3.zip.part" stands for "photo.zip".
			if ext == ".part" {
				parts := strings.Split(base, ".")
				if n := len(parts); n >= 3 && len(parts[n-2]) == 8 && firefoxTag.MatchString(parts[n-2]) {
					base = strings.Join(append(parts[:n-2:n-2], parts[n-1]), ".")
				}
			}
			return base, true
		}
	}
	return name, false
}

var firefoxTag = regexp.MustCompile(`^[A-Za-z0-9_-]{8}$`)

func ignored(name string) bool {
	lower := strings.ToLower(name)
	return lower == "desktop.ini" || lower == "thumbs.db" || strings.HasPrefix(name, ".") ||
		strings.HasPrefix(name, "~$") || strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".lnk")
}

// Watcher turns folder listings into downloads. It never opens a file's contents.
type Watcher struct {
	seen      map[string]map[string]int64 // folder, file ID, size
	empty     map[string]bool             // came empty, so what fills them is new
	downloads []*Download
}

func NewWatcher() *Watcher {
	return &Watcher{seen: map[string]map[string]int64{}, empty: map[string]bool{}}
}

// Look takes one folder's listing. The first one only says what was there already.
func (w *Watcher) Look(folder string, files []File, now time.Time) {
	before, known := w.seen[folder]
	current := make(map[string]int64, len(files))
	byID := make(map[string]File, len(files))
	for _, f := range files {
		if ignored(f.Name) {
			continue
		}
		current[f.ID] = f.Size
		byID[f.ID] = f
	}
	w.seen[folder] = current
	if !known {
		return
	}

	for _, d := range w.downloads {
		if d.Folder != folder {
			continue
		}
		f, here := byID[d.ID]
		if here {
			d.missingAt = time.Time{}
			w.follow(d, f, now)
			delete(byID, d.ID)
			continue
		}
		if d.Over() {
			continue
		}
		if d.missingAt.IsZero() {
			d.missingAt = now
		}
		// Some programs copy the finished file to its name instead of renaming it.
		if whole, ok := finalOf(d, byID, before); ok {
			d.ID = whole.ID
			d.missingAt = time.Time{}
			w.follow(d, whole, now)
			delete(byID, whole.ID)
		} else if now.Sub(d.missingAt) >= goneAfter {
			d.Status, d.Speed, d.Ended = Canceled, 0, now
		}
	}

	for id, f := range byID {
		old, wasHere := before[id]
		_, partial := cleanName(f.Name)
		// Firefox holds the final name with an empty file; nothing has arrived in it.
		if wasHere && f.Size <= old || !wasHere && f.Size == 0 && !partial {
			if !wasHere {
				w.empty[id] = true
			}
			continue
		}
		// An old file that grows was edited, not downloaded.
		if wasHere && !partial && !w.empty[id] {
			continue
		}
		delete(w.empty, id)
		d := &Download{ID: id, Folder: folder, Started: now, lastGrew: now}
		if wasHere {
			d.grew = true
			d.marks = []mark{{now.Add(-500 * time.Millisecond), old}}
		}
		w.follow(d, f, now)
		w.downloads = append(w.downloads, d)
	}
	w.prune(now)
}

func finalOf(d *Download, byID map[string]File, before map[string]int64) (File, bool) {
	if !d.partial || d.Received == 0 {
		return File{}, false
	}
	for id, f := range byID {
		old, wasHere := before[id]
		if f.Size >= d.Received && f.Name == d.Name && (!wasHere || old < f.Size) {
			return f, true
		}
	}
	return File{}, false
}

func (w *Watcher) follow(d *Download, f File, now time.Time) {
	wasPartial := d.partial
	d.Name, d.partial = cleanName(f.Name)
	d.fileName = f.Name
	if f.Size > d.Received {
		if d.Received > 0 {
			d.grew = true
		}
		if d.Over() {
			// It only stopped for a while.
			d.Status, d.Ended = Active, time.Time{}
			d.marks = nil
		}
		d.lastGrew = now
		if d.Status == Paused {
			d.Status, d.marks = Active, nil
		}
	}
	d.Received = f.Size
	if d.Over() {
		return
	}

	d.marks = append(d.marks, mark{now, f.Size})
	for len(d.marks) > 2 && now.Sub(d.marks[0].at) > speedWindow {
		d.marks = d.marks[1:]
	}
	first := d.marks[0]
	if span := now.Sub(first.at).Seconds(); span >= 0.4 {
		d.Speed = max(0, float64(f.Size-first.size)/span)
	}

	still := now.Sub(d.lastGrew)
	finish := false
	switch {
	case d.partial:
		if still >= pauseAfter {
			d.Status, d.Speed = Paused, 0
		}
	case wasPartial:
		finish = true
	case d.grew:
		finish = still >= settleGrown
	default:
		finish = still >= settleNew
	}
	if finish {
		d.Status, d.Speed = Done, 0
		d.Ended = now
	}
}

func (w *Watcher) prune(now time.Time) {
	kept := w.downloads[:0]
	for _, d := range w.downloads {
		if !d.Over() || now.Sub(d.Ended) < keepOver {
			kept = append(kept, d)
		}
	}
	w.downloads = kept
}

// Took is how long it ran; the wait that proved it finished is not part of it.
func (d *Download) Took(now time.Time) time.Duration {
	end := now
	if d.Status == Done {
		end = d.lastGrew
	} else if d.Over() {
		end = d.Ended
	}
	return max(0, end.Sub(d.Started))
}

// Path is where the file is now.
func (d *Download) Path() string { return filepath.Join(d.Folder, d.fileName) }
