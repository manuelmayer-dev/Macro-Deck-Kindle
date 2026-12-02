package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLongAddressesAndErrorsWrapInsteadOfRunningOff(t *testing.T) {
	lines := wrap("dial tcp 192.168.20.13:8197: connect: connection refused by the remote host", 20)

	for _, line := range lines {
		if len([]rune(line)) > 20 {
			t.Fatalf("line %q is longer than 20", line)
		}
	}
	if joined := strings.Join(lines, " "); !strings.Contains(joined, "192.168.20.13:8197:") {
		t.Fatalf("address lost while wrapping: %q", joined)
	}
}

func TestTheSingleHostOfOlderConfigsIsCarriedOverOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hosts.json")
	legacy := config{Host: "192.168.20.13", Port: 8197, Token: "secret"}

	first := loadHosts(path, legacy)
	again := loadHosts(path, legacy)

	if len(first.Hosts) != 1 || len(again.Hosts) != 1 || again.Hosts[0].Token != "secret" {
		t.Fatalf("got %+v then %+v", first.Hosts, again.Hosts)
	}
}

func TestPairingAHostAgainReplacesItAndSelectsIt(t *testing.T) {
	store := loadHosts(filepath.Join(t.TempDir(), "hosts.json"), config{})
	store.upsert(hostEntry{Name: "Desk", Host: "10.0.0.2", Port: 8197, Token: "old"})
	store.upsert(hostEntry{Name: "Studio", Host: "10.0.0.3", Port: 8197, Token: "x"})

	store.upsert(hostEntry{Name: "Desk", Host: "10.0.0.2", Port: 8197, Token: "new"})

	current, _ := store.current()
	if len(store.Hosts) != 2 || current.Token != "new" {
		t.Fatalf("got %+v selected %d", store.Hosts, store.Selected)
	}
}

func TestTheMacroDeckServiceIsRecognisedWithItsName(t *testing.T) {
	// A minimal mDNS answer: PTR _macrodeck._tcp.local plus a TXT record "name=Studio".
	msg := []byte{0, 0, 0x84, 0, 0, 0, 0, 2, 0, 0, 0, 0}
	service := []byte{10, '_', 'm', 'a', 'c', 'r', 'o', 'd', 'e', 'c', 'k', 4, '_', 't', 'c', 'p', 5, 'l', 'o', 'c', 'a', 'l', 0}
	msg = append(msg, service...)
	msg = append(msg, 0, 12, 0, 1, 0, 0, 0, 120, 0, 2, 0xC0, 12)
	msg = append(msg, 0xC0, 12, 0, 16, 0, 1, 0, 0, 0, 120, 0, 12, 11, 'n', 'a', 'm', 'e', '=', 'S', 't', 'u', 'd', 'i', 'o')

	name, ok := parseMacroDeckAnswer(msg)

	if !ok || name != "Studio" {
		t.Fatalf("got %q, %v", name, ok)
	}
}

func TestOtherServicesAreIgnored(t *testing.T) {
	msg := []byte{0, 0, 0x84, 0, 0, 0, 0, 1, 0, 0, 0, 0, 5, '_', 'h', 't', 't', 'p', 4, '_', 't', 'c', 'p', 5, 'l', 'o', 'c', 'a', 'l', 0, 0, 12, 0, 1, 0, 0, 0, 120, 0, 0}

	if _, ok := parseMacroDeckAnswer(msg); ok {
		t.Fatal("an _http answer was taken for Macro Deck")
	}
}
