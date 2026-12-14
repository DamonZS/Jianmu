package gateway

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// reusedResetUpstream answers one request on its first connection and
// keeps it alive. The next request on that kept-alive connection is read
// only part way, then ended with a TCP reset from the far side, as a
// proxy, NAT or vendor front does with a connection it forgot while it
// was idle. Requests on a new connection are answered whole.
type reusedResetUpstream struct {
	addr     string
	conns    atomic.Int32
	answered atomic.Int32
	resets   atomic.Int32
	reset    chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	open     []net.Conn
}

func newReusedResetUpstream(t *testing.T) *reusedResetUpstream {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	u := &reusedResetUpstream{addr: ln.Addr().String(), reset: make(chan struct{})}
	u.wg.Add(1)
	go func() {
		defer u.wg.Done()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			n := u.conns.Add(1)
			u.mu.Lock()
			u.open = append(u.open, c)
			u.mu.Unlock()
			u.wg.Add(1)
			go func() {
				defer u.wg.Done()
				defer c.Close()
				u.serve(c, n)
			}()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		u.mu.Lock()
		for _, c := range u.open {
			c.Close()
		}
		u.mu.Unlock()
		u.wg.Wait()
	})
	return u
}

func (u *reusedResetUpstream) serve(c net.Conn, conn int32) {
	br := bufio.NewReader(c)
	for asked := 0; ; asked++ {
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		if conn == 1 && asked == 1 {
			// the write is still under way when the far side goes
			// away: a few bytes read, then a TCP reset
			io.CopyN(io.Discard, req.Body, 512)
			// no req.Body.Close(): a server's Close may drain the
			// rest of the body before returning, which would wait
			// for a client the reset has stopped
			u.resetUp(c)
			return
		}
		body, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return
		}
		u.answered.Add(1)
		reply := []byte(fmt.Sprintf("OK %d", len(body)))
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(reply), reply)
	}
}

func (u *reusedResetUpstream) resetUp(c net.Conn) {
	u.resets.Add(1)
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetLinger(0)
	}
	c.Close() // a reset, not a FIN: the local write fails with it
	close(u.reset)
}

// gatedBody lets a first chunk big enough to leave Go's write buffer go
// out, then waits for the vendor's reset before offering the rest, so
// the request's write really fails part way through instead of landing
// whole in the socket buffer.
type gatedBody struct {
	whole []byte
	gate  <-chan struct{}
	off   int
}

func (b *gatedBody) Read(p []byte) (int, error) {
	if b.off == 0 {
		b.off = copy(p, b.whole[:min(64<<10, len(b.whole))])
		return b.off, nil
	}
	if b.off >= len(b.whole) {
		return 0, io.EOF
	}
	select {
	case <-b.gate:
	case <-time.After(10 * time.Second):
		return 0, fmt.Errorf("the vendor never reset the connection")
	}
	n := copy(p, b.whole[b.off:])
	b.off += n
	return n, nil
}

func (b *gatedBody) Close() error { return nil }

func resetTestClient(t *testing.T) *http.Client {
	t.Helper()
	was := unsentAgain
	unsentAgain = []time.Duration{5 * time.Millisecond, 5 * time.Millisecond}
	t.Cleanup(func() { unsentAgain = was })
	fresh(t)
	s := New()
	t.Cleanup(s.client.CloseIdleConnections)
	return s.client
}

func resetTestPost(t *testing.T, cl *http.Client, addr string, gate <-chan struct{}) (*http.Response, error) {
	t.Helper()
	whole := bytes.Repeat([]byte("x"), 1<<20) // a Codex-sized body
	var r io.Reader = bytes.NewReader(whole)
	if gate != nil {
		r = &gatedBody{whole: whole, gate: gate}
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/responses", r)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(len(whole))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(whole)), nil
	}
	return cl.Do(req)
}

