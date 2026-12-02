package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"
)

const (
	// The physical panel; the deck is drawn on a logical canvas that is rotated onto it in landscape.
	panelWidth  = 600
	panelHeight = 800
	framePath   = "/tmp/macrodeck-frame.png"
	keyPath     = "/tmp/macrodeck-key.png"
	// Coalesces the burst of keys a folder change sends into one e-ink refresh.
	settleDelay = 120 * time.Millisecond
	// Partial GL16 updates leave faint ghosts behind, so the panel is flashed clean this often while it changes.
	ghostFlashInterval = 15 * time.Minute
	// Levels: a dark theme is anthracite rather than black, so near-white is pushed to paper white after inverting.
	blackPoint = 35
	whitePoint = 218
)

type cell struct{ row, column int }

type widgetArea struct {
	Row     int `json:"row"`
	Column  int `json:"column"`
	Rows    int `json:"rows"`
	Columns int `json:"columns"`
}

const (
	outlineInset  = 5
	outlineWidth  = 2
	outlineRadius = 16
)

type display struct {
	mu     sync.Mutex
	dryRun bool
	invert bool
	// landscape turns the canvas 800x600; rotateCW says which way the Kindle is held (top edge to the right).
	landscape bool
	rotateCW  bool
	width     int
	height    int
	frame     *image.Gray
	// The host's pictures as received; frame is keys plus the outlines drawn on top.
	keys       *image.Gray
	widgets    []widgetArea
	rows       int
	columns    int
	keyWidth   int
	keyHeight  int
	offsetX    int
	offsetY    int
	dirtyCells map[cell]bool
	// Free regions of an offline screen to repaint without a flash, such as typed keypad digits.
	dirtyRects []image.Rectangle
	dirtyAll   bool
	timer      *time.Timer
	showingKey bool
	// Set once eips refuses to place an image at an offset; from then on every update repaints the frame.
	fullFrameOnly bool
	// GL16 redraws greys without the black flash; dropped if this eips build does not know -w.
	waveform          string
	flushes           int
	barHeight         int
	title             string
	statusRight       string
	barDirty          bool
	barRepaintPending bool
	// When the panel was last flashed clean, and whether partial updates have dirtied it since.
	lastFlash time.Time
	lastPaint time.Time
	// Self-healing state for the about page.
	overdrawState    string
	overdrawRepaints int
	partialSince     bool
}

func newDisplay(dryRun, invert bool) *display {
	d := &display{
		dryRun:        dryRun,
		invert:        invert,
		rotateCW:      true,
		dirtyCells:    map[cell]bool{},
		waveform:      "gl16",
		overdrawState: "not started",
	}
	d.resizeCanvasLocked()
	return d
}

func (d *display) resizeCanvasLocked() {
	d.width, d.height = panelWidth, panelHeight
	if d.landscape {
		d.width, d.height = panelHeight, panelWidth
	}
	d.frame = image.NewGray(image.Rect(0, 0, d.width, d.height))
	d.keys = image.NewGray(image.Rect(0, 0, d.width, d.height))
	d.fill(d.background())
	d.layoutCellsLocked()
}

// layoutCellsLocked uses square cells like the other clients and centres the grid below the status bar.
func (d *display) layoutCellsLocked() {
	if d.rows == 0 || d.columns == 0 {
		return
	}
	side := min(d.width/d.columns, (d.height-d.barHeight)/d.rows)
	d.keyWidth, d.keyHeight = side, side
	d.offsetX = (d.width - d.columns*d.keyWidth) / 2
	d.offsetY = d.barHeight + (d.height-d.barHeight-d.rows*d.keyHeight)/2
}

// setLayout applies a grid or orientation change; the whole canvas is redrawn as the host resends every key.
func (d *display) setLayout(rows, columns, barHeight int, landscape bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if rows == d.rows && columns == d.columns && barHeight == d.barHeight && landscape == d.landscape {
		return
	}
	orientationChanged := landscape != d.landscape
	d.rows, d.columns, d.barHeight, d.landscape = rows, columns, barHeight, landscape
	if orientationChanged {
		d.resizeCanvasLocked()
	} else {
		d.fill(d.background())
		d.layoutCellsLocked()
	}
	if d.showingKey && d.barHeight > 0 {
		d.drawBarLocked()
	}
	d.dirtyCells = map[cell]bool{}
	d.dirtyAll = true
	d.scheduleLocked()
}

func (d *display) isLandscape() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.landscape
}

// toLogical maps a panel coordinate (touch) onto the canvas.
func (d *display) toLogical(px, py int) (int, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.landscape {
		return px, py
	}
	if d.rotateCW {
		return panelHeight - 1 - py, px
	}
	return py, panelWidth - 1 - px
}

