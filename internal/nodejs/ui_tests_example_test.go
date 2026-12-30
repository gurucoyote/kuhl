package nodejs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// copyUITests puts examples/ui-tests into a directory of its own, because a red
// run writes its report next to the runner, and adds the given test files.
func copyUITests(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../examples/ui-tests")); err != nil {
		t.Fatal(err)
	}
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestUITestsExampleSourceRules needs no browser: the shipped tests keep the
// rules, and a bad one is named line by line.
func TestUITestsExampleSourceRules(t *testing.T) {
	dir := copyUITests(t, map[string]string{"bad.js": `exports.run = async ({ page }) => {
  await page.locator('#a').first().click();
  await page.waitForTimeout(5); // allowed: shown to the reviewer
  // page.waitForTimeout(5) in a comment is fine, and so is '.first()' in a text
};
`})
	if r := run(t, dir, "run.js", "--check"); r.code != 0 || strings.Count(r.stdout, ": PASS\n") != 2 {
		t.Fatalf("shipped tests: exit %d, %q (stderr %q)", r.code, r.stdout, r.stderr)
	}
	r := run(t, dir, "run.js", "--check", "bad.js")
	want := `SOURCE bad.js: FAIL
  line 2: CSS or XPath selector; use getByRole, getByLabel or getByTestId
  line 2: selection by position; name the element
  no expect
  no counterCheck
`
	if r.code != 1 || r.stdout != want {
		t.Fatalf("bad test: exit %d, got %q, want %q (stderr %q)", r.code, r.stdout, want, r.stderr)
	}
}

// TestUITestsExample runs the example as its README says, against its own app
// and a real Chromium, and then tests that must not be accepted.
func TestUITestsExample(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm is not installed")
	}
	chromium := findChromium()
	if chromium == "" {
		t.Skip("no chromium binary (KUHL_CHROMIUM, chromium, google-chrome, chromium-browser)")
	}
	const goHome = `exports.run = async ({ page, expect }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Notes' }), 'heading').toBeVisible();
};
`
	dir := copyUITests(t, map[string]string{
		"package.json": `{"name":"probe","version":"1.0.0","private":true}`,
		"unnoticed.js": `exports.counterCheck = { sabotage: ({ page }) => page.route('**/api/notes', (r) => r.fulfill({ status: 500 })), message: 'heading' };` + "\n" + goHome,
		"reason.js":    `exports.counterCheck = { sabotage: ({ page }) => page.route('**/*', (r) => r.abort()), message: 'heading' };` + "\n" + goHome,
		"flaky.js": `let n = 0;
exports.run = async ({ page, expect }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: n++ ? 'Other' : 'Notes' }), 'heading').toBeVisible({ timeout: 300 });
};
`,
		"red.js": `exports.run = async ({ page, expect }) => {
  await page.goto('/');
  await page.evaluate(() => { document.body.innerHTML += '<label>PIN <input type="password" value="hunter2"></label>'; return fetch('/missing?token=hunter2'); });
  await expect(page.getByText('never there'), 'the missing text').toBeVisible({ timeout: 300 });
};
`,
		"foreign.js": `exports.run = async ({ page, explore }) => {
  await page.route('**/*', (r) => r.fulfill({ contentType: 'text/html', body: '<h1>private</h1>' }));
  await page.goto('https://app.example/');
  await explore();
};
`,
		"noarea.js": `exports.run = async ({ page, explore }) => {
  await page.setContent('<div role="combobox" aria-label="Kind" style="width:0;height:0"></div><button>Go</button>');
  await explore('controls');
};
`,
	})
	installed := ""
	for _, version := range []string{"1.65.2", "1.65.0"} {
		install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", "playwright@"+version)
		install.Dir = dir
		if install.Run() == nil {
			installed = version
			break
		}
	}
	if installed == "" {
		t.Skip("playwright 1.65 is not in the npm cache")
	}

	env := []string{
		"BASE_URL=" + startServerIn(t, nodeBin, dir, "app/server.js", "PORT=0"),
		"KUHL_CHROMIUM=" + chromium, "BROWSER=chromium", "CHANNEL=", "STATE=", "EXPLORE_ALLOWED=",
	}
	for _, c := range []struct {
		name string
		args []string
		code int
		want []string // regular expressions
	}{
		{"accept", []string{"--accept"}, 0, []string{
			`PASS Notes: add and delete: 3 times green, counter-check red as expected`,
			`PASS Notes: search: 3 times green, counter-check red as expected`}},
		{"explore", []string{"--explore=/"}, 0, []string{`- heading "Notes"`, `(?m)^- getByRole\('button', \{ name: 'Add note' \}\)$`}},
		{"no area", []string{"noarea.js"}, 0, []string{`(?m)^- getByRole\('combobox', \{ name: 'Kind' \}\) \(no area, use the keyboard\)$`}},
		{"unnoticed", []string{"--accept", "unnoticed.js"}, 1, []string{`counter-check stayed green`}},
		{"other reason", []string{"--accept", "reason.js"}, 1, []string{`counter-check red for another reason, expected "heading"`}},
		{"flaky", []string{"--repeat=2", "flaky.js"}, 1, []string{`FLAKY, red in 1 of 2 runs`}},
		{"red", []string{"red.js"}, 1, []string{`FAIL red.js: the missing text \|`}},
		{"foreign", []string{"foreign.js"}, 1, []string{`contents of https://app.example are not printed`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := runEnv(t, dir, env, append([]string{"--allow-process", chromium, "run.js"}, c.args...)...)
			if r.code != c.code {
				t.Fatalf("exit %d, want %d: %q (stderr %q)", r.code, c.code, r.stdout, r.stderr)
			}
			for _, want := range c.want {
				if !regexp.MustCompile(want).MatchString(r.stdout) {
					t.Errorf("missing %q in the output: %q (stderr %q)", want, r.stdout, r.stderr)
				}
			}
		})
	}

	report, err := os.ReadFile(filepath.Join(dir, "results", "red.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"the missing text", "/missing", `textbox "PIN": ***`} {
		if !strings.Contains(string(report), want) {
			t.Errorf("missing %q in the report: %s", want, report)
		}
	}
	if strings.Contains(string(report), "hunter2") {
		t.Errorf("the report shows a secret: %s", report)
	}
}
