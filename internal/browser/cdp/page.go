// Package cdp speaks the Chrome DevTools Protocol to a browser that is already
// running (started with --remote-debugging-port) or to one kuhl attached to.
//
// The transport and the protocol layer (ws.go, client.go) come from
// suntoad/internal/render/cdp; the page layer here is the kuhl shape: selectors
// and JSON values instead of terminal lines, so nothing in this package knows
// about rendering.
//
// Nothing here starts a process. A script asks for a browser; the browser has
// to be there. That is the policy kuhl follows: no child_process, also not in
// Go behind the script's back. chen's multi engine knowledge (Firefox over
// Juggler, WebKit over the inspector pipe) applies to the endpoint, not to this
// code: one endpoint, one protocol.
package cdp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Options are the page settings that matter for a script.
type Options struct {
	// Width and Height are the viewport in CSS pixels; zero means 1280x900.
	Width  int
	Height int
}

func (o Options) viewport() (int, int) {
	w, h := o.Width, o.Height
	if w <= 0 {
		w = 1280
	}
	if h <= 0 {
		h = 900
	}
	return w, h
}

// Page is one attached tab.
type Page struct {
	conn    *Conn
	session string
	target  string
	url     string
	title   string
	browser string
}

// Attach connects to an endpoint and attaches to a tab. targetID may be empty,
// in which case the first page target is taken; that is the "attach to what is
// already open" case.
func Attach(ctx context.Context, endpoint, targetID string, opts Options) (*Page, error) {
	conn, err := Dial(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	p := &Page{conn: conn}
	if err := p.prepare(ctx, targetID, opts); err != nil {
		conn.Close()
		return nil, err
	}
	return p, nil
}

// Open attaches like Attach but first creates a new tab, so a script does not
// disturb what a person has open.
func Open(ctx context.Context, endpoint string, opts Options) (*Page, error) {
	conn, err := Dial(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	p := &Page{conn: conn}
	raw, err := conn.Call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("could not open a tab: %w", err)
	}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		conn.Close()
		return nil, err
	}
	if err := p.prepare(ctx, created.TargetID, opts); err != nil {
		conn.Close()
		return nil, err
	}
	return p, nil
}

// prepare attaches to the target, enables the domains the page layer uses and
// sets the viewport.
func (p *Page) prepare(ctx context.Context, targetID string, opts Options) error {
	if targetID == "" {
		id, err := p.firstPageTarget(ctx)
		if err != nil {
			return err
		}
		targetID = id
	}
	raw, err := p.conn.Call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": targetID, "flatten": true})
	if err != nil {
		return fmt.Errorf("could not attach to the tab: %w", err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &attached); err != nil {
		return err
	}
	p.target, p.session = targetID, attached.SessionID

	w, h := opts.viewport()
	for _, step := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil},
		{"Runtime.enable", map[string]any{}},
		{"Emulation.setDeviceMetricsOverride", map[string]any{
			"width": w, "height": h, "deviceScaleFactor": 1, "mobile": false,
		}},
	} {
		if _, err := p.conn.Call(ctx, p.session, step.method, step.params); err != nil {
			// Not every engine has every method; a missing one is not fatal as
			// long as navigate and evaluate work.
			continue
		}
	}
	if info, err := p.browserName(ctx); err == nil {
		p.browser = info
	}
	return nil
}

// firstPageTarget picks the tab a person would consider "the open page".
func (p *Page) firstPageTarget(ctx context.Context) (string, error) {
	raw, err := p.conn.Call(ctx, "", "Target.getTargets", map[string]any{})
	if err != nil {
		return "", fmt.Errorf("could not list tabs: %w", err)
	}
	var res struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfos"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	for _, t := range res.TargetInfos {
		if t.Type == "page" {
			return t.TargetID, nil
		}
	}
	return "", fmt.Errorf("the browser has no page open")
}

