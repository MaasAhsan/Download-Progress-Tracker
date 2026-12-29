//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A real file, written, renamed and found through what Windows says about the drive.
func TestFindsDownloadOnRealDrive(t *testing.T) {
	drives := innerDrives()
	t.Log("drives:", drives)
	dir := filepath.Join(os.Getenv("SystemDrive")+`\`, "tracker test", "deep")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(dir))
	changes := make(chan Change, 1000)
	if os.Getenv("WINEPREFIX") != "" {
		drives = []string{dir + `\`} // Wine doesn't report folders inside the one asked about
	}
	for _, root := range drives {
		go listen(root, changes)
	}
	time.Sleep(time.Second)
	f, w := NewFinder(identifyNew, fromInternet), NewWatcher()
	look := func() {
		time.Sleep(100 * time.Millisecond)
		for n := len(changes); n > 0; n-- {
			c := <-changes
			if filepath.Dir(c.Path) == dir {
				t.Logf("%+v", c)
			}
			f.Note(c, time.Now())
		}
		f.Look(w, nil, time.Now())
	}
	part := filepath.Join(dir, "a.zip.crdownload")
	out, err := os.Create(part)
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		out.Write(make([]byte, 100_000))
		look()
	}
	out.Close()
	if d := only(t, w); d.Received < 900_000 || d.Over() {
		t.Fatalf("while running: %+v", d)
	}
	if err := os.Rename(part, filepath.Join(dir, "a.zip")); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		look()
	}
	if d := only(t, w); d.Status != Done || d.Name != "a.zip" {
		t.Fatalf("at the end: %+v", d)
	}
}
