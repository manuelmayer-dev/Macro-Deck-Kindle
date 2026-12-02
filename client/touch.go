package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type touchKind int

const (
	touchDown touchKind = iota
	touchMove
	touchUp
	touchExit
)

// touch is one contact change in panel coordinates; fingers is the most fingers seen since the first one landed.
type touch struct {
	kind    touchKind
	x, y    int
	fingers int
}

var (
	errExitGesture = errors.New("exit gesture")
	// errBackToHosts leaves the deck for the connection list, from the status bar's back button.
	errBackToHosts = errors.New("back to hosts")
)

// Linux input ABI on 32-bit ARM: struct input_event is two int32 time fields, u16 type, u16 code, s32 value.
const (
	eventSize       = 16
	evKey           = 0x01
	evAbs           = 0x03
	evSyn           = 0x00
	btnTouch        = 0x14a
	absX            = 0x00
	absY            = 0x01
	absMtPositionX  = 0x35
	absMtPositionY  = 0x36
	absMtTrackingID = 0x39
	absMtSlot       = 0x2f
	maxSlots        = 10
	// Moves closer than this are not reported, so a resting finger does not flood the channel.
	moveReportPixels = 4
	eviocgabsBase    = 0x80184540
	eviocgrab        = 0x40044590
	exitHoldDuration = 5 * time.Second
)

type slotState struct {
	active bool
	x, y   int32
}

type touchscreen struct {
	file         *os.File
	cfg          config
	maxX, maxY   int32
	slot         int
	slots        [maxSlots]slotState
	wasDown      bool
	maxFingers   int
	downAt       time.Time
	downX, downY int32
	lastX, lastY int
	exitFired    bool
}

func findTouchDevice() (string, error) {
	file, err := os.Open("/proc/bus/input/devices")
	if err != nil {
		return "", err
	}
	defer file.Close()
	var name, handler string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "N: Name="):
			name = strings.ToLower(line)
		case strings.HasPrefix(line, "H: Handlers="):
			for _, field := range strings.Fields(strings.TrimPrefix(line, "H: Handlers=")) {
				if strings.HasPrefix(field, "event") {
					handler = field
				}
			}
		case line == "":
			if handler != "" && isTouchName(name) {
				return "/dev/input/" + handler, nil
			}
			name, handler = "", ""
		}
	}
	return "", errors.New("no touchscreen in /proc/bus/input/devices")
}

func isTouchName(name string) bool {
	for _, hint := range []string{"touch", "cyttsp", "zforce", "elan", "goodix", "focaltech"} {
		if strings.Contains(name, hint) {
			return true
		}
	}
	return false
}

func absMax(fd uintptr, code uintptr) int32 {
	var info [6]int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, eviocgabsBase+code, uintptr(unsafe.Pointer(&info[0])))
	if errno != 0 {
		return 0
	}
	return info[2]
}

func openTouchscreen(cfg config) (*touchscreen, error) {
	path, err := findTouchDevice()
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	t := &touchscreen{file: file, cfg: cfg}
	fd := file.Fd()
	if t.maxX = absMax(fd, absMtPositionX); t.maxX == 0 {
		t.maxX = absMax(fd, absX)
	}
	if t.maxY = absMax(fd, absMtPositionY); t.maxY == 0 {
		t.maxY = absMax(fd, absY)
	}
	// Grabbing keeps the Kindle UI underneath from reacting to taps meant for the deck.
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, eviocgrab, 1); errno != 0 {
		log.Printf("touch: grab failed: %v", errno)
	}
	log.Printf("touch: %s, range %dx%d", path, t.maxX, t.maxY)
	touchInfo = fmt.Sprintf("%s, range %d x %d", path, t.maxX, t.maxY)
	if t.maxX <= 0 || t.maxY <= 0 {
		file.Close()
		return nil, fmt.Errorf("touch: %s reports no coordinate range", path)
	}
	return t, nil
}

