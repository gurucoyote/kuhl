package cdp

import (
	"bufio"
	"context"
	"net"
	"testing"
	"time"
)

// TestCallToAStuckPeerEnds: a browser that stops reading must not hold the
// caller longer than its context.
func TestCallToAStuckPeerEnds(t *testing.T) {
	client, server := net.Pipe() // nobody reads the other end
	defer server.Close()
	c := &Conn{
		ws:   &wsConn{conn: client, br: bufio.NewReader(client)},
		wait: map[int]chan answer{},
		done: make(chan struct{}),
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := c.Call(ctx, "", "X", nil)
		ended <- err
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the call reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call is still writing")
	}
}
