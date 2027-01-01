package vpn

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"slices"
	"time"

	"cozycast/internal/store"
)

// A check sends small packets through a VPN in use for a few seconds, and
// counts the ones that do not come back: what makes a video stutter, and no
// ping shows. They are questions to the VPN's name server: Proton answers
// only 5 pings a second, whoever they are for, and the rest would count as
// lost.

// Check is how one went, or how far it is.
type Check struct {
	Packets int   `json:"packets"` // to send in all
	Lost    []int `json:"lost"`    // in each step that is over, of Packets/40
	Ping    int   `json:"ping"`    // ms, in the middle of those answered; 0 before it is done
	Done    bool  `json:"done"`
}

const (
	checkPackets = 200
	checkSteps   = 40
	// An answer later than this is as good as none.
	checkWait = time.Second
)

// A variable for tests.
var checkEvery = 20 * time.Millisecond

// ErrNoNames is a VPN whose name servers do not answer.
var ErrNoNames = errors.New("vpn: the name servers do not answer")

// questions asks a name server the same thing many times.
type questions struct {
	conn     net.Conn
	answered []chan time.Time // by number
}

func (t *Tunnel) ask(server netip.Addr, n int) (*questions, error) {
	c, err := t.net.DialUDPAddrPort(netip.AddrPort{}, netip.AddrPortFrom(server, 53))
	if err != nil {
		return nil, err
	}
	q := &questions{conn: c, answered: make([]chan time.Time, n)}
	for i := range q.answered {
		q.answered[i] = make(chan time.Time, 1)
	}
	go func() {
		buf := make([]byte, 1500)
		for {
			n, err := c.Read(buf)
			if err != nil {
				return // closed
			}
			if n < 2 {
				continue
			}
			if i := int(binary.BigEndian.Uint16(buf)); i < len(q.answered) {
				select {
				case q.answered[i] <- time.Now():
				default: // twice
				}
			}
		}
	}()
	return q, nil
}

func (q *questions) send(number int) {
	// For the address of example.com, which it knows after the first.
	msg := []byte("\x00\x00\x01\x00\x00\x01\x00\x00\x00\x00\x00\x00\x07example\x03com\x00\x00\x01\x00\x01")
	binary.BigEndian.PutUint16(msg, uint16(number))
	q.conn.Write(msg) // if that fails, there is no answer
}

// took is how long an answer took; false if it did not come in time.
func (q *questions) took(number int, sent time.Time) (time.Duration, bool) {
	late := time.NewTimer(time.Until(sent.Add(checkWait)))
	defer late.Stop()
	var at time.Time
	select {
	case at = <-q.answered[number]:
	case <-late.C:
		select {
		case at = <-q.answered[number]: // it is only looked at late
		default:
			return 0, false
		}
	}
	return at.Sub(sent), at.Sub(sent) <= checkWait
}

// nameServer finds one of the VPN's that answers.
func (t *Tunnel) nameServer() (netip.Addr, error) {
	for _, server := range t.cfg.DNS {
		if !t.cfg.covers(server) {
			continue
		}
		q, err := t.ask(server, 3) // one alone may be lost
		if err != nil {
			continue
		}
		defer q.conn.Close()
		sent := time.Now()
		for i := range q.answered {
			q.send(i)
		}
		for i := range q.answered {
			if _, ok := q.took(i, sent); ok {
				return server, nil
			}
		}
	}
	return netip.Addr{}, ErrNoNames
}

// check sends the packets and tells how far it is after every step.
func (t *Tunnel) check(ctx context.Context, tell func(Check)) (Check, error) {
	res := Check{Packets: checkPackets, Lost: []int{}}
	server, err := t.nameServer()
	if err != nil {
		return res, err
	}
	q, err := t.ask(server, checkPackets)
	if err != nil {
		return res, err
	}
	defer q.conn.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sent := make(chan time.Time, checkPackets)
	go func() {
		defer close(sent)
		tick := time.NewTicker(checkEvery)
		defer tick.Stop()
		for i := range checkPackets {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			now := time.Now()
			q.send(i)
			sent <- now
		}
	}()
	var times []time.Duration
	lost := 0
	for i := range checkPackets {
		at, ok := <-sent
		if !ok {
			return res, ctx.Err()
		}
		if took, ok := q.took(i, at); ok {
			times = append(times, took)
		} else {
			lost++
		}
		if done := i + 1; done%(checkPackets/checkSteps) == 0 {
			res.Lost = append(res.Lost, lost)
			lost = 0
			if done < checkPackets {
				tell(res)
			}
		}
	}
	if len(times) > 0 {
		slices.Sort(times)
		res.Ping = int(max(times[len(times)/2], time.Millisecond).Milliseconds())
	}
	res.Done = true
	return res, nil
}

// Check checks the connection a room goes through, and tells how far it is and
// how it went, with the server's id. That takes about five seconds.
func (m *Manager) Check(ctx context.Context, room string, tell func(server string, c Check)) error {
	m.change.Lock()
	m.mu.Lock()
	id := ""
	if r := m.rooms[room]; r != nil {
		id = r.server
	}
	c := m.conns[id]
	up := c != nil && c.tun != nil && c.state == Up
	if up {
		c.tests++ // it stays open, even if the room goes elsewhere
	}
	m.mu.Unlock()
	m.change.Unlock()
	if !up {
		return ErrNoAnswer
	}
	res, err := c.tun.check(ctx, func(c Check) { tell(id, c) })

	m.change.Lock()
	m.mu.Lock()
	c.tests--
	m.mu.Unlock()
	m.closeUnused()
	m.change.Unlock()
	if err != nil {
		return err
	}
	m.saveMeasured(context.WithoutCancel(ctx), map[string]store.VPNMeasured{id: {Ping: res.Ping}})
	m.changed()
	tell(id, res)
	return nil
}
