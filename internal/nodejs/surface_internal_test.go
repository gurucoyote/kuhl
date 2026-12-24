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
	// documented: every name node answers, without the prefix; prefixOnly:
	// the ones it answers only as node:<name>.
	documented, prefixOnly := map[string]bool{}, map[string]bool{}
	for _, name := range snap.Modules {
		if strings.HasPrefix(name, "_") {
			continue
		}
		bare, prefixed := strings.CutPrefix(name, "node:")
		documented[bare] = true
		if prefixed {
			prefixOnly[bare] = true
		}
	}

	// A name we answer but Node does not document is a claim we cannot keep:
	// a package would take a code path that never exists in node. Only kuhl's
	// own modules (kuhlModules) may live outside node's list, and node's
	// builtin answers must not name them.
	var invented []string
	for name := range coreModules {
		if documented[name] != !kuhlModules[name] {
			invented = append(invented, name)
		}
	}
	sort.Strings(invented)
	if len(invented) > 0 {
		t.Errorf("answered although node %s has no such module (or a node name marked as kuhl's own): %s", snap.Node, strings.Join(invented, ", "))
	}

	// A prefix-only name must be refused bare, and every name refused bare
	// must be prefix-only in node.
	for name := range documented {
		if _, bareOK := builtinName(name); coreModules[name] && bareOK == prefixOnly[name] {
			t.Errorf("bare require(%q): kuhl answers %v, node %v", name, bareOK, !prefixOnly[name])
		}
	}
	for name := range nodeOnlyModules {
		if !prefixOnly[name] {
			t.Errorf("nodeOnlyModules names %q, which node %s answers bare", name, snap.Node)
		}
	}
	for name := range kuhlModules {
		if isNodeBuiltin(name) || isNodeBuiltin("node:"+name) {
			t.Errorf("kuhl's own module %q passes for a node builtin", name)
		}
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
