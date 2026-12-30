package cdp

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// openFake attaches to a CDP endpoint that answers every call. navigate gives
// the answer to Page.navigate and the number of load events that follow it.
func openFake(t *testing.T, navigate func(url string) (result string, loads int)) (*Page, context.Context) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, brw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		send := func(text string) {
			head := []byte{0x81, 126, 0, 0}
			binary.BigEndian.PutUint16(head[2:], uint16(len(text)))
			_, _ = conn.Write(append(head, text...))
		}
		at := "about:blank"
		for {
			// A client frame: opcode, masked length, mask, payload.
			head := make([]byte, 2)
			if _, err := io.ReadFull(brw, head); err != nil || head[0]&0x0F == 8 {
				return
			}
			n := int(head[1] & 0x7F)
			if n == 126 {
				ext := make([]byte, 2)
				if _, err := io.ReadFull(brw, ext); err != nil {
					return
				}
				n = int(binary.BigEndian.Uint16(ext))
			}
			data := make([]byte, 4+n)
			if _, err := io.ReadFull(brw, data); err != nil {
				return
			}
			for i := range data[4:] {
				data[4+i] ^= data[i%4]
			}
			var req struct {
				ID     int
				Method string
				Params struct{ URL, Expression string }
			}
			if json.Unmarshal(data[4:], &req) != nil {
				return
			}
			result, loads := "{}", 0
			switch req.Method {
			case "Target.createTarget":
				result = `{"targetId":"t"}`
			case "Target.attachToTarget":
				result = `{"sessionId":"s"}`
			case "Page.navigate":
				at = req.Params.URL
				result, loads = navigate(at)
			case "Runtime.evaluate":
				if strings.HasPrefix(req.Params.Expression, "[document.title") {
					result = fmt.Sprintf(`{"result":{"value":["title",%q]}}`, at)
				}
			}
			send(fmt.Sprintf(`{"id":%d,"result":%s}`, req.ID, result))
			for range loads {
				send(`{"method":"Page.loadEventFired","sessionId":"s"}`)
			}
		}
	}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	page, err := Open(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/", Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = page.Close() })
	return page, ctx
}

func setLoadWait(t *testing.T, d time.Duration) {
	old := loadWait
	loadWait = d
	t.Cleanup(func() { loadWait = old })
}

const loaded = `{"frameId":"f","loaderId":"l"}`

// The browser answers a fragment without a loader and fires no load.
func TestGotoFragmentDoesNotWait(t *testing.T) {
	setLoadWait(t, 5*time.Second)
	page, ctx := openFake(t, func(string) (string, int) { return `{"frameId":"f"}`, 0 })
	start := time.Now()
	if err := page.Goto(ctx, "https://fake.test/#part"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took >= loadWait {
		t.Errorf("waited %v for a load that cannot come", took)
	}
	if page.url != "https://fake.test/#part" {
		t.Errorf("url is %q", page.url)
	}
}

func TestGotoReportsTheBrowsersError(t *testing.T) {
	page, ctx := openFake(t, func(url string) (string, int) {
		if strings.Contains(url, "invalid") {
			return `{"frameId":"f","loaderId":"l","errorText":"net::ERR_NAME_NOT_RESOLVED"}`, 1
		}
		return loaded, 1
	})
	if err := page.Goto(ctx, "https://fake.test/"); err != nil {
		t.Fatal(err)
	}
	err := page.Goto(ctx, "https://nix.invalid/")
	if err == nil || !strings.Contains(err.Error(), "net::ERR_NAME_NOT_RESOLVED") {
		t.Fatalf("got %v", err)
	}
	if page.url != "https://fake.test/" {
		t.Errorf("url is %q after the failure", page.url)
	}
}

// A load event left over from the page before does not end the wait, and a page
// that never fires load is read all the same.
func TestGotoSlowPageIsReadAfterTheWait(t *testing.T) {
	page, ctx := openFake(t, func(url string) (string, int) {
		if strings.HasSuffix(url, "/slow") {
			return loaded, 0
		}
		return loaded, 2
	})
	if err := page.Goto(ctx, "https://fake.test/"); err != nil {
		t.Fatal(err)
	}
	setLoadWait(t, 300*time.Millisecond)
	start := time.Now()
	if err := page.Goto(ctx, "https://fake.test/slow"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < loadWait {
		t.Errorf("read after %v, before the wait was over", took)
	}
	if page.url != "https://fake.test/slow" {
		t.Errorf("url is %q", page.url)
	}
}
