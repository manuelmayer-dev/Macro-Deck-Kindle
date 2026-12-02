package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net"
	"strings"
	"time"
)

// The screens shown while no deck is connected, drawn with the status bar's pixel font so long
// addresses and errors wrap instead of running off the panel as eips text did.

type button struct {
	id    string
	label string
	rect  image.Rectangle
	// left aligns the label like a list row instead of centring it like a button.
	left bool
}

const (
	screenMargin  = 24
	buttonHeight  = 64
	buttonGap     = 14
	titleScale    = 3
	bodyLineSpace = 26
)

func drawTextScaled(img *image.Gray, text string, x, y, scale int, c color.Gray) {
	for _, r := range text {
		glyph, ok := glyphs[r]
		if !ok {
			glyph = glyphs['?']
		}
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if glyph[row]&(0x10>>col) == 0 {
					continue
				}
				dot := image.Rect(x+col*scale, y+row*scale, x+(col+1)*scale, y+(row+1)*scale)
				draw.Draw(img, dot, &image.Uniform{C: c}, image.Point{}, draw.Src)
			}
		}
		x += 6 * scale
	}
}

// wrap breaks text into lines of at most width characters, splitting at spaces where it can.
func wrap(text string, width int) []string {
	text = umlauts.Replace(text)
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		line := ""
		for _, word := range strings.Fields(paragraph) {
			for len([]rune(word)) > width {
				if line != "" {
					lines, line = append(lines, line), ""
				}
				runes := []rune(word)
				lines, word = append(lines, string(runes[:width])), string(runes[width:])
			}
			switch {
			case line == "":
				line = word
			case len([]rune(line))+1+len([]rune(word)) <= width:
				line += " " + word
			default:
				lines, line = append(lines, line), word
			}
		}
		lines = append(lines, line)
	}
	return lines
}

func drawButton(img *image.Gray, b button) {
	black, white := color.Gray{Y: 0}, color.Gray{Y: 255}
	for y := b.rect.Min.Y; y < b.rect.Max.Y; y++ {
		for x := b.rect.Min.X; x < b.rect.Max.X; x++ {
			switch {
			case !insideRounded(b.rect, 14, x, y):
			case !insideRounded(b.rect.Inset(3), 11, x, y):
				img.SetGray(x, y, black)
			default:
				img.SetGray(x, y, white)
			}
		}
	}
	label := umlauts.Replace(b.label)
	w := len([]rune(label)) * glyphAdvance
	x := b.rect.Min.X + (b.rect.Dx()-w)/2
	if b.left {
		x = b.rect.Min.X + 18
	}
	drawText(img, label, x, b.rect.Min.Y+(b.rect.Dy()-glyphHeight)/2, black)
}

// bottomButtons lays out buttons side by side along the bottom edge of the canvas.
func bottomButtons(width, height int, ids, labels []string) []button {
	n := len(ids)
	w := (width - 2*screenMargin - (n-1)*buttonGap) / n
	top := height - screenMargin - buttonHeight
	buttons := make([]button, n)
	for i := range ids {
		x := screenMargin + i*(w+buttonGap)
		buttons[i] = button{id: ids[i], label: labels[i], rect: image.Rect(x, top, x+w, top+buttonHeight)}
	}
	return buttons
}

// screenCloseRect is the close cross every offline screen carries in its title row.
func screenCloseRect(width int) image.Rectangle {
	return image.Rect(width-screenMargin-48, screenMargin-12, width-screenMargin+8, screenMargin+7*titleScale+12)
}

// showScreen replaces the canvas with a title, wrapped text and buttons, then flashes it in.
func (d *display) showScreen(title string, body []string, buttons []button) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.showingKey = false
	d.fill(color.Gray{Y: 255})
	black := color.Gray{Y: 0}
	drawTextScaled(d.frame, umlauts.Replace(title), screenMargin, screenMargin, titleScale, black)
	closeArea := screenCloseRect(d.width)
	cx, cy := (closeArea.Min.X+closeArea.Max.X)/2, (closeArea.Min.Y+closeArea.Max.Y)/2
	for i := -11; i <= 11; i++ {
		for t := -1; t <= 1; t++ {
			d.frame.SetGray(cx+i+t, cy+i, black)
			d.frame.SetGray(cx+i+t, cy-i, black)
		}
	}
	y := screenMargin + 7*titleScale + 24
	chars := (d.width - 2*screenMargin) / glyphAdvance
	for _, paragraph := range body {
		for _, line := range wrap(paragraph, chars) {
			drawText(d.frame, line, screenMargin, y, black)
			y += bodyLineSpace
		}
		y += bodyLineSpace / 2
	}
	for _, b := range buttons {
		drawButton(d.frame, b)
	}
	d.dirtyCells = map[cell]bool{}
	d.dirtyAll = true
	d.scheduleLocked()
}

