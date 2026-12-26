package fwd_test

import (
	"context"
	"io"
	"net"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"cozycast/internal/fwd"
)

// udpEcho answers every datagram with "echo:" and the datagram.
func udpEcho(t *testing.T) string {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			pc.WriteTo(append([]byte("echo:"), buf[:n]...), from)
		}
	}()
	return pc.LocalAddr().String()
}

func tcpEcho(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return l.Addr().String()
}

func roundTrip(t *testing.T, c net.Conn, msg, want string) {
	t.Helper()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil || string(buf[:n]) != want {
		t.Fatalf("got %q %v, want %q", buf[:n], err, want)
	}
}

func TestUDPFlowsPerSender(t *testing.T) {
	target := udpEcho(t)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fwd.UDP(ctx, pc, func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp", target)
	}, 200*time.Millisecond)
	// Two senders (two viewers), each answered on its own.
	a, _ := net.Dial("udp", pc.LocalAddr().String())
	b, _ := net.Dial("udp", pc.LocalAddr().String())
	defer a.Close()
	defer b.Close()
	roundTrip(t, a, "from a", "echo:from a")
	roundTrip(t, b, "from b", "echo:from b")
	// A flow that went quiet ends; a new datagram starts it again.
	time.Sleep(500 * time.Millisecond)
	roundTrip(t, a, "again", "echo:again")
	cancel()
	time.Sleep(50 * time.Millisecond)
	if _, err := pc.WriteTo([]byte("x"), a.LocalAddr()); err == nil {
		t.Fatal("port still open after ctx ended")
	}
}

// bufferConn notes the read buffer asked for.
type bufferConn struct {
	*net.UDPConn
	size *atomic.Int64
}

func (c bufferConn) SetReadBuffer(bytes int) error {
	c.size.Store(int64(bytes))
	return c.UDPConn.SetReadBuffer(bytes)
}

// A keyframe comes from the room in one burst; Linux's default buffer drops
// the end of a big one.
func TestUDPHoldsAKeyframe(t *testing.T) {
	target := udpEcho(t)
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var size atomic.Int64
	go fwd.UDP(ctx, pc, func(ctx context.Context) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, "udp", target)
		if err != nil {
			return nil, err
		}
		return bufferConn{c.(*net.UDPConn), &size}, nil
	}, time.Minute)
	c, err := net.Dial("udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	roundTrip(t, c, "viewer", "echo:viewer")
	// 500 packets, the biggest keyframe at 8 Mbit/s, at some 2300 bytes each
	// as Linux counts them; it doubles what is asked for.
	if got := 2 * size.Load(); got < 500*2300 {
		t.Fatalf("room for %d bytes", got)
	}
}

// Junk from many ports gets no answer from the room: it must not keep the
// next viewer out.
func TestUDPJunkDoesNotKeepViewersOut(t *testing.T) {
	room, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer room.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := room.ReadFrom(buf)
			if err != nil {
				return
			}
			if string(buf[:n]) == "viewer" {
				room.WriteTo([]byte("media"), from)
			}
		}
	}()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var flows atomic.Int32
	go fwd.UDP(ctx, pc, func(ctx context.Context) (net.Conn, error) {
		flows.Add(1)
		return (&net.Dialer{}).DialContext(ctx, "udp", room.LocalAddr().String())
	}, time.Minute)
	for deadline := time.Now().Add(10 * time.Second); flows.Load() < fwd.MaxFlows; {
		if time.Now().After(deadline) {
			t.Fatalf("only %d flows", flows.Load())
		}
		c, err := net.Dial("udp", pc.LocalAddr().String())
		if err != nil {
			t.Fatal(err)
		}
		c.Write([]byte("junk"))
		c.Close()
	}
	viewer, err := net.Dial("udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.Close()
	// A browser repeats its connectivity checks for a while.
	buf := make([]byte, 2048)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		viewer.Write([]byte("viewer"))
		viewer.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if n, err := viewer.Read(buf); err == nil && string(buf[:n]) == "media" {
			return
		}
	}
	t.Fatal("the viewer got no answer")
}

// flakyListener is out of file descriptors the first time.
type flakyListener struct {
	net.Listener
	failed atomic.Bool
}

func (l *flakyListener) Accept() (net.Conn, error) {
	if l.failed.CompareAndSwap(false, true) {
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept4", syscall.EMFILE)}
	}
	return l.Listener.Accept()
}

func TestTCPGoesOnAfterAcceptError(t *testing.T) {
	target := tcpEcho(t)
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer inner.Close()
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		fwd.TCP(context.Background(), &flakyListener{Listener: inner}, func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", target)
		})
	}()
	c, err := net.Dial("tcp", inner.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	roundTrip(t, c, "hello", "hello")
	// Closed is closed: no reason to try again.
	inner.Close()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("still accepting on a closed listener")
	}
}

func TestPortsOpenClose(t *testing.T) {
	udpTarget, tcpTarget := udpEcho(t), tcpEcho(t)
	ports := &fwd.Ports{Host: "127.0.0.1", Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		// The test's two echo servers stand in for one room's port.
		if network == "udp" {
			address = udpTarget
		} else {
			address = tcpTarget
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	if err := ports.Open("room", port, "10.77.0.2:52100"); err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	u, _ := net.Dial("udp", addr)
	defer u.Close()
	roundTrip(t, u, "media", "echo:media")
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, c, "media over tcp", "media over tcp")
	c.Close()
	// Closing frees the port at once; it can be opened again.
	ports.Close("room")
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatal("still listening after Close")
	}
	if err := ports.Open("room", port, "10.77.0.2:52100"); err != nil {
		t.Fatal("reopen:", err)
	}
	ports.Close("room")
}
