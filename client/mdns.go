package main

import (
	"encoding/binary"
	"net"
	"strings"
	"time"
)

// Macro Deck advertises itself as _macrodeck._tcp with a TXT "name=" record. Listing those lets the
// Kindle show computers that run Macro Deck but not yet the Kindle Bridge plugin.

type macroDeckHost struct {
	Name string
	Host string
}

const mdnsService = "_macrodeck._tcp.local"

func mdnsQuery() []byte {
	query := make([]byte, 12)
	binary.BigEndian.PutUint16(query[4:], 1)
	for _, label := range strings.Split(mdnsService, ".") {
		query = append(query, byte(len(label)))
		query = append(query, label...)
	}
	// PTR, class IN with the unicast-response bit, so answers come back to this socket directly.
	return append(query, 0, 0, 12, 0x80, 0x01)
}

func discoverMacroDeck(wait time.Duration) []macroDeckHost {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer conn.Close()
	_, _ = conn.WriteToUDP(mdnsQuery(), &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353})
	_ = conn.SetReadDeadline(time.Now().Add(wait))

	var found []macroDeckHost
	seen := map[string]bool{}
	buf := make([]byte, 9000)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return found
		}
		name, ok := parseMacroDeckAnswer(buf[:n])
		if !ok || seen[from.IP.String()] {
			continue
		}
		seen[from.IP.String()] = true
		found = append(found, macroDeckHost{Name: name, Host: from.IP.String()})
	}
}

// parseMacroDeckAnswer reports whether a DNS message mentions the Macro Deck service, and its TXT name.
func parseMacroDeckAnswer(msg []byte) (string, bool) {
	if len(msg) < 12 {
		return "", false
	}
	questions := int(binary.BigEndian.Uint16(msg[4:]))
	records := int(binary.BigEndian.Uint16(msg[6:])) + int(binary.BigEndian.Uint16(msg[8:])) +
		int(binary.BigEndian.Uint16(msg[10:]))
	offset := 12
	for i := 0; i < questions; i++ {
		_, next, ok := readName(msg, offset)
		if !ok || next+4 > len(msg) {
			return "", false
		}
		offset = next + 4
	}
	mentioned, name := false, ""
	for i := 0; i < records; i++ {
		owner, next, ok := readName(msg, offset)
		if !ok || next+10 > len(msg) {
			break
		}
		kind := binary.BigEndian.Uint16(msg[next:])
		length := int(binary.BigEndian.Uint16(msg[next+8:]))
		data := next + 10
		if data+length > len(msg) {
			break
		}
		if strings.Contains(strings.ToLower(owner), "_macrodeck._tcp") {
			mentioned = true
		}
		if kind == 16 {
			for p := data; p < data+length; {
				size := int(msg[p])
				if p+1+size > data+length {
					break
				}
				if entry := string(msg[p+1 : p+1+size]); strings.HasPrefix(entry, "name=") {
					name = strings.TrimPrefix(entry, "name=")
				}
				p += 1 + size
			}
		}
		offset = data + length
	}
	return name, mentioned
}

// readName decodes a possibly compressed DNS name and returns the offset just after it.
func readName(msg []byte, offset int) (string, int, bool) {
	var labels []string
	end, jumps := -1, 0
	for offset < len(msg) {
		size := int(msg[offset])
		switch {
		case size == 0:
			if end < 0 {
				end = offset + 1
			}
			return strings.Join(labels, "."), end, true
		case size&0xC0 == 0xC0:
			if offset+1 >= len(msg) || jumps > 10 {
				return "", 0, false
			}
			if end < 0 {
				end = offset + 2
			}
			offset = int(binary.BigEndian.Uint16(msg[offset:]) & 0x3FFF)
			jumps++
		default:
			if offset+1+size > len(msg) {
				return "", 0, false
			}
			labels = append(labels, string(msg[offset+1:offset+1+size]))
			offset += 1 + size
		}
	}
	return "", 0, false
}
