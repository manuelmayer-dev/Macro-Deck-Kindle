// Command macrodeck-kindle turns a jailbroken Kindle into a Macro Deck device through the Kindle Bridge plugin.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type config struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Token string `json:"token"`
	Name  string `json:"name"`
	// Touch calibration, in case the panel reports rotated or mirrored coordinates.
	SwapXY  bool `json:"swapXY"`
	InvertX bool `json:"invertX"`
	InvertY bool `json:"invertY"`
	// Swaps dark and light, so a host in dark theme still gives black on white.
	InvertColors bool `json:"invertColors"`
	// Landscape assumes the Kindle's top edge points right; set this when it is held the other way round.
	LandscapeCounterClockwise bool `json:"landscapeCounterClockwise"`
}

func loadConfig(path string) (config, error) {
	cfg := config{Port: 8197, Name: "Kindle", InvertColors: true}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		// Hosts are paired on the Kindle now, so the file only matters for calibration and a custom name.
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	err = json.Unmarshal(data, &cfg)
	return cfg, err
}

func deviceID() string {
	// /proc/usid holds the Kindle serial number on every K5-era and newer device.
	if data, err := os.ReadFile("/proc/usid"); err == nil {
		if id := strings.TrimSpace(string(data)); id != "" {
			return id
		}
	}
	host, _ := os.Hostname()
	return "kindle-" + host
}

func lipc(args ...string) {
	_ = exec.Command("lipc-set-prop", args...).Run()
}

func main() {
	configPath := flag.String("config", "config.json", "path to the optional config.json")
	dryRun := flag.Bool("dry-run", false, "render frames to ./frame.png instead of the e-ink screen and skip touch input")
	flag.Parse()

	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	display := newDisplay(*dryRun, cfg.InvertColors)
	display.rotateCW = !cfg.LandscapeCounterClockwise
	if !*dryRun {
		logDiagnostics()
	}

	if !*dryRun {
		lipc("com.lab126.powerd", "preventScreenSaver", "1")
		defer lipc("com.lab126.powerd", "preventScreenSaver", "0")
	}

	quit := make(chan struct{})
	if !*dryRun {
		go display.watchOverdraw(quit)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-signals
		close(quit)
	}()

	touches := make(chan touch, 32)
	if !*dryRun {
		input, err := openTouchscreen(cfg)
		if err != nil {
			log.Printf("touch: %v", err)
		} else {
			defer input.Close()
			go input.run(touches, quit)
		}
	}

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			display.tickStatus()
			select {
			case <-quit:
				return
			case <-ticker.C:
			}
		}
	}()

	client := &client{
		cfg: cfg, id: deviceID(), display: display, touches: touches,
		orientationPath: filepath.Join(filepath.Dir(*configPath), "orientation"),
		hosts:           loadHosts(filepath.Join(filepath.Dir(*configPath), "hosts.json"), cfg),
	}
	client.run(quit)
	// run.sh resumes the Kindle UI and sends it home afterwards, so that also happens if this process crashes.
	display.status("Macro Deck", "Stopped.")
}
