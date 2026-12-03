package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Error is a harness-level error frame.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("harness %s: %s", e.Code, e.Message) }

// ErrClosed is returned once a client's connection is gone.
var ErrClosed = errors.New("harness: connection closed")

// Request is a request frame body. Callers set Req plus the fields the tag
// requires; the client adds "v" and "id".
type Request map[string]any

// Client is one connection to the harness API bridge.
//
// The bridge holds at most one attached session per connection, so a Manager
// that watches many sessions opens one Client per attached session. Requests
// are correlated by the reply_to id the server echoes; a frame without one is a
// stream event.
type Client struct {
	conn    net.Conn
	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan *Frame
	closed  bool
	closeEr error

	events chan *Frame

	// Server identity and capabilities from the handshake.
	Server       string
	Version      int
	Capabilities []string

	requestTimeout time.Duration
	onUnknown      func(kind string, raw json.RawMessage)
}

// DialOptions configures a connection.
type DialOptions struct {
	// SocketPath defaults to APISocketPath().
	SocketPath string
	// ClientName is the identity sent in the handshake.
	ClientName string
	// RequestTimeout bounds a request awaiting a reply. Zero disables.
	RequestTimeout time.Duration
	// EventBuffer sizes the event channel. Defaults to 1024.
	EventBuffer int
	// OnUnknownEvent is called for event kinds this client does not decode.
	OnUnknownEvent func(kind string, raw json.RawMessage)
}

// Dial connects to the bridge and completes the protocol handshake.
func Dial(ctx context.Context, opts DialOptions) (*Client, error) {
	if opts.SocketPath == "" {
		opts.SocketPath = APISocketPath()
	}
	if opts.ClientName == "" {
		opts.ClientName = "jcode-manager"
	}
	if opts.EventBuffer == 0 {
		opts.EventBuffer = 1024
	}
	if opts.RequestTimeout == 0 {
		opts.RequestTimeout = 30 * time.Second
	}

	conn, err := dialBridge(ctx, opts.SocketPath)
	if err != nil {
		return nil, fmt.Errorf("dial harness socket %s: %w", opts.SocketPath, err)
	}

	c := &Client{
		conn:           conn,
		pending:        make(map[int64]chan *Frame),
		events:         make(chan *Frame, opts.EventBuffer),
		requestTimeout: opts.RequestTimeout,
		onUnknown:      opts.OnUnknownEvent,
	}
	go c.readLoop()

	reply, err := c.Do(ctx, Request{
		"req":         "hello",
		"min_version": APIVersionMajor,
		"max_version": APIVersionMajor,
		"client":      opts.ClientName,
	})
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}
	if reply.Ev != EvHelloOK {
		_ = c.Close()
		return nil, fmt.Errorf("handshake: unexpected reply %q", reply.Ev)
	}
	c.Server = reply.Server
	c.Version = reply.Version
	c.Capabilities = reply.Capabilities
	return c, nil
}

// Supports reports whether the server advertised a capability. Clients must
// check rather than assume: the bridge omits "permissions", for instance, and a
// client that waits for a permission prompt would wait forever.
func (c *Client) Supports(capability string) bool {
	for _, cap := range c.Capabilities {
		if cap == capability {
			return true
		}
	}
	return false
}

// Events returns the stream of frames that were not replies to a request.
func (c *Client) Events() <-chan *Frame { return c.events }

func (c *Client) readLoop() {
	// The only sender owns the close. fail() used to close this channel from
	// whichever goroutine called Close, which raced the send below.
	defer close(c.events)

	// bufio.Reader, not bufio.Scanner.
	//
	// A Scanner has a fixed maximum token size, and a frame larger than it is a
	// permanent, unrecoverable error for the whole connection: it stops reading
	// and every later request fails. That is what happened with a real 24 MB
	// transcript against a 16 MB cap. The session was not merely slow to open,
	// it reported "No messages yet" and stayed that way, because get_history
	// returned one line the reader refused to deliver.
	//
	// A Reader grows as needed, so the ceiling is available memory rather than a
	// number chosen in advance. Frame size is bounded by what jcode sends, and
	// jcode already holds that transcript in memory to produce it.
	reader := bufio.NewReaderSize(c.conn, 64*1024)
	for {
		line, err := readFrameLine(reader)
		if err != nil {
			if err == nil {
				err = ErrClosed
			}
			c.fail(err)
			return
		}
		if len(line) == 0 {
			continue
		}
		raw := make(json.RawMessage, len(line))
		copy(raw, line)

		var f Frame
		if err := json.Unmarshal(raw, &f); err != nil {
			// A frame we cannot decode must not kill the connection.
			if handler := c.unknownHandler(); handler != nil {
				handler("<undecodable>", raw)
			}
			continue
		}
		f.Raw = raw

		if f.ReplyTo != nil {
			c.mu.Lock()
			ch, ok := c.pending[*f.ReplyTo]
			delete(c.pending, *f.ReplyTo)
			c.mu.Unlock()
			if ok {
				ch <- &f
				close(ch)
				continue
			}
			// Unmatched reply: treat as an event rather than dropping it.
		}
		if !IsKnownEvent(f.Ev) {
			if handler := c.unknownHandler(); handler != nil {
				handler(f.Ev, raw)
			}
		}
		select {
		case c.events <- &f:
		default:
			// Backpressure: the consumer is behind. Dropping the oldest frame
			// keeps the connection alive and preserves recency, which matters
			// more than a stale delta.
			select {
			case <-c.events:
			default:
			}
			select {
			case c.events <- &f:
			default:
			}
		}
	}
}

