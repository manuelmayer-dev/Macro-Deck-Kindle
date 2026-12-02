package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"
)

// bridgePort is where the Kindle Bridge plugin listens; the setup dialog shows the same.
const bridgePort = 8197

type hostEntry struct {
	Name  string `json:"name"`
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Token string `json:"token"`
}

func (h hostEntry) address() string {
	return net.JoinHostPort(h.Host, strconv.Itoa(h.Port))
}

// hostStore keeps every paired computer on the Kindle; the token is the only secret and never leaves the device.
type hostStore struct {
	path     string
	Hosts    []hostEntry `json:"hosts"`
	Selected int         `json:"selected"`
}

func loadHosts(path string, legacy config) *hostStore {
	store := &hostStore{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, store)
	}
	// The first version kept a single host in config.json; carry it over once.
	if len(store.Hosts) == 0 && legacy.Host != "" && legacy.Token != "" {
		store.Hosts = append(store.Hosts, hostEntry{Name: legacy.Host, Host: legacy.Host, Port: legacy.Port, Token: legacy.Token})
		store.save()
	}
	if store.Selected < 0 || store.Selected >= len(store.Hosts) {
		store.Selected = 0
	}
	return store
}

func (s *hostStore) current() (hostEntry, bool) {
	if len(s.Hosts) == 0 {
		return hostEntry{}, false
	}
	return s.Hosts[s.Selected], true
}

// upsert stores a paired host, replacing an entry at the same address, and selects it.
func (s *hostStore) upsert(entry hostEntry) {
	for i, h := range s.Hosts {
		if h.Host == entry.Host && h.Port == entry.Port {
			s.Hosts[i] = entry
			s.Selected = i
			s.save()
			return
		}
	}
	s.Hosts = append(s.Hosts, entry)
	s.Selected = len(s.Hosts) - 1
	s.save()
}

func (s *hostStore) knows(host string, port int) bool {
	for _, h := range s.Hosts {
		if h.Host == host && h.Port == port {
			return true
		}
	}
	return false
}

func (s *hostStore) save() {
	data, _ := json.MarshalIndent(s, "", "\t")
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

type discoveredHost struct {
	Name string
	Host string
	Port int
}

// discover broadcasts a request to the Kindle Bridge plugin's UDP port and collects the answers.
func discover(wait time.Duration) []discoveredHost {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer conn.Close()
	request := []byte(`{"type":"discover"}`)
	_, _ = conn.WriteToUDP(request, &net.UDPAddr{IP: net.IPv4bcast, Port: 8198})
	_ = conn.SetReadDeadline(time.Now().Add(wait))

	var found []discoveredHost
	seen := map[string]bool{}
	buf := make([]byte, 512)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return found
		}
		var answer struct {
			Type string `json:"type"`
			Name string `json:"name"`
			Port int    `json:"port"`
		}
		if json.Unmarshal(buf[:n], &answer) != nil || answer.Type != "bridge" || answer.Port <= 0 {
			continue
		}
		key := net.JoinHostPort(from.IP.String(), strconv.Itoa(answer.Port))
		if !seen[key] {
			seen[key] = true
			found = append(found, discoveredHost{Name: answer.Name, Host: from.IP.String(), Port: answer.Port})
		}
	}
}

var errPairingRefused = errors.New("pairing refused")

// pairingSession is one pairing attempt: the computer shows a code, the Kindle sends what the user typed.
type pairingSession struct {
	conn   net.Conn
	reader *bufio.Reader
}

func startPairing(host discoveredHost, kindleName string) (*pairingSession, error) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host.Host, strconv.Itoa(host.Port)), 10*time.Second)
	if err != nil {
		return nil, err
	}
	p := &pairingSession{conn: conn, reader: bufio.NewReader(conn)}
	if err := p.send(map[string]string{"type": "pair", "name": kindleName}); err != nil {
		conn.Close()
		return nil, err
	}
	answer, err := p.read()
	if err != nil {
		conn.Close()
		return nil, err
	}
	if answer["type"] != "pairing" {
		conn.Close()
		return nil, fmt.Errorf("%w: %v", errPairingRefused, answer["reason"])
	}
	return p, nil
}

// submit returns the token on success, or the attempts left after a wrong code.
func (p *pairingSession) submit(code string) (string, int, error) {
	if err := p.send(map[string]string{"type": "pairCode", "code": code}); err != nil {
		return "", 0, err
	}
	answer, err := p.read()
	if err != nil {
		return "", 0, err
	}
	if answer["type"] == "paired" {
		token, _ := answer["token"].(string)
		return token, 0, nil
	}
	left, _ := answer["attemptsLeft"].(float64)
	return "", int(left), nil
}

func (p *pairingSession) close() {
	p.conn.Close()
}

func (p *pairingSession) send(m any) error {
	data, _ := json.Marshal(m)
	_ = p.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := p.conn.Write(append(data, '\n'))
	return err
}

func (p *pairingSession) read() (map[string]any, error) {
	// The code dialog lives for two minutes on the computer; the Kindle waits as long.
	_ = p.conn.SetReadDeadline(time.Now().Add(2 * time.Minute))
	line, err := p.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(line, &m)
}
