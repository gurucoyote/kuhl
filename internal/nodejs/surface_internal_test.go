package nodejs

// The surface test: what the target Node line documents, against what this
// runtime answers. It is not a wish list - the snapshot is node's own list of
// builtin module names, so a name we answer that Node does not would be a lie a
// package can stumble over, and the gaps are the work that is left.

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// ownModules are answered by this runtime although Node has no such module:
// only the packages named here may claim a name outside Node's list.
var ownModules = map[string]bool{
	"chai": true, "form-data": true, "goutil": true, "eventloop": true, "browser": true,
	"websocket": true,
}

func TestModuleSurfaceAgainstNode(t *testing.T) {
	raw, err := os.ReadFile("testdata/node26-modules.json")
	if err != nil {
		t.Fatalf("snapshot missing: %v", err)
	}
	var snap struct {
		Node    string   `json:"node"`
		Modules []string `json:"modules"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("snapshot unreadable: %v", err)
	}
	documented := map[string]bool{}
	for _, name := range snap.Modules {
		if strings.HasPrefix(name, "_") {
			continue
		}
		documented[strings.TrimPrefix(name, "node:")] = true
	}

	// A name we answer but Node does not document is a claim we cannot keep:
	// a package would take a code path that never exists in node.
	var invented []string
	for name := range coreModules {
		if documented[name] || ownModules[name] || strings.Contains(name, "/") && documented[strings.SplitN(name, "/", 2)[0]] {
			continue
		}
		invented = append(invented, name)
	}
	sort.Strings(invented)
	if len(invented) > 0 {
		t.Errorf("answered although node %s has no such module: %s", snap.Node, strings.Join(invented, ", "))
	}

	// The gaps are a report, not a failure: no run turns red because a package
	// we do not serve yet is missing.
	var gaps []string
	for name := range documented {
		if coreModules[name] {
			continue
		}
		gaps = append(gaps, name)
	}
	sort.Strings(gaps)
	t.Logf("node %s documents %d core modules, this runtime answers %d; missing %d: %s",
		snap.Node, len(documented), len(coreModules), len(gaps), strings.Join(gaps, " "))
}
