package gateway

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DamonZS/Jianmu/internal/netproxy"
)

// upstreamTLS is what the gateway's transports dial TLS with: nil, the
// system's roots, but for a test trusting its own server.
var upstreamTLS *tls.Config

// upstreamTransport is the gateway's transport to the vendors: a provider
// with a proxy of its own is sent through a transport kept for that proxy
// (#237), and the ChatGPT backend over HTTP/1.1 (netproxy.HTTP1), a
// streamed turn to it over its WebSocket (codexSocket), as one to a
// Responses provider whose Socket is set is (#5781). Every
// other vendor is spoken HTTP/2 to wherever it offers it. A large body
// whose connection was dropped for a lost ping goes again through a
// transport that does not ping (#3909), and so do the large bodies after
// it for a while (slowFor). A connection a vendor refused a request on
// for where it comes from is not used again (regionFresh). A request that
// finds its kept-alive connection dropped is sent again on a new one
// (replayable). A vendor is given upstreamHeaderWait to begin answering,
// but for a drawing, which an images API answers only once it has drawn:
// it goes through a transport of its own that waits as long as Settings'
// Image generation timeout gives it (drawWithin), up to 60 minutes.
func upstreamTransport() http.RoundTripper {
	return drawsApart{
		any:     codexSocket{replayable{freshAfterRegion(stallGuard{netproxy.Dispatch(vendorTransport(upstreamHeaderWait))})}},
		draws:   replayable{freshAfterRegion(stallGuard{netproxy.Dispatch(vendorTransport(0))})},
		uploads: codexSocket{replayable{freshAfterRegion(stallGuard{netproxy.Dispatch(uploadTransport(upstreamHeaderWait))})}},
		slow:    new(atomic.Int64),
	}
}

// upstreamHeaderWait is how long a vendor is given to begin answering a
// request that isn't a drawing.
var upstreamHeaderWait = 10 * time.Minute

// uploadBytes is the body size from which a request goes to a vendor over
// a connection the read-idle ping does not watch: on an uplink under about
// 3KB/s a body this big is still being delivered when the ping is due
// (netproxy.PingAfter), and the ping's answer can only come back after the
// last byte, behind the body it was queued behind (netproxy.PingWait after
// it). #3909 sent a 175k-token turn, ~680KB, on a 2-10KB/s uplink.
var uploadBytes int64 = 64 << 10

// slowFor is how long, after a large body's connection was dropped for
// a lost ping, the large bodies after it skip the ping and its lost try.
var slowFor = 30 * time.Minute

// uploadStall is how long a request's write may put no bytes on its
// connection before that connection is given up on: what the read-idle
// ping cannot tell apart from a body still being delivered.
var uploadStall = time.Minute

// vendorTransport is a transport to the vendors that gives one wait to
// begin answering, none for 0: the request's context then bounds it.
// A silent HTTP/2 connection is pinged and dropped (#2843), by a health
// check that doesn't ping a vendor still thinking into ending the
// connection (netproxy.CalmHTTP2).
func vendorTransport(wait time.Duration) *http.Transport {
	t := plainVendorTransport(wait)
	netproxy.CalmHTTP2(t)
	return t
}

func plainVendorTransport(wait time.Duration) *http.Transport {
	return &http.Transport{
		Proxy:                 netproxy.Func,
		ResponseHeaderTimeout: wait,
		MaxIdleConnsPerHost:   8,
		// Shorter than the idle timeout of most vendors' fronts, NATs
		// and proxies: one of them may have forgotten a connection
		// while Go still kept it, and a turn written into it failed
		// with "wsasend: An existing connection was forcibly closed
		// by the remote host" (a Codex /v1/responses turn with a
		// 664k-token context). 90s outlived them; 30s costs one more
		// handshake after half a minute of no requests, nothing to a
		// turn whose body and stream take minutes. A connection that
		// is dropped sooner is still sent again by replayable.
		IdleConnTimeout:   30 * time.Second,
		ForceAttemptHTTP2: true,
		TLSClientConfig:   upstreamTLS,
	}
}

// uploadTransport is vendorTransport for a request whose body may still be
// under way when the connection has had no frame for a while: an HTTP/2
// ping is written behind that body's own DATA, so its answer comes only
// after the last byte a slow uplink is still delivering, and the health
// check closed a connection that was working (#3909). No ping here; a
// write that moves no bytes ends the connection (WriteByteTimeout), and a
// vendor that never begins answering is ended by the response header wait.
func uploadTransport(wait time.Duration) *http.Transport {
	t := plainVendorTransport(wait)
	t.HTTP2 = &http.HTTP2Config{WriteByteTimeout: uploadStall}
	return t
}

