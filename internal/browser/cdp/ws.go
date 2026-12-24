// Copied between suntoad and kuhl; COPIES.txt and scripts/cdp-sync.sh hold the
// arrangement. Edit here only together with a push or pull: TestCopiesAreMarked
// compares the hash with the other repository's copy.
//
// Keep this file free of suntoad and of kuhl types so it stays copyable.

// Package cdp reads a page through the Chrome DevTools Protocol: it attaches to
// an already running browser (Obscura or Chrome), navigates, and turns the
// accessibility tree into lines of text.
//
// The transport is written here, not taken from a browser library: suntoad
// needs twelve protocol methods, not a browser automation API, and a dependency
// that big would have to be defended in AGENTS.md terms (suntoad-6ao.6).
package cdp

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// wsConn is one WebSocket connection, client side: text frames only, one
// message per write, fragments read until FIN.
// maxFrameBytes caps one frame and one joined message. The length comes off
// the wire: a hostile or broken peer must not be able to make this process
// allocate an arbitrary buffer.
const maxFrameBytes = 64 << 20

type wsConn struct {
	conn net.Conn
	// br keeps the handshake reader: the response and the first frames can
	// arrive in one TCP segment.
	br *bufio.Reader
	// wmu keeps a write and its deadline together.
	wmu sync.Mutex
}

// write sends one frame; a zero deadline means none.
func (c *wsConn) write(frame []byte, deadline time.Time) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.conn.SetWriteDeadline(deadline); err != nil {
		return err
	}
	n, err := c.conn.Write(frame)
	if err != nil && n > 0 {
		c.conn.Close() // after half a frame the peer can read nothing more
	}
	return err
}

// DialWS opens a WebSocket to wsURL (ws://host:port/path).
func DialWS(wsURL string, timeout time.Duration) (*wsConn, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, fmt.Errorf("bad websocket address %q: %w", wsURL, err)
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return nil, fmt.Errorf("websocket address %q is not ws://", wsURL)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.Dial("tcp", host)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "wss" {
		conn.Close()
		return nil, errors.New("wss is not supported (loopback only)")
	}
	if timeout > 0 {
		conn.SetDeadline(time.Now().Add(timeout))
	}
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		conn.Close()
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	path := u.RequestURI()
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + u.Host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !strings.Contains(status, "101") {
		conn.Close()
		return nil, fmt.Errorf("websocket upgrade refused: %s", strings.TrimSpace(status))
	}
	accept := ""
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if name, value, found := strings.Cut(line, ":"); found {
			if strings.EqualFold(strings.TrimSpace(name), "Sec-WebSocket-Accept") {
				accept = strings.TrimSpace(value)
			}
		}
	}
	if accept != "" && accept != acceptKey(key) {
		conn.Close()
		return nil, errors.New("websocket handshake: wrong Sec-WebSocket-Accept")
	}
	conn.SetDeadline(time.Time{})
	return &wsConn{conn: conn, br: br}, nil
}

// acceptKey is what the server must answer: base64(sha1(key + GUID)).
func acceptKey(key string) string {
	h := sha1.New()
	h.Write([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// WriteText sends one masked text frame. A peer that stops reading ends the
// write at the deadline; a zero deadline means none.
func (c *wsConn) WriteText(payload []byte, deadline time.Time) error {
	var head []byte
	head = append(head, 0x81) // FIN + text
	n := len(payload)
	switch {
	case n < 126:
		head = append(head, 0x80|byte(n))
	case n <= 0xFFFF:
		head = append(head, 0x80|126, byte(n>>8), byte(n))
	default:
		head = append(head, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		head = append(head, b[:]...)
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	head = append(head, mask[:]...)
	frame := make([]byte, 0, len(head)+n)
	frame = append(frame, head...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	return c.write(frame, deadline)
}

// ReadMessage reads one whole message: fragments are joined until FIN. Control
// frames (ping, close) are answered or reported here, so the caller only sees
// text.
func (c *wsConn) ReadMessage() ([]byte, error) {
	var msg []byte
	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch opcode {
		case 0x1, 0x0: // text, continuation
			// Each frame is capped in readFrame; the joined message is too, or a
			// peer could send endless continuation frames.
			if len(msg)+len(payload) > maxFrameBytes {
				return nil, fmt.Errorf("websocket message over %d bytes", maxFrameBytes)
			}
			msg = append(msg, payload...)
		case 0x8: // close
			c.closeFrame()
			return nil, io.EOF
		case 0x9: // ping
			if err := c.writeControl(0xA, payload); err != nil {
				return nil, err
			}
			continue
		case 0xA: // pong
			continue
		default:
			continue
		}
		if fin {
			return msg, nil
		}
	}
}

// readFrame reads one frame: fin, opcode, payload.
func (c *wsConn) readFrame() (bool, byte, []byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(c.br, head[:]); err != nil {
		return false, 0, nil, err
	}
	fin := head[0]&0x80 != 0
	opcode := head[0] & 0x0F
	masked := head[1]&0x80 != 0
	n := int(head[1] & 0x7F)
	switch n {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		n = int(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		n = int(binary.BigEndian.Uint64(ext[:]))
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	if n < 0 || n > maxFrameBytes {
		return false, 0, nil, fmt.Errorf("websocket frame of %d bytes is out of range", n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(c.br, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

func (c *wsConn) writeControl(opcode byte, payload []byte) error {
	var head []byte
	head = append(head, 0x80|opcode)
	n := len(payload)
	if n < 126 {
		head = append(head, 0x80|byte(n))
	} else {
		head = append(head, 0x80|126, byte(n>>8), byte(n))
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return err
	}
	head = append(head, mask[:]...)
	frame := append([]byte{}, head...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	return c.write(frame, time.Time{})
}

func (c *wsConn) closeFrame() {
	_ = c.writeControl(0x8, []byte{0x03, 0xE8})
}

// Close closes the connection.
func (c *wsConn) Close() error { return c.conn.Close() }