// browserName asks the endpoint what it is; not every engine answers.
func (p *Page) browserName(ctx context.Context) (string, error) {
	raw, err := p.conn.Call(ctx, "", "Browser.getVersion", map[string]any{})
	if err != nil {
		return "", err
	}
	var v struct {
		Product string `json:"product"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.Product, nil
}

// loadWait is how long a page may take to fire load before it is read as it is.
var loadWait = 25 * time.Second

// Goto loads a page and waits for its load. A redirect chain is not settled
// when Page.navigate returns, so the wait is part of the call.
func (p *Page) Goto(ctx context.Context, target string) error {
	// A load event of the page before must not count for this one.
	for stale := true; stale; {
		select {
		case <-p.conn.Events():
		default:
			stale = false
		}
	}
	raw, err := p.conn.Call(ctx, p.session, "Page.navigate", map[string]any{"url": target})
	if err != nil {
		return fmt.Errorf("could not load %s: %w", target, err)
	}
	var nav struct {
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if err := json.Unmarshal(raw, &nav); err != nil {
		return err
	}
	if nav.ErrorText != "" {
		return fmt.Errorf("could not load %s: %s", target, nav.ErrorText)
	}
	// Without a loader the browser only moved to a fragment of the same page,
	// and there is no load to wait for.
	if nav.LoaderID != "" {
		wait, cancel := context.WithTimeout(ctx, loadWait)
		_, err := p.conn.WaitEvent(wait, "Page.loadEventFired", p.session)
		timedOut := wait.Err() != nil && ctx.Err() == nil
		cancel()
		// A page that never fires load (a script or a picture that holds it)
		// can still be read.
		if err != nil && !timedOut {
			return fmt.Errorf("%s did not finish loading: %w", target, err)
		}
	}
	// Script-built pages are still mutating right after load; a short quiet
	// window makes the first read the settled page instead of half of it.
	read, cancel := context.WithTimeout(ctx, loadWait)
	defer cancel()
	p.settle(read)
	p.readTitleAndURL(read)
	return nil
}

// settle waits, best effort, until the document stops changing.
func (p *Page) settle(ctx context.Context) {
	_, _ = p.conn.Call(ctx, p.session, "Runtime.evaluate", map[string]any{
		"expression":    settleScript,
		"awaitPromise":  true,
		"returnByValue": true,
	})
}

func (p *Page) readTitleAndURL(ctx context.Context) {
	if raw, err := p.conn.Call(ctx, p.session, "Runtime.evaluate", map[string]any{
		"expression":    "[document.title, location.href]",
		"returnByValue": true,
	}); err == nil {
		var res struct {
			Result struct {
				Value []string `json:"value"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &res) == nil && len(res.Result.Value) == 2 {
			p.title, p.url = res.Result.Value[0], res.Result.Value[1]
		}
	}
}

// Eval runs an expression in the page and returns its value as JSON. An
// exception in the page is an error here, never a silent undefined.
func (p *Page) Eval(ctx context.Context, expr string) (json.RawMessage, error) {
	raw, err := p.conn.Call(ctx, p.session, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  true,
	})
	if err != nil {
		return nil, err
	}
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception struct {
			Text        string `json:"text"`
			Description string `json:"description"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	if res.Exception.Text != "" {
		msg := res.Exception.Description
		if msg == "" {
			msg = res.Exception.Text
		}
		return nil, fmt.Errorf("the page threw: %s", msg)
	}
	return res.Result.Value, nil
}

// EvalInto is Eval with the value decoded into a Go variable.
func (p *Page) EvalInto(ctx context.Context, expr string, dst any) error {
	raw, err := p.Eval(ctx, expr)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// Text is what a reader would get: the rendered text of the body.
func (p *Page) Text(ctx context.Context) (string, error) {
	var s string
	if err := p.EvalInto(ctx, "document.body ? document.body.innerText : ''", &s); err != nil {
		return "", err
	}
	return s, nil
}

// HTML is the live DOM after scripts ran, not the bytes the server sent.
func (p *Page) HTML(ctx context.Context) (string, error) {
	expr := `(() => {
  const dt = document.doctype ? new XMLSerializer().serializeToString(document.doctype) : '';
  const html = document.documentElement ? document.documentElement.outerHTML : '';
  return (dt ? dt + '\n' : '') + html;
})()`
	var s string
	if err := p.EvalInto(ctx, expr, &s); err != nil {
		return "", err
	}
	return s, nil
}

// AXNode is one entry of the accessibility tree, reduced to what a script can
// act on.
type AXNode struct {
	Role  string `json:"role"`
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
}

// AX is the accessibility tree, flattened: the same view a screenreader has.
func (p *Page) AX(ctx context.Context) ([]AXNode, error) {
	raw, err := p.conn.Call(ctx, p.session, "Accessibility.getFullAXTree", map[string]any{})
	if err != nil {
		return nil, fmt.Errorf("no accessibility tree: %w", err)
	}
	var tree struct {
		Nodes []struct {
			Role  struct{ Value string } `json:"role"`
			Name  struct{ Value string } `json:"name"`
			Value struct{ Value string } `json:"value"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	out := make([]AXNode, 0, len(tree.Nodes))
	for _, n := range tree.Nodes {
		if n.Role.Value == "" || n.Role.Value == "generic" || n.Role.Value == "none" {
			continue
		}
		if n.Name.Value == "" && n.Value.Value == "" {
			continue
		}
		out = append(out, AXNode{Role: n.Role.Value, Name: n.Name.Value, Value: n.Value.Value})
	}
	return out, nil
}

