package main

import (
	"fmt"
	"image"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	overdrawInterval = 3 * time.Second
	// eips needs a moment to land a refresh; comparing earlier would flag our own update.
	overdrawSettle = 1500 * time.Millisecond
	// The panel quantizes to 16 greys, so small differences are normal; another app's drawing is not.
	overdrawPixelDelta = 64
	overdrawCellRatio  = 0.04
	overdrawSample     = 3
	// A cell that still differs after this many repaints means our framebuffer reading is wrong.
	overdrawMaxRepeats = 3
)

func readSysInt(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.Atoi(strings.TrimSpace(string(data)))
	return value, err == nil
}

// watchOverdraw repaints cells another process drew over, whichever process that was.
func (d *display) watchOverdraw(quit chan struct{}) {
	bpp, okBpp := readSysInt("/sys/class/graphics/fb0/bits_per_pixel")
	stride, okStride := readSysInt("/sys/class/graphics/fb0/stride")
	if !okBpp || !okStride || bpp != 8 || stride < panelWidth {
		log.Printf("overdraw: disabled, fb0 bpp=%d stride=%d", bpp, stride)
		d.setOverdrawState(fmt.Sprintf("off (fb0 %d bpp)", bpp))
		return
	}
	d.setOverdrawState("watching")
	fb, err := os.Open("/dev/fb0")
	if err != nil {
		log.Printf("overdraw: disabled: %v", err)
		return
	}
	defer fb.Close()

	buf := make([]byte, stride*panelHeight)
	repeats := map[cell]int{}
	ticker := time.NewTicker(overdrawInterval)
	defer ticker.Stop()
	for {
		select {
		case <-quit:
			return
		case <-ticker.C:
		}
		if _, err := fb.ReadAt(buf, 0); err != nil {
			log.Printf("overdraw: disabled: %v", err)
			return
		}
		if d.repaintOverdrawn(buf, stride, repeats) {
			return
		}
	}
}

// repaintOverdrawn returns true when the check gave up on this device.
func (d *display) repaintOverdrawn(fb []byte, stride int, repeats map[cell]int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.showingKey || d.keyWidth == 0 || time.Since(d.lastPaint) < overdrawSettle {
		return false
	}

	regions := map[cell]image.Rectangle{}
	for row := 0; row < d.rows; row++ {
		for column := 0; column < d.columns; column++ {
			c := cell{row, column}
			regions[c] = d.keyRect(c)
		}
	}
	barCell := cell{-1, -1}
	if d.barHeight > 0 {
		regions[barCell] = d.barRect()
	}

	changed := 0
	for c, r := range regions {
		if !d.differs(fb, stride, r) {
			delete(repeats, c)
			continue
		}
		repeats[c]++
		if repeats[c] > overdrawMaxRepeats {
			log.Printf("overdraw: disabled, cell %v still differs after %d repaints", c, overdrawMaxRepeats)
			d.overdrawState = "off (framebuffer unreadable)"
			return true
		}
		if c == barCell {
			d.barDirty = true
		} else {
			d.dirtyCells[c] = true
		}
		changed++
	}
	if changed > 0 {
		log.Printf("overdraw: repainting %d region(s) another process drew over", changed)
		d.overdrawRepaints += changed
		d.scheduleLocked()
	}
	return false
}

func (d *display) differs(fb []byte, stride int, r image.Rectangle) bool {
	total, off := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y += overdrawSample {
		for x := r.Min.X; x < r.Max.X; x += overdrawSample {
			total++
			px, py := d.toPanel(x, y)
			delta := int(fb[py*stride+px]) - int(d.frame.GrayAt(x, y).Y)
			if delta > overdrawPixelDelta || delta < -overdrawPixelDelta {
				off++
			}
		}
	}
	return total > 0 && float64(off)/float64(total) > overdrawCellRatio
}

func (d *display) setOverdrawState(state string) {
	d.mu.Lock()
	d.overdrawState = state
	d.mu.Unlock()
}