func (t *touchscreen) Close() error {
	return t.file.Close()
}

func (t *touchscreen) run(out chan<- touch, quit chan struct{}) {
	buf := make([]byte, eventSize*64)
	for {
		n, err := t.file.Read(buf)
		if err != nil {
			select {
			case <-quit:
			default:
				log.Printf("touch: %v", err)
			}
			return
		}
		for offset := 0; offset+eventSize <= n; offset += eventSize {
			event := buf[offset : offset+eventSize]
			kind := binary.LittleEndian.Uint16(event[8:])
			code := binary.LittleEndian.Uint16(event[10:])
			value := int32(binary.LittleEndian.Uint32(event[12:]))
			t.handle(kind, code, value, out)
		}
	}
}

// handle follows the multi-touch slot protocol; a single-touch panel simply never leaves slot 0.
func (t *touchscreen) handle(kind, code uint16, value int32, out chan<- touch) {
	current := &t.slots[t.slot]
	switch kind {
	case evAbs:
		switch code {
		case absMtSlot:
			if value >= 0 && value < maxSlots {
				t.slot = int(value)
			}
		case absMtPositionX, absX:
			current.x = value
		case absMtPositionY, absY:
			current.y = value
		case absMtTrackingID:
			current.active = value >= 0
		}
	case evKey:
		if code == btnTouch {
			t.slots[0].active = value != 0
		}
	case evSyn:
		t.sync(out)
	}
}

// primary is the lowest active slot: the finger that landed first on every panel seen so far.
func (t *touchscreen) primary() (*slotState, int) {
	var first *slotState
	fingers := 0
	for i := range t.slots {
		if t.slots[i].active {
			fingers++
			if first == nil {
				first = &t.slots[i]
			}
		}
	}
	return first, fingers
}

func (t *touchscreen) sync(out chan<- touch) {
	first, fingers := t.primary()
	down := fingers > 0
	if down {
		t.maxFingers = max(t.maxFingers, fingers)
	}
	switch {
	case down && !t.wasDown:
		x, y := t.screenPoint(first.x, first.y)
		t.downAt, t.downX, t.downY, t.exitFired = time.Now(), first.x, first.y, false
		t.lastX, t.lastY = x, y
		log.Printf("touch: down raw %d,%d -> %d,%d", first.x, first.y, x, y)
		out <- touch{kind: touchDown, x: x, y: y, fingers: t.maxFingers}
	case !down && t.wasDown:
		out <- touch{kind: touchUp, x: t.lastX, y: t.lastY, fingers: t.maxFingers}
		t.maxFingers = 0
	case down:
		x, y := t.screenPoint(first.x, first.y)
		if dx, dy := x-t.lastX, y-t.lastY; dx*dx+dy*dy >= moveReportPixels*moveReportPixels {
			t.lastX, t.lastY = x, y
			out <- touch{kind: touchMove, x: x, y: y, fingers: t.maxFingers}
		}
		if !t.exitFired && time.Since(t.downAt) > exitHoldDuration && t.near(first) {
			// A five second hold is far beyond any long press, so it is free to mean "leave".
			t.exitFired = true
			out <- touch{kind: touchExit}
		}
	}
	t.wasDown = down
}

func (t *touchscreen) near(s *slotState) bool {
	dx, dy := s.x-t.downX, s.y-t.downY
	limit := t.maxX / 30
	return dx*dx+dy*dy < limit*limit
}

func (t *touchscreen) screenPoint(rawX, rawY int32) (int, int) {
	x := float64(rawX) / float64(t.maxX)
	y := float64(rawY) / float64(t.maxY)
	if t.cfg.SwapXY {
		x, y = y, x
	}
	if t.cfg.InvertX {
		x = 1 - x
	}
	if t.cfg.InvertY {
		y = 1 - y
	}
	return int(x * panelWidth), int(y * panelHeight)
}