// uploading says r's body can outlast the vendor's silence: one of a
// length nobody stated (written as it is read), or one over uploadBytes.
func uploading(r *http.Request) bool {
	return r.Body != nil && r.Body != http.NoBody &&
		(r.ContentLength < 0 || r.ContentLength >= uploadBytes)
}

// drawsApart sends a drawing's request (drawWaitOf) through draws, every
// other through any, but for a large body (uploading) on an uplink found
// slow: through uploads.
//
// The ping stays on a large body by default, as a silent connection
// (#2843) takes a body that fits its send buffer and answers nothing for
// the 10-minute header wait. When the ping is lost under a large body, the
// body may still have been on its way (#3909), so it is sent once more
// through uploads, on a new connection, and the large bodies until
// slowFor has passed go there first. A connection that really was dead
// costs nothing more: the new one is dialled either way.
type drawsApart struct {
	any, draws, uploads http.RoundTripper
	// slow is when the uplink was last found slow, in Unix nanoseconds.
	slow *atomic.Int64
}

func (t drawsApart) RoundTrip(r *http.Request) (*http.Response, error) {
	if _, ok := drawWaitOf(r.Context()); ok {
		return t.draws.RoundTrip(r)
	}
	if !uploading(r) || t.slow == nil {
		return t.any.RoundTrip(r)
	}
	if time.Since(time.Unix(0, t.slow.Load())) < slowFor {
		return t.uploads.RoundTrip(r)
	}
	res, err := t.any.RoundTrip(r)
	if err == nil || !lostPing(err) || r.GetBody == nil || r.Context().Err() != nil {
		return res, err
	}
	body, gerr := r.GetBody()
	if gerr != nil {
		return nil, err
	}
	t.slow.Store(time.Now().UnixNano())
	again := r.Clone(r.Context())
	again.Body = body
	return t.uploads.RoundTrip(again)
}

// lostPing says err is Go's HTTP/2 transport closing a connection whose
// health ping went unanswered (closeForLostPing).
func lostPing(err error) bool {
	return strings.Contains(err.Error(), "http2: client connection lost")
}

// replayable lets a request be sent again on a new connection when the
// one it went out on was closed by the far side before the request was
// sent: Go's transports do that themselves only for some of these ends —
// a GET or a request marked idempotent on a kept-alive HTTP/1.1 connection
// whose reply was EOF (#2136: Pi's Codex turn through Clash), a fresh
// connection closed before anything was written, an HTTP/2 connection
// that said GOAWAY. A POST whose large body was partly written into a
// stale keep-alive connection, HTTP/1.1 or HTTP/2, is left to fail: the
// write error is neither "nothing written" nor a read error, so Go will
// not retry it (Windows: "wsasend: An existing connection was forcibly
// closed by the remote host"). jianmu's routing asked the vendor again a
// second later, usually on a new connection; here it is asked again at
// once, without the 502 in between. The mark is an X-Idempotency-Key with
// no value, which Go reads and never sends: the vendor sees the request as
// before, and nothing goes out that the routing didn't already send.
type replayable struct{ http.RoundTripper }

