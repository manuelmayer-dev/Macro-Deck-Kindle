package main

import (
	"image"
	"testing"
)

func TestLandscapeMappingRoundTripsEveryPanelPixel(t *testing.T) {
	for _, cw := range []bool{true, false} {
		d := newDisplay(true, true)
		d.rotateCW = cw
		d.setLayout(4, 3, 40, true)
		for py := 0; py < panelHeight; py += 7 {
			for px := 0; px < panelWidth; px += 7 {
				x, y := d.toLogical(px, py)
				if x < 0 || y < 0 || x >= d.width || y >= d.height {
					t.Fatalf("cw=%v: panel %d,%d maps outside the canvas to %d,%d", cw, px, py, x, y)
				}
				if bx, by := d.toPanel(x, y); bx != px || by != py {
					t.Fatalf("cw=%v: panel %d,%d -> %d,%d -> %d,%d", cw, px, py, x, y, bx, by)
				}
			}
		}
	}
}

func TestLandscapeOverdrawIsFoundInTheTurnedCell(t *testing.T) {
	d := newTestDisplay()
	d.setLayout(4, 3, 40, true)
	d.showingKey = true
	d.dirtyCells = map[cell]bool{}
	covered := d.keyRect(cell{3, 2})
	fb := framebufferOf(d, 608, func(x, y int, v byte) byte {
		if image.Pt(x, y).In(covered) {
			return 0
		}
		return v
	})

	d.repaintOverdrawn(fb, 608, map[cell]int{})

	if len(d.dirtyCells) != 1 || !d.dirtyCells[cell{3, 2}] {
		t.Fatalf("expected only cell 3,2, got %v", d.dirtyCells)
	}
}