// toPanel maps a canvas coordinate onto the panel; the inverse of toLogical.
func (d *display) toPanel(x, y int) (int, int) {
	if !d.landscape {
		return x, y
	}
	if d.rotateCW {
		return y, panelHeight - 1 - x
	}
	return panelWidth - 1 - y, x
}

// panelImage rotates a canvas region into panel orientation and reports where it lands on the panel.
func (d *display) panelImage(r image.Rectangle) (*image.Gray, image.Point) {
	if !d.landscape {
		out := image.NewGray(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(out, out.Bounds(), d.frame, r.Min, draw.Src)
		return out, r.Min
	}
	out := image.NewGray(image.Rect(0, 0, r.Dy(), r.Dx()))
	ax, ay := d.toPanel(r.Min.X, r.Min.Y)
	bx, by := d.toPanel(r.Max.X-1, r.Max.Y-1)
	origin := image.Pt(min(ax, bx), min(ay, by))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			px, py := d.toPanel(x, y)
			out.SetGray(px-origin.X, py-origin.Y, d.frame.GrayAt(x, y))
		}
	}
	return out, origin
}

// fitGray scales a picture into w x h keeping its aspect ratio and centres it on paper white,
// so a picture of an unexpected size is never stretched.
func fitGray(src *image.Gray, w, h int) *image.Gray {
	sb := src.Bounds()
	if sb.Dx() == w && sb.Dy() == h {
		return src
	}
	scale := min(float64(w)/float64(sb.Dx()), float64(h)/float64(sb.Dy()))
	fw := max(1, int(float64(sb.Dx())*scale+0.5))
	fh := max(1, int(float64(sb.Dy())*scale+0.5))
	out := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), &image.Uniform{C: color.Gray{Y: 255}}, image.Point{}, draw.Src)
	scaled := scaleGray(src, fw, fh)
	at := image.Pt((w-fw)/2, (h-fh)/2)
	draw.Draw(out, image.Rectangle{Min: at, Max: at.Add(scaled.Bounds().Size())}, scaled, image.Point{}, draw.Src)
	return out
}

// scaleGray resizes a host picture to the cell with bilinear filtering, enough for text on a 167 ppi panel.
func scaleGray(src *image.Gray, w, h int) *image.Gray {
	sb := src.Bounds()
	if sb.Dx() == w && sb.Dy() == h {
		return src
	}
	dst := image.NewGray(image.Rect(0, 0, w, h))
	sx := float64(sb.Dx()) / float64(w)
	sy := float64(sb.Dy()) / float64(h)
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*sy - 0.5
		y0 := max(int(fy), 0)
		y1 := min(y0+1, sb.Dy()-1)
		ty := fy - float64(y0)
		if ty < 0 {
			ty = 0
		}
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*sx - 0.5
			x0 := max(int(fx), 0)
			x1 := min(x0+1, sb.Dx()-1)
			tx := fx - float64(x0)
			if tx < 0 {
				tx = 0
			}
			a := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y0).Y)
			b := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y0).Y)
			c := float64(src.GrayAt(sb.Min.X+x0, sb.Min.Y+y1).Y)
			e := float64(src.GrayAt(sb.Min.X+x1, sb.Min.Y+y1).Y)
			v := (a*(1-tx)+b*tx)*(1-ty) + (c*(1-tx)+e*tx)*ty
			dst.SetGray(x, y, color.Gray{Y: uint8(v + 0.5)})
		}
	}
	return dst
}

// background is paper white in both modes: frame pixels are already inverted and levelled.
func (d *display) background() color.Gray {
	return color.Gray{Y: 255}
}

func (d *display) configure(rows, columns, barHeight int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.rows, d.columns, d.barHeight = rows, columns, barHeight
	d.layoutCellsLocked()
}

func (d *display) cellAt(x, y int) (int, int, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.keyWidth == 0 || d.keyHeight == 0 {
		return 0, 0, false
	}
	column := (x - d.offsetX) / d.keyWidth
	row := (y - d.offsetY) / d.keyHeight
	if x < d.offsetX || y < d.offsetY || column >= d.columns || row >= d.rows {
		return 0, 0, false
	}
	return row, column, true
}

func (d *display) keyRect(c cell) image.Rectangle {
	origin := image.Pt(d.offsetX+c.column*d.keyWidth, d.offsetY+c.row*d.keyHeight)
	return image.Rectangle{Min: origin, Max: origin.Add(image.Pt(d.keyWidth, d.keyHeight))}
}