// RoundTrip sends req, marked so. A connection closed by the far side as
// soon as it opened — right after the TLS handshake, while the request
// was being written — Go gives up on at once, as it isn't a kept-alive
// one: "write tcp …: use of closed network connection" (dealyang_ on X:
// a Codex turn through a TUN proxy's fake IP, 198.18.0.17). When the
// reader saw the close before the write began, as on a busy machine, Go
// says only "EOF" (#5519). Both go again, as long as the write had not
// finished. So does a kept-alive connection that the far side reset
// while a large body was being written, HTTP/1.1 or HTTP/2: the
// connection it used is closed here so the next try cannot be handed it
// again. An HTTP/2 connection's other closes are left to CalmHTTP2 and
// drawsApart's lostPing (the health check's, the stall guard's). A write
// that completed before the close is never sent again: the vendor may
// have acted on it.
// Still closed, the error says why (errClosedUnsent), and the routing
// rests nobody for it (failProxy).
func (t replayable) RoundTrip(req *http.Request) (*http.Response, error) {
	_, marked := req.Header["Idempotency-Key"]
	if _, ok := req.Header["X-Idempotency-Key"]; ok {
		marked = true
	}
	r := req
	if !marked && req.Method != http.MethodGet && req.Method != http.MethodHead &&
		(req.Body == nil || req.Body == http.NoBody || req.GetBody != nil) {
		// a copy, as a RoundTripper leaves its caller's request as it was
		r = req.Clone(req.Context())
		r.Header["X-Idempotency-Key"] = nil
	}
	for n := 0; ; n++ {
		var fresh, h2, wrote atomic.Bool
		var used atomic.Value // net.Conn, once GotConn has run
		trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) {
			fresh.Store(!i.Reused)
			if i.Conn != nil {
				used.Store(i.Conn)
			}
			if tc, ok := i.Conn.(interface{ ConnectionState() tls.ConnectionState }); ok {
				h2.Store(tc.ConnectionState().NegotiatedProtocol == "h2")
			}
		}, WroteRequest: func(i httptrace.WroteRequestInfo) {
			wrote.Store(i.Err == nil)
		}}
		try := r.WithContext(httptrace.WithClientTrace(r.Context(), trace))
		res, err := t.RoundTripper.RoundTrip(try)
		if err == nil || req.Context().Err() != nil {
			return res, err
		}
		// Once the write succeeded the vendor may have acted on the
		// request. On a new connection a close before the write began
		// is the network's; on a kept-alive one only a reset the far
		// side sent while the body was going out is safe to send again
		// — a close of jianmu's own belongs to the health check (#2843)
		// or the upload transport (#3909), not here.
		unsent := false
		switch {
		case wrote.Load():
		case h2.Load():
			// HTTP/2's own closes belong to CalmHTTP2 and to
			// drawsApart's lostPing (#2843, #3909); only a reset
			// the far side sent mid-write is sent again here.
			unsent = remoteWriteReset(err)
		case fresh.Load():
			unsent = closedBeforeSent(err) || endedUnwritten(err)
		default:
			unsent = closedBeforeSent(err)
		}
		if !unsent {
			return res, err
		}
		if n >= len(unsentAgain) || (r.Body != nil && r.Body != http.NoBody && r.GetBody == nil) {
			return nil, errClosedUnsent{err: err, tries: n + 1}
		}
		// The transport's reader may not have seen the close yet: drop
		// the connection ourselves, so the next try dials a new one.
		if c, ok := used.Load().(net.Conn); ok {
			c.Close()
		}
		select {
		case <-req.Context().Done():
			return nil, err
		case <-time.After(unsentAgain[n]):
		}
		again := r.Clone(r.Context())
		if r.GetBody != nil {
			body, gerr := r.GetBody()
			if gerr != nil {
				return nil, err
			}
			again.Body = body
		}
		r = again
	}
}

// unsentAgain is the pause before each new try of a request whose
// connection was closed before the whole of it was sent.
var unsentAgain = []time.Duration{250 * time.Millisecond, time.Second}

// closedBeforeSent says err is Go's HTTP/1.1 transport failing to write
// the request: the far side had closed the connection, so the write found
// it closed by the reader ("use of closed network connection") or broken
// ("broken pipe", "connection reset by peer"). The request never went out
// whole, so the vendor had no request to act on; a reply the vendor sent
// before closing is a reply, and a connection ending after the whole
// request went out is a read error, never sent again here. (Go's
// "nothing written" doesn't hold over TLS: a server had read 1186 bytes
// of a request Go called unwritten.) A TLS connection the reader closed
// first fails the write with a bare net.ErrClosed; the reader's own end is
// "EOF" or a read error, read by endedUnwritten. A close the reader saw
// before the request was handed to the connection is Go's
// errServerClosedIdle (seen on Windows).
func closedBeforeSent(err error) bool {
	return isNetworkWrite(err) || errors.Is(err, net.ErrClosed) ||
		strings.Contains(err.Error(), "http: server closed idle connection")
}

func isNetworkWrite(err error) bool {
	var op *net.OpError
	if !errors.As(err, &op) {
		return false
	}
	if op.Op == "readfrom" {
		return errors.As(op.Err, &op) && op.Op == "write"
	}
	return op.Op == "write"
}

