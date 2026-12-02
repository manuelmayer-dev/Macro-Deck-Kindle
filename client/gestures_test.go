package main

import (
	"testing"
	"time"
)

func recognizer() *gestureRecognizer {
	return &gestureRecognizer{width: 600, height: 760}
}

func kinds(actions []gestureAction) []gestureActionKind {
	out := make([]gestureActionKind, len(actions))
	for i, a := range actions {
		out[i] = a.kind
	}
	return out
}

func TestAQuickTapPressesAndReleasesTheTile(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(100, 100, 1, start)

	got := g.up(1, start.Add(50*time.Millisecond))

	if len(got) != 2 || got[0].kind != actionPress || got[1].kind != actionRelease {
		t.Fatalf("got %v", kinds(got))
	}
}

func TestAHeldFingerPressesAfterTheDelayAndReleasesOnLift(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(100, 100, 1, start)

	if got := g.tick(start.Add(pressDelay / 2)); len(got) != 0 {
		t.Fatalf("pressed too early: %v", kinds(got))
	}
	pressed := g.tick(start.Add(pressDelay))
	released := g.up(1, start.Add(time.Second))

	if len(pressed) != 1 || pressed[0].kind != actionPress || len(released) != 1 || released[0].kind != actionRelease {
		t.Fatalf("pressed %v released %v", kinds(pressed), kinds(released))
	}
}

func TestASwipeNeverPressesTheTileItStartedOn(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(500, 300, 1, start)
	g.move(480, 300, 1)
	g.move(200, 300, 1)

	ticked := g.tick(start.Add(pressDelay))
	got := g.up(1, start.Add(400*time.Millisecond))

	if len(ticked) != 0 || len(got) != 1 || got[0].kind != actionNavigate || got[0].direction != "left" {
		t.Fatalf("ticked %v, got %+v", kinds(ticked), got)
	}
}

func TestAShortSlowDragSpringsBackWithoutNavigating(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(300, 300, 1, start)
	g.move(300, 360, 1)

	if got := g.up(1, start.Add(2*time.Second)); len(got) != 0 {
		t.Fatalf("expected nothing, got %+v", got)
	}
}

func TestAFastShortFlickStillNavigates(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(300, 200, 1, start)
	g.move(300, 290, 1)

	got := g.up(1, start.Add(60*time.Millisecond))

	if len(got) != 1 || got[0].direction != "down" {
		t.Fatalf("got %+v", got)
	}
}

func TestTwoFingersSidewaysReportTwoFingers(t *testing.T) {
	g, start := recognizer(), time.Now()
	g.down(100, 300, 1, start)
	g.move(110, 300, 2)
	g.move(400, 300, 2)

	got := g.up(2, start.Add(300*time.Millisecond))

	if len(got) != 1 || got[0].fingers != 2 || got[0].direction != "right" {
		t.Fatalf("got %+v", got)
	}
}