// redrawRegion repaints one area of a screen without a flash, for keypad digits and button presses.
func (d *display) redrawRegion(r image.Rectangle, paint func(img *image.Gray)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	draw.Draw(d.frame, r, &image.Uniform{C: color.Gray{Y: 255}}, image.Point{}, draw.Src)
	paint(d.frame)
	d.dirtyRects = append(d.dirtyRects, r)
	d.scheduleLocked()
}

// waitTap returns the id of the button the user taps, or "" when the timeout passes first.
func (c *client) waitTap(quit chan struct{}, buttons []button, timeout time.Duration) (string, bool) {
	var deadline <-chan time.Time
	if timeout > 0 {
		deadline = time.After(timeout)
	}
	for {
		select {
		case <-quit:
			return "", false
		case <-deadline:
			return "", true
		case t := <-c.touches:
			if t.kind == touchExit {
				return "exit", true
			}
			if t.kind != touchDown {
				continue
			}
			x, y := c.display.toLogical(t.x, t.y)
			if width, _ := c.display.canvasSize(); image.Pt(x, y).In(screenCloseRect(width)) {
				return "exit", true
			}
			for _, b := range buttons {
				if image.Pt(x, y).In(b.rect.Inset(-6)) {
					return b.id, true
				}
			}
		}
	}
}

// offlineScreen shows why the deck is not connected and waits for a choice or the next automatic retry.
func (c *client) offlineScreen(quit chan struct{}, host hostEntry, reason string, retryIn time.Duration) string {
	width, height := c.display.canvasSize()
	buttons := bottomButtons(width, height, []string{"retry", "hosts", "exit"}, []string{"Connect", "Hosts", "Exit"})
	body := []string{
		hostLabel(host.Name, host.address()),
		reason,
		fmt.Sprintf("Retrying in %d s", int(retryIn.Seconds())),
	}
	c.display.showScreen("Macro Deck", body, buttons)
	choice, ok := c.waitTap(quit, buttons, retryIn)
	switch {
	case !ok:
		return "exit"
	case choice == "":
		return "retry"
	default:
		return choice
	}
}

