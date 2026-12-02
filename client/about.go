package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// The light wordmark (dark lettering) from the Macro Deck branding repository, scaled to the panel width.
// The panel shows it in the greys its colours map to; it is not recoloured.
//
//go:embed assets/wordmark.png
var wordmarkPNG []byte

// version is stamped at build time with -ldflags "-X main.version=...".
var version = "dev"

var startedAt = time.Now()

// touchInfo describes the touchscreen that was opened, for the about page.
var touchInfo = "not opened"

func wordmark(maxWidth int) *image.Gray {
	img, err := png.Decode(bytes.NewReader(wordmarkPNG))
	if err != nil {
		return nil
	}
	// Composite the transparent artwork onto paper white before turning it grey.
	paper := image.NewRGBA(img.Bounds())
	draw.Draw(paper, paper.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(paper, paper.Bounds(), img, img.Bounds().Min, draw.Over)
	gray := image.NewGray(img.Bounds())
	draw.Draw(gray, gray.Bounds(), paper, paper.Bounds().Min, draw.Src)
	if gray.Bounds().Dx() <= maxWidth {
		return gray
	}
	h := gray.Bounds().Dy() * maxWidth / gray.Bounds().Dx()
	return scaleGray(gray, maxWidth, h)
}

func firmwareVersion() string {
	data, err := os.ReadFile("/etc/prettyversion.txt")
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(strings.SplitN(string(data), "\n", 2)[0])
}

func wifiAddress() string {
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			if ip, _, err := net.ParseCIDR(addr.String()); err == nil && ip.To4() != nil {
				return fmt.Sprintf("%s (%s)", ip, iface.Name)
			}
		}
	}
	return "none"
}

func freeStorage(path string) string {
	var stat syscall.Statfs_t
	if syscall.Statfs(path, &stat) != nil {
		return "unknown"
	}
	free := float64(stat.Bavail) * float64(stat.Bsize) / (1 << 30)
	total := float64(stat.Blocks) * float64(stat.Bsize) / (1 << 30)
	return fmt.Sprintf("%.1f of %.1f GB free", free, total)
}

func maskID(id string) string {
	if len(id) <= 4 {
		return "****"
	}
	return id[:4] + strings.Repeat("*", len(id)-4)
}

// diagnostics lists what helps when something looks wrong, without the serial number or any token.
func (c *client) diagnostics() []string {
	d := c.display
	d.mu.Lock()
	orientation := "portrait"
	if d.landscape {
		orientation = "landscape"
	}
	grid := fmt.Sprintf("%d x %d, keys %d x %d px", d.columns, d.rows, d.keyWidth, d.keyHeight)
	refresh := fmt.Sprintf("%d refreshes, waveform %q", d.flushes, d.waveform)
	if d.fullFrameOnly {
		refresh += ", full frames only"
	}
	overdraw := fmt.Sprintf("%s, %d repaints", d.overdrawState, d.overdrawRepaints)
	d.mu.Unlock()

	battery := "unknown"
	if b, ok := readBattery(); ok {
		battery = fmt.Sprintf("%d%% %s", b.Level, strings.ToLower(b.State))
	}
	light := "unknown"
	if level, ok := c.light.current(); ok {
		light = fmt.Sprintf("%d%%", level)
	}
	host := "none"
	if h, ok := c.hosts.current(); ok {
		host = fmt.Sprintf("%s (%d paired)", hostLabel(h.Name, h.address()), len(c.hosts.Hosts))
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	return []string{
		"Client " + version + ", " + runtime.Version() + " " + runtime.GOARCH,
		"Device " + maskID(c.id) + ", firmware " + firmwareVersion(),
		"Network " + wifiAddress(),
		"Host " + host,
		"Battery " + battery + ", front light " + light,
		"Display " + orientation + ", grid " + grid,
		"Refresh " + refresh,
		"Overdraw " + overdraw,
		"Touch " + touchInfo,
		"Storage " + freeStorage(c.orientationPathDir()),
		fmt.Sprintf("Uptime %s, memory %.1f MB", time.Since(startedAt).Round(time.Second), float64(mem.Alloc)/(1<<20)),
	}
}

func (c *client) orientationPathDir() string {
	if i := strings.LastIndex(c.orientationPath, "/"); i > 0 {
		return c.orientationPath[:i]
	}
	return "."
}

// aboutScreen shows the wordmark large at the top and the diagnostics below it.
func (c *client) aboutScreen(quit chan struct{}) string {
	width, height := c.display.canvasSize()
	back := bottomButtons(width, height, []string{"back"}, []string{"Back"})
	lines := c.diagnostics()

	d := c.display
	d.mu.Lock()
	d.showingKey = false
	d.fill(color.Gray{Y: 255})
	black := color.Gray{Y: 0}
	y := screenMargin
	if mark := wordmark(width - 2*screenMargin - 56); mark != nil {
		at := image.Pt(screenMargin, y)
		draw.Draw(d.frame, image.Rectangle{Min: at, Max: at.Add(mark.Bounds().Size())}, mark, image.Point{}, draw.Src)
		// The brand asks for clear space around the logo of about a fifth of the mark's height.
		y += mark.Bounds().Dy() + 32
	}
	closeArea := screenCloseRect(d.width)
	cx, cy := (closeArea.Min.X+closeArea.Max.X)/2, (closeArea.Min.Y+closeArea.Max.Y)/2
	for i := -11; i <= 11; i++ {
		for t := -1; t <= 1; t++ {
			d.frame.SetGray(cx+i+t, cy+i, black)
			d.frame.SetGray(cx+i+t, cy-i, black)
		}
	}
	drawTextScaled(d.frame, "Kindle Client", screenMargin, y, 2, black)
	y += 7*2 + 20
	chars := (d.width - 2*screenMargin) / glyphAdvance
	for _, entry := range lines {
		for _, line := range wrap(entry, chars) {
			if y > back[0].rect.Min.Y-bodyLineSpace {
				break
			}
			drawText(d.frame, line, screenMargin, y, black)
			y += bodyLineSpace - 4
		}
		y += 6
	}
	for _, b := range back {
		drawButton(d.frame, b)
	}
	d.dirtyCells = map[cell]bool{}
	d.dirtyAll = true
	d.scheduleLocked()
	d.mu.Unlock()

	choice, ok := c.waitTap(quit, back, 0)
	if !ok || choice == "exit" {
		return "exit"
	}
	return "back"
}