// remoteWriteReset says err is a write the far side ended while the
// request was still going out — Go's *net.OpError with Op "write" and a
// syscall error behind it: "wsasend: An existing connection was forcibly
// closed by the remote host" (Windows' WSAECONNRESET), "broken pipe",
// "connection reset by peer". A close of jianmu's own is not one:
// net.ErrClosed / "use of closed network connection" is the health
// check ending a silent connection (#2843), or stallGuard ending one
// whose body stopped moving, and those ask again in their own way.
func remoteWriteReset(err error) bool {
	return isNetworkWrite(err) && !errors.Is(err, net.ErrClosed) &&
		!strings.Contains(err.Error(), "use of closed network connection")
}

// endedUnwritten says err is the reader's end of a connection the far
// side closed — "EOF", or a read error such as a reset — which counts as
// closed before sent only while the request's write had not finished
// (no WroteRequest without an error): on a busy machine Go's write
// goroutine may not have run yet when a proxy's close right after the
// handshake arrives, so the reader sees the end first and Go returns a
// bare "EOF", not a write error (#5519). Once the whole request was
// written, the same end may follow a vendor that read and acted on it,
// and it is never sent again here.
func endedUnwritten(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.As(err, &op) && op.Op == "read" && !op.Timeout()
}

// errClosedUnsent is a request's error once every new connection it was
// tried on was closed before the whole of it was sent: what went wrong and
// where to look, read by failure as nobody's fault (closedUnsentWords).
type errClosedUnsent struct {
	err   error
	tries int
}

func (e errClosedUnsent) Error() string {
	return fmt.Sprintf("%v (%s, %d times: the connection was closed by the network or a proxy before the whole request was sent, so the vendor had nothing to act on; check the proxy or VPN this computer goes through)", e.err, closedUnsentWords, e.tries)
}

func (e errClosedUnsent) Unwrap() error { return e.err }

// closedUnsentWords mark errClosedUnsent in a failure's message.
const closedUnsentWords = "closed before sent"

// regionFresh drops the kept-alive connections of next once a vendor has
// refused a request on one of them for where it comes from (regionWords):
// Google's 400 "User location is not supported for the API use." is
// decided per connection by the edge it reached, and the next request on
// that connection, whatever account it carries, was refused the same,
// while a new connection, to another edge, was answered (#5182, ggdayup:
// every Antigravity account of a pool refused within 10s on one reused
// connection, a new one answered 12s later). The refused reply's body is
// watched as it is read; when it ends, the idle connections are closed,
// so the try after it dials a new one. A connection another request is
// still reading at that moment is left to finish, and dropped before the
// next request through next instead (pending), if it is idle by then.
type regionFresh struct {
	next    http.RoundTripper
	pending *atomic.Bool
}

func freshAfterRegion(next http.RoundTripper) regionFresh {
	return regionFresh{next: next, pending: new(atomic.Bool)}
}

func (t regionFresh) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.pending.CompareAndSwap(true, false) {
		t.CloseIdleConnections()
	}
	res, err := t.next.RoundTrip(r)
	if err != nil || res.StatusCode < 400 || res.Body == nil || res.Body == http.NoBody {
		return res, err
	}
	res.Body = &regionWatch{ReadCloser: res.Body, t: t}
	return res, nil
}

// CloseIdleConnections closes next's, where it keeps any.
func (t regionFresh) CloseIdleConnections() {
	if c, ok := t.next.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// regionWatchBytes is how much of a failed reply's body regionWatch keeps
// to read the refusal's words from: an error's words come first.
const regionWatchBytes = 8 << 10

// regionWatch is a failed reply's body, its first bytes kept: once it is
// read to its end or closed, a region refusal in them has the
// connections dropped (regionFresh).
type regionWatch struct {
	io.ReadCloser
	t    regionFresh
	mu   sync.Mutex
	head []byte
	done bool
}

func (b *regionWatch) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := regionWatchBytes - len(b.head); room > 0 && n > 0 {
		b.head = append(b.head, p[:min(n, room)]...)
	}
	if err == io.EOF && !b.done && regionWords.Match(wordsOf(b.head)) {
		// HTTP/1.1 puts the connection back as the body ends, before any
		// Close: the next request through the transport finds it gone
		b.t.pending.Store(true)
	}
	return n, err
}

func (b *regionWatch) Close() error {
	err := b.ReadCloser.Close()
	b.mu.Lock()
	refused := !b.done && regionWords.Match(wordsOf(b.head))
	b.done = true
	b.mu.Unlock()
	if refused {
		// the stream is over once Close returns: its connection is idle,
		// unless another request is on it
		b.t.pending.Store(true)
		b.t.CloseIdleConnections()
	}
	return err
}