// hostsScreen lists paired computers and, after a search, unpaired ones on the network.
func (c *client) hostsScreen(quit chan struct{}) string {
	width, height := c.display.canvasSize()
	c.display.showScreen("Hosts", []string{"Searching the network ..."}, nil)
	// Both searches wait for answers, so they run side by side.
	macroDecks := make(chan []macroDeckHost, 1)
	go func() { macroDecks <- discoverMacroDeck(1500 * time.Millisecond) }()
	found := discover(1500 * time.Millisecond)
	withoutPlugin := <-macroDecks

	var rows []button
	top := screenMargin + 7*titleScale + 24
	rowHeight := buttonHeight
	maxRows := (height - top - buttonHeight - 2*screenMargin) / (rowHeight + buttonGap)
	maxChars := (width-2*screenMargin)/glyphAdvance - 2
	add := func(id, label string) {
		if len(rows) >= maxRows {
			return
		}
		label = normalizeTitle(label, maxChars*glyphAdvance)
		y := top + len(rows)*(rowHeight+buttonGap)
		rows = append(rows, button{id: id, label: label, left: true,
			rect: image.Rect(screenMargin, y, width-screenMargin, y+rowHeight)})
	}
	listed := map[string]bool{}
	for i, h := range c.hosts.Hosts {
		marker := "  "
		if i == c.hosts.Selected {
			marker = "* "
		}
		listed[h.Host] = true
		add(fmt.Sprintf("saved:%d", i), marker+hostLabel(h.Name, h.Host))
	}
	for i, h := range found {
		if !listed[h.Host] {
			listed[h.Host] = true
			add(fmt.Sprintf("found:%d", i), "+ "+hostLabel(h.Name, h.Host))
		}
	}
	for i, h := range withoutPlugin {
		if !listed[h.Host] {
			listed[h.Host] = true
			add(fmt.Sprintf("noplugin:%d", i), "  "+hostLabel(h.Name, h.Host)+" (no plugin)")
		}
	}
	controls := bottomButtons(width, height, []string{"search", "manual", "about", "back"},
		[]string{"Search", "Address", "About", "Back"})
	body := []string(nil)
	if len(rows) == 0 {
		body = []string{"No Macro Deck found on the network. Is the Kindle on the same Wi-Fi as the computer?"}
	}
	c.display.showScreen("Hosts", body, append(append([]button{}, rows...), controls...))

	choice, ok := c.waitTap(quit, append(rows, controls...), 0)
	if !ok || choice == "exit" {
		return "exit"
	}
	var index int
	switch {
	case choice == "search":
		return c.hostsScreen(quit)
	case choice == "back":
		return "back"
	case sscan(choice, "saved:%d", &index):
		c.hosts.Selected = index
		c.hosts.save()
		return "back"
	case choice == "about":
		if c.aboutScreen(quit) == "exit" {
			return "exit"
		}
		return c.hostsScreen(quit)
	case choice == "manual":
		host, entered := c.addressScreen(quit)
		if !entered {
			return c.hostsScreen(quit)
		}
		return c.pairScreen(quit, host)
	case sscan(choice, "found:%d", &index):
		return c.pairScreen(quit, found[index])
	case sscan(choice, "noplugin:%d", &index):
		ok := bottomButtons(width, height, []string{"ok"}, []string{"OK"})
		c.display.showScreen(withoutPlugin[index].Name, []string{
			withoutPlugin[index].Host,
			"This computer runs Macro Deck, but not the Kindle Bridge plugin. Install it there and the computer shows up here with + to pair.",
		}, ok)
		if choice, alive := c.waitTap(quit, ok, 0); !alive || choice == "exit" {
			return "exit"
		}
		return c.hostsScreen(quit)
	}
	return "back"
}

// hostLabel avoids showing the address twice when a host has no name of its own.
func hostLabel(name, host string) string {
	if name == "" || name == host || strings.HasPrefix(host, name+":") {
		return host
	}
	return name + "  " + host
}

func sscan(s, format string, v *int) bool {
	n, err := fmt.Sscanf(s, format, v)
	return err == nil && n == 1
}

// pairScreen asks the computer for a code, lets the user type the six digits it shows and stores the token.
func (c *client) pairScreen(quit chan struct{}, host discoveredHost) string {
	width, height := c.display.canvasSize()
	cancel := bottomButtons(width, height, []string{"back"}, []string{"Cancel"})
	c.display.showScreen("Pairing", []string{"Connecting to " + host.Name + " ..."}, cancel)
	session, err := startPairing(host, c.cfg.Name)
	if err != nil {
		c.display.showScreen("Pairing", []string{host.Host, explainUnreachable(host.Host, err)}, cancel)
		c.waitTap(quit, cancel, 0)
		return "back"
	}
	defer session.close()

	keys := keypad(width, height)
	all := append(append([]button{}, keys...), cancel...)
	codeArea := image.Rect(screenMargin, keys[0].rect.Min.Y-90, width-screenMargin, keys[0].rect.Min.Y-20)
	message := "Enter the code Macro Deck shows on " + host.Name + "."
	code := ""
	paintCode := func() {
		c.display.redrawRegion(codeArea, func(img *image.Gray) {
			shown := ""
			for i := 0; i < 6; i++ {
				if i < len(code) {
					shown += string(code[i]) + " "
				} else {
					shown += "_ "
				}
			}
			drawTextScaled(img, strings.TrimSpace(shown), codeArea.Min.X, codeArea.Min.Y+20, 4, color.Gray{Y: 0})
		})
	}
	showKeypad := func(note string) {
		c.display.showScreen("Pairing", []string{message, note}, all)
		paintCode()
	}
	showKeypad("")

	for {
		choice, ok := c.waitTap(quit, all, 0)
		switch {
		case !ok || choice == "exit":
			return "exit"
		case choice == "back":
			return "back"
		case choice == "del":
			if len(code) > 0 {
				code = code[:len(code)-1]
				paintCode()
			}
		case choice == "ok":
			if len(code) != 6 {
				continue
			}
			c.display.showScreen("Pairing", []string{"Checking the code ..."}, nil)
			token, left, err := session.submit(code)
			switch {
			case err != nil:
				c.display.showScreen("Pairing", []string{"Pairing stopped: " + err.Error()}, cancel)
				c.waitTap(quit, cancel, 0)
				return "back"
			case token != "":
				c.hosts.upsert(hostEntry{Name: host.Name, Host: host.Host, Port: host.Port, Token: token})
				return "back"
			case left <= 0:
				c.display.showScreen("Pairing", []string{"Wrong code. Start pairing again."}, cancel)
				c.waitTap(quit, cancel, 0)
				return "back"
			default:
				code = ""
				showKeypad(fmt.Sprintf("Wrong code, %d attempt(s) left.", left))
			}
		case len(choice) == 1 && len(code) < 6:
			code += choice
			paintCode()
		}
	}
}

