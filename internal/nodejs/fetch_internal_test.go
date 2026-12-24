package nodejs

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDoFetchRejectsBodyOverLimit(t *testing.T) {
	old := fetchMaxBody
	fetchMaxBody = 1024
	defer func() { fetchMaxBody = old }()

	bodyPayload := strings.Repeat("x", int(fetchMaxBody))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, bodyPayload)
		if r.URL.Path == "/over" {
			_, _ = io.WriteString(w, "x")
		}
	}))
	defer srv.Close()

	// Exactly at the limit must succeed.
	res, err := doFetch(srv.URL+"/exact", "GET", nil, nil, "", 0)
	if err != nil {
		t.Fatalf("exact limit: unexpected error: %v", err)
	}
	got, _ := res["body"].([]byte)
	if len(got) != int(fetchMaxBody) {
		t.Fatalf("exact limit: got %d bytes, want %d", len(got), fetchMaxBody)
	}

	// One byte over the limit must be rejected, never truncated silently.
	res, err = doFetch(srv.URL+"/over", "GET", nil, nil, "", 0)
	if err == nil {
		t.Fatalf("over limit: expected error, got %d bytes", len(res["body"].([]byte)))
	}
	if res != nil {
		t.Fatalf("over limit: expected nil result, got %v", res)
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("over limit: error %q does not name the size limit", err)
	}
}

func TestDoFetchReusesConnections(t *testing.T) {
	var newConns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	srv.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	for i := 0; i < 2; i++ {
		if _, err := doFetch(srv.URL, "GET", nil, nil, "", 0); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if got := newConns.Load(); got != 1 {
		t.Fatalf("expected 1 TCP connection reused across two fetches, got %d", got)
	}
	// The pool that kept it is fetchTransport's: emptying it forces a new
	// connection. Any other transport (http.DefaultTransport, one per call)
	// would not notice.
	fetchTransport.CloseIdleConnections()
	if _, err := doFetch(srv.URL, "GET", nil, nil, "", 0); err != nil {
		t.Fatal(err)
	}
	if got := newConns.Load(); got != 2 {
		t.Fatalf("after emptying fetchTransport's pool: %d connections, want 2", got)
	}
}