func (d *display) setKey(row, column int, data []byte) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		log.Printf("decode key %d,%d: %v", row, column, err)
		return
	}
	gray := image.NewGray(img.Bounds())
	// draw.Draw converts to 8-bit luminance; the panel quantizes to its 16 grey levels itself.
	draw.Draw(gray, gray.Bounds(), img, img.Bounds().Min, draw.Src)
	for i, v := range gray.Pix {
		if d.invert {
			v = 255 - v
		}
		gray.Pix[i] = levels(v)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.showingKey {
		// The first key replaces whatever status text eips left on the panel.
		d.fill(d.background())
		d.showingKey = true
		d.dirtyAll = true
		if d.barHeight > 0 {
			d.drawBarLocked()
		}
	}
	c := cell{row, column}
	if row >= d.rows || column >= d.columns {
		return
	}
	draw.Draw(d.keys, d.keyRect(c), fitGray(gray, d.keyWidth, d.keyHeight), image.Point{}, draw.Src)
	d.composeCell(c)
	d.dirtyCells[c] = true
	d.scheduleLocked()
}

func (d *display) clear() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.fill(d.background())
	if d.barHeight > 0 && d.showingKey {
		d.drawBarLocked()
	}
	d.dirtyAll = true
	d.scheduleLocked()
}

