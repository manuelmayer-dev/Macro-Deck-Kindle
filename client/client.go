package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

type message struct {
	Type      string       `json:"type"`
	Message   string       `json:"message,omitempty"`
	Rows      int          `json:"rows,omitempty"`
	Columns   int          `json:"columns,omitempty"`
	KeyWidth  int          `json:"keyWidth,omitempty"`
	KeyHeight int          `json:"keyHeight,omitempty"`
	BarHeight int          `json:"statusBarHeight,omitempty"`
	Title     string       `json:"title,omitempty"`
	Row       int          `json:"row"`
	Column    int          `json:"column"`
	Revision  int64        `json:"revision,omitempty"`
	PNG       string       `json:"png,omitempty"`
	Widgets   []widgetArea `json:"widgets,omitempty"`
	Landscape bool         `json:"landscape,omitempty"`
	RequestID string       `json:"requestId,omitempty"`
	Mode      string       `json:"mode,omitempty"`
	Level     int          `json:"level,omitempty"`
}

type client struct {
	cfg     config
	id      string
	display *display
	touches chan touch
	// orientationPath keeps the last orientation on the Kindle, so the next start opens the same way.
	orientationPath string
	hosts           *hostStore
	light           frontlight
}

func (c *client) savedLandscape() bool {
	data, _ := os.ReadFile(c.orientationPath)
	return strings.TrimSpace(string(data)) == "landscape"
}

func (c *client) saveOrientation(landscape bool) {
	value := "portrait"
	if landscape {
		value = "landscape"
	}
	if err := os.WriteFile(c.orientationPath, []byte(value+"\n"), 0o644); err != nil {
		log.Printf("orientation: %v", err)
	}
}

// The bridge pings every 15 s, so silence for this long means the connection is gone.
const readTimeout = 45 * time.Second

func (c *client) run(quit chan struct{}) {
	backoff := 2 * time.Second
	for {
		select {
		case <-quit:
			return
		default:
		}
		host, ok := c.hosts.current()
		if !ok {
			// Nothing paired yet: go straight to the search, there is nothing to connect to.
			if c.hostsScreen(quit) == "exit" {
				return
			}
			continue
		}

		c.display.showScreen("Macro Deck", []string{hostLabel(host.Name, host.address()), "Connecting ..."}, nil)
		err := c.session(quit, host)
		if err == errExitGesture {
			return
		}
		if err == errBackToHosts {
			if c.hostsScreen(quit) == "exit" {
				return
			}
			continue
		}
		if err == nil {
			backoff = 2 * time.Second
			continue
		}
		log.Printf("connection: %v", err)
		switch c.offlineScreen(quit, host, describeError(err, host), backoff) {
		case "exit":
			return
		case "hosts":
			if c.hostsScreen(quit) == "exit" {
				return
			}
			backoff = 2 * time.Second
		case "retry":
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}
}

// describeError turns network errors into a sentence that fits the panel.
func describeError(err error, host hostEntry) string {
	text := err.Error()
	switch {
	case strings.Contains(text, "connection refused"):
		return explainUnreachable(host.Host, err)
	case strings.Contains(text, "i/o timeout"), strings.Contains(text, "no route"):
		return "The computer cannot be reached. Is the Kindle on the same Wi-Fi?"
	case strings.Contains(text, "pairing token rejected"):
		return "This computer no longer knows this Kindle. Pair it again under Hosts."
	case strings.Contains(text, "EOF"):
		return "The connection was closed."
	default:
		return "Error: " + text
	}
}

// dialCancellable connects while still answering the close cross, which a plain dial would block for 10 s.
func (c *client) dialCancellable(quit chan struct{}, host hostEntry) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	type result struct {
		conn net.Conn
		err  error
	}
	done := make(chan result, 1)
	go func() {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "tcp", host.address())
		done <- result{conn, err}
	}()
	for {
		select {
		case r := <-done:
			return r.conn, r.err
		case <-quit:
			cancel()
			return nil, errExitGesture
		case t := <-c.touches:
			if t.kind == touchExit {
				cancel()
				return nil, errExitGesture
			}
			if t.kind != touchDown {
				continue
			}
			x, y := c.display.toLogical(t.x, t.y)
			if width, _ := c.display.canvasSize(); image.Pt(x, y).In(screenCloseRect(width)) {
				cancel()
				return nil, errExitGesture
			}
		}
	}
}

