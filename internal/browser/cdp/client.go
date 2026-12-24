// Copied between suntoad and kuhl; COPIES.txt and scripts/cdp-sync.sh hold the
// arrangement. Edit here only together with a push or pull: TestCopiesAreMarked
// compares the hash with the other repository's copy.
//
// Keep this file free of suntoad and of kuhl types so it stays copyable.

package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Event is one protocol event, already decoded far enough to be routed.
type Event struct {
	Method  string
	Session string
	Params  json.RawMessage
}

// Conn is one CDP connection to a browser or to one of its targets. Calls are
// answered by id; events go to a channel the caller may read (nobody has to).
type Conn struct {
	ws     *wsConn
	mu     sync.Mutex
	nextID int
	wait   map[int]chan answer
	events chan Event
	done   chan struct{}
	err    error
	once   sync.Once
}

type answer struct {
	result json.RawMessage
	err    error
}

// Dial connects to a browser. endpoint is either a ws:// address or an HTTP
// base like http://127.0.0.1:9333, in which case /json/version names the
// socket.
func Dial(ctx context.Context, endpoint string) (*Conn, error) {
	wsURL, err := webSocketURL(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	ws, err := DialWS(wsURL, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("no CDP at %s: %w", endpoint, err)
	}
	c := &Conn{
		ws:     ws,
		wait:   map[int]chan answer{},
		events: make(chan Event, 4096),
		done:   make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

// webSocketURL turns an HTTP endpoint into the socket address the browser
// reports for itself.
func webSocketURL(ctx context.Context, endpoint string) (string, error) {
	if strings.HasPrefix(endpoint, "ws://") || strings.HasPrefix(endpoint, "wss://") {
		return endpoint, nil
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/json/version", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("no CDP at %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	var info struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", fmt.Errorf("%s did not answer like CDP: %w", endpoint, err)
	}
	if info.WS == "" {
		return "", fmt.Errorf("%s named no webSocketDebuggerUrl", endpoint)
	}
	return info.WS, nil
}

// Call sends one protocol method and waits for its answer. session is empty for
// browser-level methods (Target.*, Browser.*).
func (c *Conn) Call(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	msg := map[string]any{"method": method}
	if params != nil {
		msg["params"] = params
	}
	if session != "" {
		msg["sessionId"] = session
	}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return nil, err
	}
	c.nextID++
	id := c.nextID
	msg["id"] = id
	ch := make(chan answer, 1)
	c.wait[id] = ch
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.wait, id)
		c.mu.Unlock()
	}()

	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	if err := c.ws.WriteText(payload, deadline); err != nil {
		return nil, err
	}
	select {
	case a := <-ch:
		return a.result, a.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if err == nil {
			err = fmt.Errorf("connection closed")
		}
		return nil, err
	}
}

// Events is where protocol events arrive. It is buffered and drops the oldest
// when nobody reads: a page load must not block on an unread event.
func (c *Conn) Events() <-chan Event { return c.events }

// WaitEvent waits for one event by method name, optionally for one session.
func (c *Conn) WaitEvent(ctx context.Context, method, session string) (Event, error) {
	for {
		select {
		case ev := <-c.events:
			if ev.Method == method && (session == "" || ev.Session == session) {
				return ev, nil
			}
		case <-ctx.Done():
			return Event{}, ctx.Err()
		case <-c.done:
			return Event{}, fmt.Errorf("connection closed while waiting for %s", method)
		}
	}
}

// Close ends the connection. done is closed by readLoop, never here: closing it
// twice panicked on the first end-to-end run (2026-11-27).
func (c *Conn) Close() error {
	c.once.Do(func() { _ = c.ws.Close() })
	return nil
}

// readLoop answers calls and hands events over.
func (c *Conn) readLoop() {
	defer close(c.done)
	for {
		data, err := c.ws.ReadMessage()
		if err != nil {
			c.mu.Lock()
			c.err = err
			c.mu.Unlock()
			return
		}
		var msg struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
			Session string `json:"sessionId"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.ID != 0 {
			c.mu.Lock()
			ch := c.wait[msg.ID]
			c.mu.Unlock()
			if ch == nil {
				continue
			}
			if msg.Error != nil {
				ch <- answer{err: fmt.Errorf("%s (cdp %d)", msg.Error.Message, msg.Error.Code)}
			} else {
				ch <- answer{result: msg.Result}
			}
			continue
		}
		if msg.Method == "" {
			continue
		}
		ev := Event{Method: msg.Method, Session: msg.Session, Params: msg.Params}
		select {
		case c.events <- ev:
		default:
			// Nobody is listening and the buffer is full: dropping is better
			// than blocking the reader, which would stall every call.
			select {
			case <-c.events:
			default:
			}
			select {
			case c.events <- ev:
			default:
			}
		}
	}
}
