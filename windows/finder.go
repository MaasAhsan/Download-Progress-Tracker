package main

import (
	"path/filepath"
	"strings"
	"time"
)

// Finder picks downloads out of everything that changes on the drives, so a file can be
// followed wherever an app saves it. A file counts as a download when it has a name that
// apps give to unfinished downloads, or when it is new and Windows has marked it as
// coming from the internet.
type Finder struct {
	Identify func(path string) (File, error)
	Marked   func(path string) bool
	fresh    map[string]*freshFile
	spots    map[string]*spot
}

// Change is something that happened to a file. Old is its name before a rename.
type Change struct {
	Path, Old string
	Added     bool
}

type freshFile struct {
	last  time.Time
	tries int
}

// spot is a folder with a download in it, and the names there that belong to downloads.
type spot struct {
	names map[string]bool
	since time.Time
}

const (
	maxFresh    = 4000
	freshFor    = 10 * time.Minute
	justWritten = 45 * time.Second
)

func NewFinder(identify func(string) (File, error), marked func(string) bool) *Finder {
	return &Finder{identify, marked, map[string]*freshFile{}, map[string]*spot{}}
}

var systemFolders = map[string]bool{
	"windows": true, "windows.old": true, "program files": true, "program files (x86)": true,
	"programdata": true, "system volume information": true, "recovery": true, "config.msi": true,
	"msocache": true,
}

// offLimits says a path inside a drive is where programs keep their own files.
func offLimits(inside string) bool {
	parts := strings.FieldsFunc(strings.ToLower(inside), func(r rune) bool { return r == '\\' || r == '/' })
	for i, part := range parts {
		if i == 0 && systemFolders[part] || part == "appdata" || part == "node_modules" ||
			i < len(parts)-1 && (part[0] == '.' || part[0] == '$') {
			return true
		}
	}
	return false
}

func (f *Finder) Note(c Change, now time.Time) {
	folder, name := filepath.Split(c.Path)
	folder = filepath.Clean(folder)
	s := f.spots[folder]

	if c.Old != "" {
		if was := f.fresh[c.Old]; was != nil {
			delete(f.fresh, c.Old)
			f.fresh[c.Path] = &freshFile{last: now}
		}
		if s != nil && s.names[filepath.Base(c.Old)] && filepath.Dir(c.Old) == folder {
			s.names[name] = true
			return
		}
	}
	if ignored(name) {
		if c.Added && len(f.fresh) < maxFresh {
			f.fresh[c.Path] = &freshFile{last: now} // it may be renamed to something real
		}
		return
	}
	if _, partial := cleanName(name); partial {
		f.follow(c.Path, now)
		return
	}
	if s != nil {
		for one := range s.names {
			if final, partial := cleanName(one); partial && final == name {
				s.names[name] = true
				return
			}
		}
	}
	if was := f.fresh[c.Path]; was != nil {
		was.last, was.tries = now, 0
	} else if c.Added && len(f.fresh) < maxFresh {
		f.fresh[c.Path] = &freshFile{last: now}
	}
}

func (f *Finder) follow(path string, now time.Time) {
	folder, name := filepath.Dir(path), filepath.Base(path)
	s := f.spots[folder]
	if s == nil {
		s = &spot{names: map[string]bool{}, since: now}
		f.spots[folder] = s
	}
	s.names[name] = true
	delete(f.fresh, path)
}

// Look checks what is new and passes the files that are downloads to the watcher.
// Folders in covered are watched whole already.
func (f *Finder) Look(w *Watcher, covered []string, now time.Time) {
	skip := map[string]bool{}
	for _, folder := range covered {
		skip[strings.ToLower(filepath.Clean(folder))] = true
	}
	known := map[string]bool{}
	busy := map[string]bool{}
	for _, d := range w.downloads {
		known[d.ID] = true
		busy[d.Folder] = true
	}

	for path, file := range f.fresh {
		quiet := now.Sub(file.last)
		if quiet > freshFor || skip[strings.ToLower(filepath.Dir(path))] {
			delete(f.fresh, path)
			continue
		}
		// The mark comes last, so look once the file is quiet and once more later.
		if ignored(filepath.Base(path)) || file.tries > 1 || quiet < time.Second || file.tries == 1 && quiet < 4*time.Second {
			continue
		}
		file.tries++
		got, err := f.Identify(path)
		switch {
		case err != nil:
			delete(f.fresh, path)
		case known[got.ID]:
			delete(f.fresh, path) // a download that was moved here
		case got.Size == 0 || now.Sub(got.Modified) > justWritten:
			// Copied and unzipped files keep their older time.
		case f.Marked(path):
			f.follow(path, now)
		}
	}

	for folder, s := range f.spots {
		if skip[strings.ToLower(folder)] {
			delete(f.spots, folder)
			continue
		}
		if !busy[folder] && now.Sub(s.since) > 10*time.Second {
			delete(f.spots, folder)
			delete(w.seen, folder)
			continue
		}
		if _, ok := w.seen[folder]; !ok {
			w.Look(folder, nil, now) // whatever is followed here is new
		}
		var files []File
		for name := range s.names {
			got, err := f.Identify(filepath.Join(folder, name))
			if err != nil {
				// If the news of its rename was lost, its final name still tells.
				final, partial := cleanName(name)
				if !partial || s.names[final] {
					continue
				}
				got, err = f.Identify(filepath.Join(folder, final))
				if err != nil || !known[got.ID] {
					continue
				}
				s.names[final] = true
				name = final
			}
			got.Name = name
			files = append(files, got)
		}
		w.Look(folder, files, now)
	}
}