// keypad is a 3 x 4 digit pad above the bottom button row.
func keypad(width, height int) []button {
	return keypadWith(width, height, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "del", "0", "ok"})
}

func keypadWith(width, height int, labels []string) []button {
	text := map[string]string{"del": "<", "ok": "OK"}
	size := min((width-2*screenMargin-2*buttonGap)/3, 90)
	left := (width - 3*size - 2*buttonGap) / 2
	bottom := height - screenMargin - buttonHeight - 2*buttonGap
	top := bottom - 4*size - 3*buttonGap
	keys := make([]button, len(labels))
	for i, id := range labels {
		col, row := i%3, i/3
		x, y := left+col*(size+buttonGap), top+row*(size+buttonGap)
		label := id
		if t, ok := text[id]; ok {
			label = t
		}
		keys[i] = button{id: id, label: label, rect: image.Rect(x, y, x+size, y+size)}
	}
	return keys
}

// addressScreen lets the user type an IPv4 address for a computer the search does not find.
func (c *client) addressScreen(quit chan struct{}) (discoveredHost, bool) {
	width, height := c.display.canvasSize()
	keys := keypadWith(width, height, []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", ".", "0", "del"})
	controls := bottomButtons(width, height, []string{"back", "ok"}, []string{"Cancel", "Connect"})
	all := append(append([]button{}, keys...), controls...)
	field := image.Rect(screenMargin, keys[0].rect.Min.Y-90, width-screenMargin, keys[0].rect.Min.Y-20)
	address := ""
	paint := func() {
		c.display.redrawRegion(field, func(img *image.Gray) {
			shown := address + "_"
			drawTextScaled(img, shown, field.Min.X, field.Min.Y+20, 3, color.Gray{Y: 0})
		})
	}
	note := "IP address of the computer running Macro Deck with the Kindle Bridge plugin."
	c.display.showScreen("Address", []string{note}, all)
	paint()
	for {
		choice, ok := c.waitTap(quit, all, 0)
		switch {
		case !ok || choice == "exit" || choice == "back":
			return discoveredHost{}, false
		case choice == "del":
			if address != "" {
				address = address[:len(address)-1]
				paint()
			}
		case choice == "ok":
			if ip := net.ParseIP(address); ip == nil || ip.To4() == nil {
				c.display.showScreen("Address", []string{note, "That is not a valid IPv4 address."}, all)
				paint()
				continue
			}
			return discoveredHost{Name: address, Host: address, Port: bridgePort}, true
		case len(address) < 15:
			address += choice
			paint()
		}
	}
}

// explainUnreachable says whether Macro Deck runs there without the bridge, or nothing answers at all.
func explainUnreachable(host string, err error) string {
	if !strings.Contains(err.Error(), "refused") && !strings.Contains(err.Error(), "timeout") {
		return "Pairing failed: " + err.Error()
	}
	if macroDeckRuns(host) {
		return "This computer runs Macro Deck, but the Kindle Bridge plugin is not installed or not set up. Install it in Macro Deck and finish its setup there."
	}
	return "No Macro Deck answers at this address. Check the address and that the computer is on the same Wi-Fi."
}

// macroDeckRuns probes the Macro Deck host's own HTTP port, which answers even without any plugin.
func macroDeckRuns(host string) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, "8193"), 3*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
