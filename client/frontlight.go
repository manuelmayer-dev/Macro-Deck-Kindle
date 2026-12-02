package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// The Kindle UI offers front light levels 0..24; powerd takes the same scale through lipc.
const frontlightSteps = 24

type frontlight struct {
	mu sync.Mutex
	// lastOn is the level "on" and "toggle" return to after the light was switched off.
	lastOn int
}

func (f *frontlight) current() (int, bool) {
	if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "flIntensity").Output(); err == nil {
		if level, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
			return level * 100 / frontlightSteps, true
		}
	}
	if value, max, ok := backlightSysfs(); ok && max > 0 {
		return value * 100 / max, true
	}
	return 0, false
}

// apply handles one request from the bridge and returns the level that is now set.
func (f *frontlight) apply(mode string, level int) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now, known := f.current()
	if !known {
		now = 0
	}
	if now > 0 {
		f.lastOn = now
	}
	if f.lastOn == 0 {
		f.lastOn = 50
	}

	target := now
	switch mode {
	case "set":
		target = level
	case "up":
		target = now + 10
	case "down":
		target = now - 10
	case "on":
		target = f.lastOn
	case "off":
		target = 0
	case "toggle":
		if now > 0 {
			target = 0
		} else {
			target = f.lastOn
		}
	default:
		return now, false
	}
	target = max(0, min(100, target))
	if !setFrontlight(target) {
		return now, false
	}
	if target > 0 {
		f.lastOn = target
	}
	return target, true
}

func setFrontlight(percent int) bool {
	steps := (percent*frontlightSteps + 50) / 100
	err := exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(steps)).Run()
	if err == nil {
		return true
	}
	log.Printf("frontlight: lipc failed (%v), writing sysfs instead", err)
	_, max, ok := backlightSysfs()
	if !ok {
		return false
	}
	paths, _ := filepath.Glob("/sys/class/backlight/*/brightness")
	value := strconv.Itoa((percent*max + 50) / 100)
	return len(paths) > 0 && os.WriteFile(paths[0], []byte(value), 0o644) == nil
}

func backlightSysfs() (int, int, bool) {
	paths, _ := filepath.Glob("/sys/class/backlight/*/brightness")
	if len(paths) == 0 {
		return 0, 0, false
	}
	value, okValue := readSysInt(paths[0])
	max, okMax := readSysInt(filepath.Join(filepath.Dir(paths[0]), "max_brightness"))
	return value, max, okValue && okMax
}