// readFrameLine reads one newline-delimited frame of any length.
//
// bufio.Reader.ReadString would allocate the whole line as a string and then a
// second copy for the JSON decoder; ReadLine keeps one growing buffer instead,
// which matters when a single frame is tens of megabytes. ReadLine also strips
// the line ending, including a CR, so a CRLF writer cannot produce undecodable
// JSON here.
func readFrameLine(reader *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, more, err := reader.ReadLine()
		if err != nil {
			return nil, err
		}
		if !more && buf == nil {
			// The common case: the whole frame was already buffered, so it is
			// used directly and copied by the caller.
			return chunk, nil
		}
		buf = append(buf, chunk...)
		if !more {
			return buf, nil
		}
	}
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.closeEr = err
	pending := c.pending
	c.pending = map[int64]chan *Frame{}
	c.mu.Unlock()

	for _, ch := range pending {
		close(ch)
	}
	// The events channel is closed by readLoop, which is its only sender.
	// Closing it here raced that send and panicked with "send on closed
	// channel" whenever a connection was closed from another goroutine, which
	// pooling made routine. Closing the socket is what stops the read loop, and
	// it closes the channel on its way out.
	_ = c.conn.Close()
}

// Notify writes a request without awaiting a request-level reply.
func (c *Client) Notify(req Request) error {
	_, _, err := c.write(req)
	return err
}

func (c *Client) write(req Request) (int64, chan *Frame, error) {
	c.mu.Lock()
	if c.closed {
		err := c.closeEr
		c.mu.Unlock()
		if err == nil {
			err = ErrClosed
		}
		return 0, nil, err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan *Frame, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	frame := make(map[string]any, len(req)+2)
	for k, v := range req {
		frame[k] = v
	}
	frame["v"] = APIVersionMajor
	frame["id"] = id

	payload, err := json.Marshal(frame)
	if err != nil {
		c.forget(id)
		return 0, nil, err
	}
	payload = append(payload, '\n')

	c.writeMu.Lock()
	_, err = c.conn.Write(payload)
	c.writeMu.Unlock()
	if err != nil {
		c.forget(id)
		return 0, nil, err
	}
	return id, ch, nil
}

func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Do sends a request and returns its reply frame. An "error" reply is returned
// as *Error.
func (c *Client) Do(ctx context.Context, req Request) (*Frame, error) {
	id, ch, err := c.write(req)
	if err != nil {
		return nil, err
	}

	var timeout <-chan time.Time
	if c.requestTimeout > 0 {
		t := time.NewTimer(c.requestTimeout)
		defer t.Stop()
		timeout = t.C
	}

	select {
	case f, ok := <-ch:
		if !ok || f == nil {
			c.mu.Lock()
			cerr := c.closeEr
			c.mu.Unlock()
			if cerr == nil {
				cerr = ErrClosed
			}
			return nil, cerr
		}
		if f.Ev == EvError {
			return f, &Error{Code: f.Code, Message: f.Message}
		}
		return f, nil
	case <-ctx.Done():
		c.forget(id)
		return nil, ctx.Err()
	case <-timeout:
		c.forget(id)
		return nil, fmt.Errorf("harness request %v timed out after %s", req["req"], c.requestTimeout)
	}
}

// Close disconnects. It never stops the jcode server: sessions outlive the
// Manager by design.
func (c *Client) Close() error {
	c.fail(ErrClosed)
	return nil
}

// Closed reports whether the connection has failed or been closed. A pooled
// connection must not be handed to a new owner after it has died.
func (c *Client) Closed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// SetUnknownEventHandler replaces the callback for event kinds this client does
// not decode.
//
// A connection outlives the watcher that used it, so the handler has to move
// with ownership; otherwise a reused connection would report events to a
// watcher that has already stopped. The read loop reads this concurrently, so
// it is guarded rather than assigned directly.
func (c *Client) SetUnknownEventHandler(fn func(kind string, raw json.RawMessage)) {
	c.mu.Lock()
	c.onUnknown = fn
	c.mu.Unlock()
}

func (c *Client) unknownHandler() func(kind string, raw json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.onUnknown
}

// DrainEvents discards buffered events.
//
// Called when a pooled connection changes hands, so frames from the previous
// session cannot be read as the new one's. Without this a reused connection
// would deliver another session's output into a fresh transcript.
func (c *Client) DrainEvents() {
	for {
		select {
		case _, ok := <-c.events:
			if !ok {
				return
			}
		default:
			return
		}
	}
}
