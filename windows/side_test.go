package main

import (
	"image"
	"image/png"
	"os"
	"testing"
)

// With SIDE set to a file, saves the installer's side picture.
func TestSidePicture(t *testing.T) {
	path := os.Getenv("SIDE")
	if path == "" {
		t.Skip("only for building the installer")
	}
	const w, h, px = 328, 628, 24
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bar := Bar{Columns: h/px + 1, Rows: w/px + 1, Seconds: 1, Whole: 0.72, Presence: 1}
	for y := range h {
		for x := range w {
			over(img.Pix[img.PixOffset(x, y):], bar.At((h-1-y)/px, x/px), 1)
		}
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := png.Encode(out, img); err != nil {
		t.Fatal(err)
	}
}
