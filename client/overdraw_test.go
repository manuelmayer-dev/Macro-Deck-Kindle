package main

import (
	"image"
	"testing"
	"time"
)

func newTestDisplay() *display {
	d := newDisplay(true, true)
	d.configure(4, 3, 40)
	d.showingKey = true
	d.lastPaint = time.Now().Add(-time.Minute)
	return d
}

func framebufferOf(d *display, stride int, adjust func(x, y int, v byte) byte) []byte {
	fb := make([]byte, stride*panelHeight)
	for y := 0; y < d.height; y++ {
		for x := 0; x < d.width; x++ {
			px, py := d.toPanel(x, y)
			fb[py*stride+px] = adjust(x, y, d.frame.GrayAt(x, y).Y)
		}
	}
	return fb
}

func TestPanelQuantizationIsNotOverdraw(t *testing.T) {
	d := newTestDisplay()
	fb := framebufferOf(d, 608, func(_, _ int, v byte) byte { return v &^ 0x0F })

	if gaveUp := d.repaintOverdrawn(fb, 608, map[cell]int{}); gaveUp || len(d.dirtyCells) != 0 || d.barDirty {
		t.Fatalf("quantized framebuffer flagged as overdraw: %v", d.dirtyCells)
	}
}

func TestForeignDrawingRepaintsOnlyTheCoveredCells(t *testing.T) {
	d := newTestDisplay()
	covered := d.keyRect(cell{1, 1})
	fb := framebufferOf(d, 608, func(x, y int, v byte) byte {
		if image.Pt(x, y).In(covered) {
			return 0
		}
		return v
	})

	d.repaintOverdrawn(fb, 608, map[cell]int{})

	if len(d.dirtyCells) != 1 || !d.dirtyCells[cell{1, 1}] {
		t.Fatalf("expected only cell 1,1 to be repainted, got %v", d.dirtyCells)
	}
}

func TestAPersistentDifferenceDisablesTheCheck(t *testing.T) {
	d := newTestDisplay()
	fb := framebufferOf(d, 608, func(_, _ int, v byte) byte { return 255 - v + 1 })
	repeats := map[cell]int{}

	gaveUp := false
	for i := 0; i <= overdrawMaxRepeats && !gaveUp; i++ {
		gaveUp = d.repaintOverdrawn(fb, 608, repeats)
	}

	if !gaveUp {
		t.Fatal("an unreadable framebuffer must switch the check off instead of repainting forever")
	}
}
