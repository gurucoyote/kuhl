package cdp

import (
	"bufio"
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

// zeroFrames yields unmasked non-final frames of size bytes each, forever: a
// first text frame, then continuation frames.
type zeroFrames struct {
	size, left int
	head       []byte
	first      bool
}

func (z *zeroFrames) Read(p []byte) (int, error) {
	if len(z.head) == 0 && z.left == 0 {
		op := byte(0x0)
		if z.first {
			op, z.first = 0x1, false
		}
		z.head = []byte{op, 127, 0, 0, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint64(z.head[2:], uint64(z.size))
		z.left = z.size
	}
	if len(z.head) > 0 {
		n := copy(p, z.head)
		z.head = z.head[n:]
		return n, nil
	}
	n := min(len(p), z.left)
	clear(p[:n])
	z.left -= n
	return n, nil
}

// TestReadMessageCapsFragments: every frame is within the cap, but the
// continuation frames add up past it; that must be an error, not a buffer
// that grows as long as the peer keeps sending.
func TestReadMessageCapsFragments(t *testing.T) {
	src := &zeroFrames{size: 8 << 20, first: true}
	c := &wsConn{br: bufio.NewReader(io.LimitReader(src, 128<<20))}
	_, err := c.ReadMessage()
	if err == nil || !strings.Contains(err.Error(), "message over") {
		t.Fatalf("want the message cap, got %v", err)
	}
}