func (c *client) session(quit chan struct{}, host hostEntry) error {
	conn, err := c.dialCancellable(quit, host)
	if err != nil {
		return err
	}
	defer conn.Close()

	var writeMu sync.Mutex
	send := func(m any) error {
		data, _ := json.Marshal(m)
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := conn.Write(append(data, '\n'))
		return err
	}

	err = send(map[string]any{
		"type": "hello", "token": host.Token, "id": c.id, "name": c.cfg.Name, "model": "KT4",
		"landscape": c.savedLandscape(),
	})
	if err != nil {
		return err
	}

	reader := bufio.NewReaderSize(conn, 64*1024)
	readLine := func() (message, error) {
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return message{}, err
		}
		var m message
		return m, json.Unmarshal(line, &m)
	}

	welcome, err := readLine()
	if err != nil {
		return err
	}
	if welcome.Type != "welcome" {
		return fmt.Errorf("bridge refused: %s", welcome.Message)
	}
	c.display.showScreen("Macro Deck", []string{host.Name, "Connected, waiting for the deck ..."}, nil)

	var lastBattery battery
	reportBattery := func() error {
		b, ok := readBattery()
		if !ok || b == lastBattery {
			return nil
		}
		lastBattery = b
		return send(map[string]any{"type": "battery", "level": b.Level, "state": b.State})
	}
	if err := reportBattery(); err != nil {
		return err
	}
	batteryTicker := time.NewTicker(30 * time.Second)
	defer batteryTicker.Stop()

	done := make(chan error, 1)
	go func() {
		for {
			m, err := readLine()
			if err != nil {
				done <- err
				return
			}
			switch m.Type {
			case "key":
				png, err := base64.StdEncoding.DecodeString(m.PNG)
				if err != nil {
					log.Printf("key %d,%d: %v", m.Row, m.Column, err)
					continue
				}
				c.display.setKey(m.Row, m.Column, png)
			case "idle":
				c.display.clear()
			case "frontlight":
				level, ok := c.light.apply(m.Mode, m.Level)
				log.Printf("frontlight: %s %d -> %d ok=%v", m.Mode, m.Level, level, ok)
				answer := map[string]any{"type": "frontlightResult", "requestId": m.RequestID, "ok": ok, "level": level}
				if err := send(answer); err != nil {
					done <- err
					return
				}
			case "layout":
				c.display.setLayout(m.Rows, m.Columns, m.BarHeight, m.Landscape)
				c.saveOrientation(m.Landscape)
			case "widgets":
				c.display.setTitle(m.Title)
				c.display.setWidgets(m.Widgets)
			case "error":
				done <- fmt.Errorf("bridge: %s", m.Message)
				return
			}
		}
	}()

	gestures := &gestureRecognizer{}
	var pressTimer <-chan time.Time
	// A contact that starts on the status bar belongs to its buttons and never becomes a gesture.
	onBar := false

	perform := func(actions []gestureAction) error {
		for _, action := range actions {
			switch action.kind {
			case actionNavigate:
				log.Printf("gesture: swipe %s with %d finger(s)", action.direction, action.fingers)
				if err := send(map[string]any{
					"type": "navigate", "direction": action.direction, "fingers": action.fingers,
				}); err != nil {
					return err
				}
			case actionPress, actionRelease:
				row, column, ok := c.display.cellAt(action.x, action.y)
				if !ok {
					continue
				}
				kind := "press"
				if action.kind == actionRelease {
					kind = "release"
				}
				if err := send(message{Type: kind, Row: row, Column: column}); err != nil {
					return err
				}
			}
		}
		return nil
	}

	for {
		select {
		case <-quit:
			return nil
		case err := <-done:
			return err
		case <-batteryTicker.C:
			if err := reportBattery(); err != nil {
				return err
			}
		case <-pressTimer:
			pressTimer = nil
			if err := perform(gestures.tick(time.Now())); err != nil {
				return err
			}
		case t := <-c.touches:
			if t.kind == touchExit {
				return errExitGesture
			}
			x, y := c.display.toLogical(t.x, t.y)
			switch t.kind {
			case touchDown:
				onBar = c.display.onBar(x, y)
				if onBar && c.display.hitClose(x, y) {
					return errExitGesture
				}
				if onBar && c.display.hitBack(x, y) {
					return errBackToHosts
				}
				if onBar {
					if c.display.hitRotate(x, y) {
						if err := send(map[string]string{"type": "rotate"}); err != nil {
							return err
						}
					}
					continue
				}
				gestures.width, gestures.height = c.display.canvasSize()
				gestures.down(x, y, t.fingers, time.Now())
				pressTimer = time.After(pressDelay)
			case touchMove:
				if !onBar {
					gestures.move(x, y, t.fingers)
				}
			case touchUp:
				if onBar {
					onBar = false
					continue
				}
				pressTimer = nil
				if err := perform(gestures.up(t.fingers, time.Now())); err != nil {
					return err
				}
			}
		}
	}
}
