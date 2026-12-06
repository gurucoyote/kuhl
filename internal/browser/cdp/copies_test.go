// Copies between repositories are checked, not remembered: a transport file
// that drifted from the other repository's copy is a bug that shows up months
// later, when the two clients behave differently on the same browser.
package cdp

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestCopiesAreMarked(t *testing.T) {
	f, err := os.Open("COPIES.txt")
	if err != nil {
		t.Fatalf("COPIES.txt is missing: %v", err)
	}
	defer f.Close()

	seen := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "sha256") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("bad line in COPIES.txt: %q", line)
		}
		want, name := fields[2], fields[1]
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("reading %s: %v", name, err)
		}
		sum := sha256.Sum256(b)
		got := hex.EncodeToString(sum[:])
		if got != want {
			t.Fatalf("%s does not match COPIES.txt:\n got %s\nwant %s\n"+
				"copy it to the other repository with scripts/cdp-sync.sh and let it rewrite this file",
				name, got, want)
		}
		seen++
	}
	if seen == 0 {
		t.Fatal("COPIES.txt lists no files")
	}
}
