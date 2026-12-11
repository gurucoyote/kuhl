package kuhl

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBrunoEmbedded: the entry for embedding hosts runs the collection even with a
// file named "run" in the working directory, and --output keeps console.log out
// of the JSON report (it goes to the process's stdout).
func TestBrunoEmbedded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	coll := filepath.Join(dir, "coll")
	os.Mkdir(coll, 0o755)
	os.WriteFile(filepath.Join(coll, "bruno.json"), []byte(`{"version":"1","name":"c","type":"collection"}`), 0o644)
	os.WriteFile(filepath.Join(coll, "ping.bru"), []byte(`meta {
  name: ping
  type: http
  seq: 1
}

get {
  url: {{base}}/ping
  body: none
  auth: none
}

script:post-response {
  console.log("vom Skript");
}

assert {
  res.status: eq 200
  res.body.ok: eq true
}
`), 0o644)
	work := filepath.Join(dir, "work")
	os.Mkdir(work, 0o755)
	os.WriteFile(filepath.Join(work, "run"), []byte("not a collection"), 0o644)
	t.Chdir(work)

	stdout, _ := os.Create(filepath.Join(dir, "stdout"))
	stderr, _ := os.Create(filepath.Join(dir, "stderr"))
	report := filepath.Join(dir, "report.json")
	code := Bruno([]string{coll, "--env-var", "base=" + srv.URL, "--reporter", "json", "--output", report}, stdout, stderr, "bssd-installer bruno")
	stdout.Close()
	stderr.Close()
	out, _ := os.ReadFile(filepath.Join(dir, "stdout"))
	errOut, _ := os.ReadFile(filepath.Join(dir, "stderr"))
	if code != 0 {
		t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	raw, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var sum struct {
		Count  int `json:"requests_count"`
		Failed int `json:"failed"`
	}
	if err := json.Unmarshal(raw, &sum); err != nil {
		t.Fatalf("report is not pure JSON: %v\n%s", err, raw)
	}
	if sum.Count != 1 || sum.Failed != 0 {
		t.Fatalf("summary %+v", sum)
	}
	// console.log goes to the process's stdout (the script console), not into the report
	if strings.Contains(string(raw), "vom Skript") {
		t.Fatalf("console.log inside the report: %s", raw)
	}
}

// TestBrunoBadOutput: an unwritable report file is a bad invocation, not a green run.
func TestBrunoBadOutput(t *testing.T) {
	devnull, _ := os.Open(os.DevNull)
	defer devnull.Close()
	if code := Bruno([]string{t.TempDir(), "--output", filepath.Join(t.TempDir(), "no", "such", "dir", "r.json")}, devnull, devnull, ""); code != 9 {
		t.Fatalf("exit %d, want 9", code)
	}
}

// TestBrunoHelpNamesTheHost: the help of an embedding host carries its own command,
// not "kuhl run".
func TestBrunoHelpNamesTheHost(t *testing.T) {
	dir := t.TempDir()
	out, _ := os.Create(filepath.Join(dir, "out"))
	if code := Bruno([]string{"--help"}, out, out, "bssd-installer bruno"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	out.Close()
	help, _ := os.ReadFile(filepath.Join(dir, "out"))
	if !strings.HasPrefix(string(help), "usage: bssd-installer bruno <collection-dir>") || strings.Contains(string(help), "kuhl") {
		t.Fatalf("help: %s", help)
	}
}
