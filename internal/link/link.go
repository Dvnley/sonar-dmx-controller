// Package link listens for Ableton Link sessions on the local network, so the
// lights can follow the tempo of a DJ app such as Serato DJ Pro (Setup >
// Expansion Packs > Ableton Link, then the LINK button). It only listens: it
// reads the tempo and play state that every Link peer announces by multicast
// and never joins or changes the session.
package link

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"time"
)

// Group is the Link discovery multicast address.
var Group = &net.UDPAddr{IP: net.IPv4(224, 76, 78, 75), Port: 20808}

var magic = []byte("_asdp_v\x01")

// Message types.
const (
	msgAlive    = 1
	msgResponse = 2
	msgByeBye   = 3
)

// Peer is what one Link peer announces.
type Peer struct {
	ID      [8]byte
	BPM     float64
	Playing *bool // nil when the peer does not share start/stop
	Seen    time.Time
	Gone    bool // the peer said goodbye
}

// Parse reads one discovery packet.
func Parse(pkt []byte) (Peer, error) {
	var p Peer
	if len(pkt) < len(magic)+12 || !bytes.Equal(pkt[:len(magic)], magic) {
		return p, errors.New("not a Link packet")
	}
	h := pkt[len(magic):]
	typ := h[0]
	copy(p.ID[:], h[4:12])
	if typ == msgByeBye {
		p.Gone = true
		return p, nil
	}
	if typ != msgAlive && typ != msgResponse {
		return p, errors.New("unknown Link message")
	}
	body := h[12:]
	for len(body) >= 8 {
		key := string(body[:4])
		size := int(binary.BigEndian.Uint32(body[4:8]))
		body = body[8:]
		if size > len(body) {
			return p, errors.New("short Link entry")
		}
		v := body[:size]
		body = body[size:]
		switch key {
		case "tmln": // tempo (µs per beat), beat origin, time origin
			if size >= 8 {
				if us := int64(binary.BigEndian.Uint64(v[:8])); us > 0 {
					p.BPM = 60e6 / float64(us)
				}
			}
		case "stst": // playing, beats, timestamp
			if size >= 1 {
				on := v[0] != 0
				p.Playing = &on
			}
		}
	}
	if p.BPM == 0 {
		return p, errors.New("no tempo in Link packet")
	}
	return p, nil
}

// Listener follows Link sessions.
type Listener struct {
	mu    sync.Mutex
	peers map[[8]byte]Peer
	conns []*net.UDPConn
	// OnTempo is called (from the listener's goroutines) with the session
	// tempo whenever a peer announces it.
	OnTempo func(bpm float64, peers int)
}

// Listen joins the Link group on every multicast-capable interface (and
// loopback, for a DJ app on the same Mac). It fails only if no interface
// could be joined.
func Listen(onTempo func(bpm float64, peers int)) (*Listener, error) {
	l := &Listener{peers: map[[8]byte]Peer{}, OnTempo: onTempo}
	ifs, _ := net.Interfaces()
	var lastErr error
	for i := range ifs {
		ifi := &ifs[i]
		if ifi.Flags&net.FlagUp == 0 || (ifi.Flags&net.FlagMulticast == 0 && ifi.Flags&net.FlagLoopback == 0) {
			continue
		}
		c, err := net.ListenMulticastUDP("udp4", ifi, Group)
		if err != nil {
			lastErr = err
			continue
		}
		l.conns = append(l.conns, c)
		go l.read(c)
	}
	if len(l.conns) == 0 {
		if c, err := net.ListenMulticastUDP("udp4", nil, Group); err == nil {
			l.conns = append(l.conns, c)
			go l.read(c)
		} else if lastErr == nil {
			lastErr = err
		}
	}
	if len(l.conns) == 0 {
		return nil, lastErr
	}
	return l, nil
}

func (l *Listener) read(c *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		n, _, err := c.ReadFromUDP(buf)
		if err != nil {
			return
		}
		p, err := Parse(buf[:n])
		if err != nil && !p.Gone {
			continue
		}
		l.mu.Lock()
		if p.Gone {
			delete(l.peers, p.ID)
			l.mu.Unlock()
			continue
		}
		p.Seen = time.Now()
		l.peers[p.ID] = p
		for id, q := range l.peers {
			if time.Since(q.Seen) > 10*time.Second {
				delete(l.peers, id)
			}
		}
		count := len(l.peers)
		l.mu.Unlock()
		if l.OnTempo != nil {
			l.OnTempo(p.BPM, count)
		}
	}
}

// Close stops listening.
func (l *Listener) Close() {
	for _, c := range l.conns {
		c.Close()
	}
}

// Packet builds a discovery packet, for tests and the fake session tool.
func Packet(id [8]byte, bpm float64, playing *bool) []byte {
	var b bytes.Buffer
	b.Write(magic)
	b.Write([]byte{msgAlive, 5, 0, 0})
	b.Write(id[:])
	entry := func(key string, v []byte) {
		b.WriteString(key)
		_ = binary.Write(&b, binary.BigEndian, uint32(len(v)))
		b.Write(v)
	}
	tl := make([]byte, 24)
	binary.BigEndian.PutUint64(tl, uint64(int64(60e6/bpm)))
	entry("tmln", tl)
	entry("sess", id[:])
	if playing != nil {
		st := make([]byte, 17)
		if *playing {
			st[0] = 1
		}
		entry("stst", st)
	}
	return b.Bytes()
}
