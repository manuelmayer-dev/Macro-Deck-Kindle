package main

import (
	"image"
	"image/color"
	"testing"
)

func TestCellsAreSquareAndTheGridIsCentred(t *testing.T) {
	d := newDisplay(true, true)
	d.setLayout(4, 3, 40, true)

	first, last := d.keyRect(cell{0, 0}), d.keyRect(cell{3, 2})
	if first.Dx() != first.Dy() {
		t.Fatalf("cell is %dx%d, want square", first.Dx(), first.Dy())
	}
	left, right := first.Min.X, d.width-last.Max.X
	if left-right > 1 || right-left > 1 {
		t.Fatalf("grid not centred: %d px left, %d px right", left, right)
	}
	if first.Min.Y < 40 {
		t.Fatalf("grid overlaps the status bar at y=%d", first.Min.Y)
	}
}

func TestAWidePictureIsLetterboxedNotStretched(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 200, 100))
	for i := range src.Pix {
		src.Pix[i] = 0
	}

	out := fitGray(src, 100, 100)

	if got := out.GrayAt(50, 10).Y; got != 255 {
		t.Fatalf("expected paper above the picture, got %d", got)
	}
	if got := out.GrayAt(50, 50); got != (color.Gray{Y: 0}) {
		t.Fatalf("expected the picture in the middle, got %v", got)
	}
}