// Click acts on the first element that matches the selector.
func (p *Page) Click(ctx context.Context, selector string) error {
	expr := `(() => {
  const e = document.querySelector(` + jsString(selector) + `);
  if (!e) return 'missing';
  e.scrollIntoView({block: 'center'});
  e.click();
  return 'clicked';
})()`
	var result string
	if err := p.EvalInto(ctx, expr, &result); err != nil {
		return err
	}
	if result != "clicked" {
		return fmt.Errorf("nothing matches %s", selector)
	}
	// A click may load a page; wait for that, but not long: a click that only
	// changes the page in place fires no load.
	wait, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	_, _ = p.conn.WaitEvent(wait, "Page.loadEventFired", p.session)
	p.settle(wait)
	return nil
}

// Fill writes text into a field and tells the page about it, so frameworks see
// the change the same way they see typing.
func (p *Page) Fill(ctx context.Context, selector string, text string) error {
	expr := `(() => {
  const e = document.querySelector(` + jsString(selector) + `);
  if (!e) return 'missing';
  const proto = Object.getPrototypeOf(e);
  const setter = Object.getOwnPropertyDescriptor(proto, 'value');
  if (setter && setter.set) setter.set.call(e, ` + jsString(text) + `);
  else e.value = ` + jsString(text) + `;
  e.dispatchEvent(new Event('input', {bubbles: true}));
  e.dispatchEvent(new Event('change', {bubbles: true}));
  return 'filled';
})()`
	var result string
	if err := p.EvalInto(ctx, expr, &result); err != nil {
		return err
	}
	if result != "filled" {
		return fmt.Errorf("nothing matches %s", selector)
	}
	return nil
}

// Screenshot writes a PNG of the viewport to path.
func (p *Page) Screenshot(ctx context.Context, path string) error {
	raw, err := p.conn.Call(ctx, p.session, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return err
	}
	bin, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, bin, 0o644)
}

// Title is the document title from the last navigation.
func (p *Page) Title() string { return p.title }

// URL is the address the page ended up at.
func (p *Page) URL() string { return p.url }

// Browser is what the endpoint called itself.
func (p *Page) Browser() string { return p.browser }

// Close closes the connection. The tab stays: a script attached to a running
// browser must not close what a person was looking at.
func (p *Page) Close() error { return p.conn.Close() }

// jsString quotes a Go string as a JavaScript literal.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// settleScript resolves once the document has been quiet for a moment, with a
// ceiling so a page that never calms down still gets read.
const settleScript = `new Promise((resolve) => {
  const started = Date.now();
  let quiet = null;
  const finish = () => resolve(Date.now() - started);
  const obs = new MutationObserver(() => {
    clearTimeout(quiet);
    if (Date.now() - started > 2000) { obs.disconnect(); finish(); return; }
    quiet = setTimeout(() => { obs.disconnect(); finish(); }, 150);
  });
  obs.observe(document.documentElement || document, {subtree: true, childList: true, attributes: true, characterData: true});
  quiet = setTimeout(() => { obs.disconnect(); finish(); }, 150);
  ` + `setTimeout(() => { obs.disconnect(); finish(); }, 2000);
})`