func (d *display) fill(c color.Gray) {
	draw.Draw(d.keys, d.keys.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
	draw.Draw(d.frame, d.frame.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
}

func (d *display) setWidgets(widgets []widgetArea) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if equalWidgets(d.widgets, widgets) {
		return
	}
	d.widgets = widgets
	if !d.showingKey {
		return
	}
	for row := 0; row < d.rows; row++ {
		for column := 0; column < d.columns; column++ {
			c := cell{row, column}
			d.composeCell(c)
			d.dirtyCells[c] = true
		}
	}
	d.scheduleLocked()
}

func equalWidgets(a, b []widgetArea) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (d *display) outlineColor() color.Gray {
	if d.invert {
		return color.Gray{Y: 165}
	}
	return color.Gray{Y: 95}
}

// composeCell copies the host picture of one key into the frame and strokes every widget outline crossing it.
func (d *display) composeCell(c cell) {
	r := d.keyRect(c)
	draw.Draw(d.frame, r, d.keys, r.Min, draw.Src)
	stroke, paper := d.outlineColor(), d.background()
	for _, w := range d.widgets {
		area := image.Rect(
			d.offsetX+w.Column*d.keyWidth,
			d.offsetY+w.Row*d.keyHeight,
			d.offsetX+(w.Column+w.Columns)*d.keyWidth,
			d.offsetY+(w.Row+w.Rows)*d.keyHeight)
		clip := area.Intersect(r)
		if clip.Empty() {
			continue
		}
		outer := area.Inset(outlineInset)
		inner := outer.Inset(outlineWidth)
		for y := clip.Min.Y; y < clip.Max.Y; y++ {
			for x := clip.Min.X; x < clip.Max.X; x++ {
				switch {
				case !insideRounded(outer, outlineRadius, x, y):
					// The host paints its tile almost to the key edge; clip it to the outline.
					d.frame.SetGray(x, y, paper)
				case !insideRounded(inner, outlineRadius-outlineWidth, x, y):
					d.frame.SetGray(x, y, stroke)
				}
			}
		}
	}
}

func insideRounded(r image.Rectangle, radius, x, y int) bool {
	if x < r.Min.X || y < r.Min.Y || x >= r.Max.X || y >= r.Max.Y {
		return false
	}
	dx := max(r.Min.X+radius-x, 0, x-(r.Max.X-1-radius))
	dy := max(r.Min.Y+radius-y, 0, y-(r.Max.Y-1-radius))
	return dx*dx+dy*dy <= radius*radius
}

func (d *display) scheduleLocked() {
	if d.timer == nil {
		d.timer = time.AfterFunc(settleDelay, d.flush)
	} else {
		d.timer.Reset(settleDelay)
	}
}

type keyUpdate struct {
	rect image.Rectangle
	png  []byte
}

func (d *display) flush() {
	d.mu.Lock()
	if !d.dirtyAll && !d.barDirty && len(d.dirtyCells) == 0 && len(d.dirtyRects) == 0 {
		d.mu.Unlock()
		return
	}
	// A page change touches most keys at once: repaint everything with a flash, which also clears ghosting.
	// Without a known grid nothing counts as one, or every clock tick would flash the panel.
	pageChange := d.dirtyAll || (d.rows*d.columns > 0 && len(d.dirtyCells)*2 > d.rows*d.columns)
	if !pageChange && d.partialSince && time.Since(d.lastFlash) > ghostFlashInterval {
		pageChange = true
	}
	if pageChange {
		d.lastFlash = time.Now()
		d.partialSince = false
	} else {
		d.partialSince = true
	}
	fullFrame := pageChange || d.fullFrameOnly || d.dryRun
	var frame []byte
	var keys []keyUpdate
	if fullFrame {
		img, _ := d.panelImage(d.frame.Bounds())
		frame = encode(img)
	} else {
		regions := make([]image.Rectangle, 0, len(d.dirtyCells)+1)
		for c := range d.dirtyCells {
			regions = append(regions, d.keyRect(c))
		}
		if d.barDirty {
			regions = append(regions, d.barRect())
		}
		regions = append(regions, d.dirtyRects...)
		for _, r := range regions {
			img, at := d.panelImage(r)
			keys = append(keys, keyUpdate{rect: image.Rectangle{Min: at, Max: at.Add(img.Bounds().Size())}, png: encode(img)})
		}
	}
	d.barDirty = false
	d.flushes++
	log.Printf("refresh #%d: keys=%d full=%v flash=%v waveform=%q", d.flushes, len(d.dirtyCells), fullFrame, pageChange, d.waveform)
	waveform := d.waveform
	d.lastPaint = time.Now()
	d.dirtyAll = false
	d.dirtyCells = map[cell]bool{}
	d.dirtyRects = nil
	d.mu.Unlock()

	if d.dryRun {
		_ = os.WriteFile("frame.png", frame, 0o644)
		return
	}
	if fullFrame {
		args := []string{"-g", framePath}
		if pageChange {
			// A flash uses eips' default full waveform, so no -w is added and none can be dropped.
			args = append(args, "-f")
			waveform = ""
		}
		if err := os.WriteFile(framePath, frame, 0o644); err == nil {
			_ = d.runWithWaveformFallback(d.withWaveform(args, waveform), waveform)
		}
		return
	}
	for _, key := range keys {
		if err := os.WriteFile(keyPath, key.png, 0o644); err != nil {
			log.Printf("write key: %v", err)
			continue
		}
		args := []string{"-g", keyPath, "-x", strconv.Itoa(key.rect.Min.X), "-y", strconv.Itoa(key.rect.Min.Y)}
		if err := d.runWithWaveformFallback(d.withWaveform(args, waveform), waveform); err != nil {
			log.Printf("eips cannot place images at an offset, falling back to full frames")
			d.mu.Lock()
			d.fullFrameOnly = true
			d.dirtyAll = true
			d.scheduleLocked()
			d.mu.Unlock()
			return
		}
	}
}

func (d *display) withWaveform(args []string, waveform string) []string {
	if waveform == "" {
		return args
	}
	return append(args, "-w", waveform)
}

func (d *display) runWithWaveformFallback(args []string, waveform string) error {
	err := runEips(args...)
	if err == nil || waveform == "" {
		return err
	}
	log.Printf("eips rejected -w %s, retrying without a waveform", waveform)
	d.mu.Lock()
	d.waveform = ""
	d.mu.Unlock()
	return runEips(args[:len(args)-2]...)
}

func logDiagnostics() {
	out, _ := exec.Command("eips", "-h").CombinedOutput()
	log.Printf("eips -h:\n%s", out)
	out, _ = exec.Command("ps", "-eo", "pid,stat,comm").CombinedOutput()
	if len(out) == 0 {
		out, _ = exec.Command("ps").CombinedOutput()
	}
	log.Printf("processes:\n%s", out)
}

func levels(v uint8) uint8 {
	switch {
	case v <= blackPoint:
		return 0
	case v >= whitePoint:
		return 255
	default:
		return uint8((int(v) - blackPoint) * 255 / (whitePoint - blackPoint))
	}
}

func encode(img image.Image) []byte {
	var buf bytes.Buffer
	// Re-base the sub image so the PNG starts at 0,0 instead of carrying the frame offset.
	b := img.Bounds()
	plain := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(plain, plain.Bounds(), img, b.Min, draw.Src)
	if err := png.Encode(&buf, plain); err != nil {
		log.Printf("encode: %v", err)
	}
	return buf.Bytes()
}

func runEips(args ...string) error {
	out, err := exec.Command("eips", args...).CombinedOutput()
	if err != nil {
		log.Printf("eips %v: %v: %s", args, err, out)
		return fmt.Errorf("eips: %w", err)
	}
	return nil
}

// status prints plain text with eips' built-in font, the only text renderer available without a font library.
func (d *display) status(lines ...string) {
	d.mu.Lock()
	d.showingKey = false
	d.mu.Unlock()
	if d.dryRun {
		log.Printf("status: %v", lines)
		return
	}
	_ = exec.Command("eips", "-c").Run()
	for i, line := range lines {
		_ = exec.Command("eips", "2", strconv.Itoa(3+i*2), line).Run()
	}
}