// A keep-alive connection reset while a large turn's body was still
// going out used to fail as a 502, then be asked again a second later by
// the routing. The vendor never had the request, so it goes again at
// once, on a new connection, as one try.
func TestReusedConnectionResetMidBodyIsSentAgain(t *testing.T) {
	u := newReusedResetUpstream(t)
	cl := resetTestClient(t)
	warm, err := cl.Post("http://"+u.addr+"/v1/responses", "application/json", bytes.NewReader([]byte("hi")))
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(warm.Body) // read to EOF so the connection goes back to the pool
	warm.Body.Close()
	res, err := resetTestPost(t, cl, u.addr, u.reset)
	if err != nil {
		t.Fatalf("a kept-alive connection reset mid-body failed: %v", err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("OK %d", 1<<20)
	if res.StatusCode != 200 || string(got) != want {
		t.Fatalf("got %d %q, want 200 %q", res.StatusCode, got, want)
	}
	if n := u.resets.Load(); n != 1 {
		t.Errorf("%d resets, want 1", n)
	}
	if n := u.conns.Load(); n != 2 {
		t.Errorf("%d connections, want 2: the stale one and a new one", n)
	}
	if n := u.answered.Load(); n != 2 {
		t.Errorf("%d requests answered, want 2", n)
	}
}

func TestReadFromWriteResetIsClosedBeforeSent(t *testing.T) {
	reset := &os.SyscallError{Syscall: "write", Err: errors.New("connection reset by peer")}
	write := &net.OpError{Op: "write", Net: "tcp", Err: reset}
	wrapped := &net.OpError{Op: "readfrom", Net: "tcp", Err: write}
	if !closedBeforeSent(wrapped) || !remoteWriteReset(wrapped) {
		t.Errorf("missed a write reset inside TCPConn.ReadFrom: %v", wrapped)
	}
	read := &net.OpError{Op: "readfrom", Net: "tcp", Err: &net.OpError{Op: "read", Net: "tcp", Err: io.ErrUnexpectedEOF}}
	if closedBeforeSent(read) || remoteWriteReset(read) {
		t.Errorf("mistook a body read failure for a write reset: %v", read)
	}
}

// Windows words a reset of a keep-alive connection as a wsasend error
// inside a *net.OpError with Op "write", itself inside a *url.Error from
// http.Client: that is what closedBeforeSent has to recognise.
func TestWindowsResetIsClosedBeforeSent(t *testing.T) {
	write := &net.OpError{
		Op:  "write",
		Net: "tcp",
		Err: &os.SyscallError{Syscall: "wsasend", Err: errors.New("An existing connection was forcibly closed by the remote host")},
	}
	post := &url.Error{Op: "Post", URL: "https://api.toporeduce.cn/v1/responses", Err: write}
	if !closedBeforeSent(post) || !remoteWriteReset(post) {
		t.Fatalf("a wsasend reset was not read as a remote write error: %v", post)
	}
	if endedUnwritten(post) {
		t.Errorf("endedUnwritten(%v) = true: a write error is not a read one", post)
	}
	local := &net.OpError{Op: "write", Net: "tcp", Err: errors.New("use of closed network connection")}
	if remoteWriteReset(local) {
		t.Error("a close of jianmu's own was read as the far side's reset")
	}
	if remoteWriteReset(errors.New("http2: client connection lost")) {
		t.Error("a lost health ping was read as the far side's reset")
	}
}

// writtenEnd is a transport whose one request went out whole on a
// reused connection and then met a connection-level error: the vendor
// may have acted on it, so replayable must leave it alone.
type writtenEnd struct {
	tries atomic.Int32
	err   error
}

func (w *writtenEnd) RoundTrip(r *http.Request) (*http.Response, error) {
	w.tries.Add(1)
	trace := httptrace.ContextClientTrace(r.Context())
	if trace.GotConn != nil {
		trace.GotConn(httptrace.GotConnInfo{Reused: true})
	}
	if trace.WroteRequest != nil {
		trace.WroteRequest(httptrace.WroteRequestInfo{})
	}
	return nil, w.err
}

func TestWrittenRequestOnReusedConnectionIsNotSentAgain(t *testing.T) {
	resetTestClient(t) // the short pauses
	w := &writtenEnd{err: &net.OpError{Op: "write", Net: "tcp", Err: errors.New("connection reset by peer")}}
	cl := &http.Client{Transport: replayable{w}}
	req, err := http.NewRequest(http.MethodPost, "https://api.toporeduce.cn/v1/responses", bytes.NewReader([]byte("whole body")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Do(req); !errors.Is(err, w.err) {
		t.Fatalf("err = %v, want the reset as it was", err)
	}
	if n := w.tries.Load(); n != 1 {
		t.Errorf("%d tries, want 1: a whole request may have reached the vendor", n)
	}
}

// A vendor's front, NAT or proxy drops an idle connection well before
// Go's old 90s: the transport must let its own idle ones go sooner, so
// the next turn is less likely to be written into a forgotten one.
func TestVendorIdleConnectionsExpireSoon(t *testing.T) {
	tr := plainVendorTransport(time.Minute)
	t.Cleanup(tr.CloseIdleConnections)
	if tr.IdleConnTimeout > 30*time.Second {
		t.Errorf("IdleConnTimeout = %s, want at most 30s", tr.IdleConnTimeout)
	}
	if tr.MaxIdleConnsPerHost < 2 {
		t.Errorf("MaxIdleConnsPerHost = %d, want room for concurrent requests", tr.MaxIdleConnsPerHost)
	}
	if tr.ResponseHeaderTimeout != time.Minute {
		t.Errorf("ResponseHeaderTimeout = %s, want the wait it was given", tr.ResponseHeaderTimeout)
	}
}
