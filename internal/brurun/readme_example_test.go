package brurun

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestReadmeExampleCollection keeps the README example honest: examples/knoten-api
// is what the section shows, and it has to run green.
func TestReadmeExampleCollection(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"greeting":"hallo"}`))
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.Header.Get("Authorization"), "Bearer knoten-42"; got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("content-type", "application/json")
		w.Header().Set("x-served-by", "testserver")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":  body["name"],
			"page":  body["page"],
			"trace": r.Header.Get("x-trace"),
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	var out, errOut bytes.Buffer
	sum, err := Run(Options{
		Dir:     "../../examples/knoten-api",
		Env:     "Local",
		EnvVars: map[string]string{"host": srv.URL},
		Out:     &out,
		ErrOut:  &errOut,
	})
	if err != nil {
		t.Fatalf("run: %v (stderr %q)", err, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"pass  200 und JSON", "pass  sagt hallo", "pass  echo kommt zurueck", "2 requests, 3 tests, 0 failed"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if len(sum.Requests) != 2 || sum.Failed != 0 {
		t.Fatalf("summary: %+v", sum)
	}
	// console.log from a script goes to the script's own stdout, which is not this
	// buffer; the report above is what the run produces here.
}
