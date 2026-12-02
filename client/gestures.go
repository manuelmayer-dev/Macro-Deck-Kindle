package main

import "time"

const (
	// How far a finger may wander before a touch becomes a swipe; about the Companion app's 12 dp slop.
	gestureSlop = 20
	// A widget waits this long before it counts a press, so a swipe that starts on a tile never presses it.
	pressDelay = 120 * time.Millisecond
	// A swipe lands when it carries this share of the canvas, or is thrown fast enough, as in the Companion app.
	settleFraction   = 0.3
	flingPixelsPerMs = 1.0
	flingMinPixels   = 60
)

type gestureActionKind int

const (
	actionPress gestureActionKind = iota
	actionRelease
	actionNavigate
)

type gestureAction struct {
	kind      gestureActionKind
	x, y      int
	direction string
	fingers   int
}

// gestureRecognizer turns raw contacts on the canvas into presses, releases and navigation swipes.
type gestureRecognizer struct {
	width, height int

	active    bool
	swiping   bool
	pressed   bool
	fingers   int
	startX    int
	startY    int
	lastX     int
	lastY     int
	startedAt time.Time
}

func (g *gestureRecognizer) down(x, y, fingers int, now time.Time) []gestureAction {
	*g = gestureRecognizer{width: g.width, height: g.height}
	g.active, g.fingers = true, fingers
	g.startX, g.startY, g.lastX, g.lastY = x, y, x, y
	g.startedAt = now
	return nil
}

func (g *gestureRecognizer) move(x, y, fingers int) []gestureAction {
	if !g.active {
		return nil
	}
	g.lastX, g.lastY = x, y
	g.fingers = max(g.fingers, fingers)
	if !g.pressed && !g.swiping && g.travelled() > gestureSlop {
		g.swiping = true
	}
	return nil
}

// tick counts a press once a single finger has rested long enough without becoming a swipe.
func (g *gestureRecognizer) tick(now time.Time) []gestureAction {
	if !g.active || g.pressed || g.swiping || g.fingers > 1 || now.Sub(g.startedAt) < pressDelay {
		return nil
	}
	g.pressed = true
	return []gestureAction{{kind: actionPress, x: g.startX, y: g.startY}}
}

func (g *gestureRecognizer) up(fingers int, now time.Time) []gestureAction {
	if !g.active {
		return nil
	}
	g.active = false
	g.fingers = max(g.fingers, fingers)
	switch {
	case g.pressed:
		return []gestureAction{{kind: actionRelease, x: g.startX, y: g.startY}}
	case g.swiping:
		if direction, ok := g.direction(now); ok {
			return []gestureAction{{kind: actionNavigate, direction: direction, fingers: g.fingers}}
		}
		return nil
	case g.fingers == 1:
		// A tap shorter than the press delay is still a press.
		return []gestureAction{
			{kind: actionPress, x: g.startX, y: g.startY},
			{kind: actionRelease, x: g.startX, y: g.startY},
		}
	default:
		return nil
	}
}

func (g *gestureRecognizer) travelled() int {
	dx, dy := g.lastX-g.startX, g.lastY-g.startY
	return int(sqrt(float64(dx*dx + dy*dy)))
}

// direction names the way the finger travelled, if the swipe carried far or fast enough to land.
func (g *gestureRecognizer) direction(now time.Time) (string, bool) {
	dx, dy := g.lastX-g.startX, g.lastY-g.startY
	sideways := abs(dx) >= abs(dy)
	along, extent := dy, g.height
	if sideways {
		along, extent = dx, g.width
	}
	elapsed := float64(now.Sub(g.startedAt).Milliseconds())
	thrown := elapsed > 0 && float64(abs(along))/elapsed >= flingPixelsPerMs && abs(along) >= flingMinPixels
	if float64(abs(along)) < float64(extent)*settleFraction && !thrown {
		return "", false
	}
	switch {
	case sideways && along > 0:
		return "right", true
	case sideways:
		return "left", true
	case along > 0:
		return "down", true
	default:
		return "up", true
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func sqrt(v float64) float64 {
	if v <= 0 {
		return 0
	}
	r := v
	for i := 0; i < 20; i++ {
		r = (r + v/r) / 2
	}
	return r
}
