package nodejs

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"

	"github.com/gurucoyote/kuhl/internal/browser/cdp"
)

// browser gives a script a page without giving it a process. The browser has to
// be running with --remote-debugging-port; kuhl attaches to it and speaks CDP
// over a socket. Nothing is spawned, so this is the same boundary child_process
// would break.
//
// The calls are synchronous like the rest of the shim: goto, text, eval and the
// rest return when the browser answered.
func init() {
	require.RegisterCoreModule("browser", func(rt *goja.Runtime, module *goja.Object) {
		exports := module.Get("exports").(*goja.Object)
		_ = exports.Set("attach", func(call goja.FunctionCall) goja.Value {
			return rt.ToValue(openPage(rt, call, true))
		})
		_ = exports.Set("open", func(call goja.FunctionCall) goja.Value {
			return rt.ToValue(openPage(rt, call, false))
		})
	})
}

const browserCallTimeout = 30 * time.Second

func openPage(rt *goja.Runtime, call goja.FunctionCall, attach bool) *goja.Object {
	endpoint := arg(call, 0).String()
	targetID := ""
	opts := cdp.Options{}
	if o := argObject(rt, arg(call, 1)); o != nil {
		if v := o.Get("target"); v != nil && !goja.IsUndefined(v) {
			targetID = v.String()
		}
		if v := o.Get("width"); v != nil && !goja.IsUndefined(v) {
			opts.Width = int(v.ToInteger())
		}
		if v := o.Get("height"); v != nil && !goja.IsUndefined(v) {
			opts.Height = int(v.ToInteger())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserCallTimeout)
	defer cancel()

	var (
		page *cdp.Page
		err  error
	)
	if attach {
		page, err = cdp.Attach(ctx, endpoint, targetID, opts)
	} else {
		page, err = cdp.Open(ctx, endpoint, opts)
	}
	if err != nil {
		panic(rt.NewTypeError(err.Error()))
	}
	return pageObject(rt, page)
}

func pageObject(rt *goja.Runtime, page *cdp.Page) *goja.Object {
	obj := rt.NewObject()
	action := func(fn func(fc goja.FunctionCall, ctx context.Context) error) func(goja.FunctionCall) goja.Value {
		return func(fc goja.FunctionCall) goja.Value {
			ctx, cancel := context.WithTimeout(context.Background(), browserCallTimeout)
			defer cancel()
			if err := fn(fc, ctx); err != nil {
				panic(rt.NewTypeError(err.Error()))
			}
			return goja.Undefined()
		}
	}
	value := func(fn func(fc goja.FunctionCall, ctx context.Context) (any, error)) func(goja.FunctionCall) goja.Value {
		return func(fc goja.FunctionCall) goja.Value {
			ctx, cancel := context.WithTimeout(context.Background(), browserCallTimeout)
			defer cancel()
			v, err := fn(fc, ctx)
			if err != nil {
				panic(rt.NewTypeError(err.Error()))
			}
			return rt.ToValue(v)
		}
	}

	_ = obj.Set("goto", action(func(fc goja.FunctionCall, ctx context.Context) error {
		return page.Goto(ctx, arg(fc, 0).String())
	}))
	_ = obj.Set("text", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		return page.Text(ctx)
	}))
	_ = obj.Set("html", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		return page.HTML(ctx)
	}))
	_ = obj.Set("eval", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		raw, err := page.Eval(ctx, arg(fc, 0).String())
		if err != nil {
			return nil, err
		}
		var out any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &out); err != nil {
				return string(raw), nil
			}
		}
		return out, nil
	}))
	_ = obj.Set("ax", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		nodes, err := page.AX(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(nodes))
		for _, n := range nodes {
			m := map[string]any{"role": n.Role, "name": n.Name}
			if n.Value != "" {
				m["value"] = n.Value
			}
			out = append(out, m)
		}
		return out, nil
	}))
	_ = obj.Set("click", action(func(fc goja.FunctionCall, ctx context.Context) error {
		return page.Click(ctx, arg(fc, 0).String())
	}))
	_ = obj.Set("fill", action(func(fc goja.FunctionCall, ctx context.Context) error {
		return page.Fill(ctx, arg(fc, 0).String(), arg(fc, 1).String())
	}))
	_ = obj.Set("screenshot", action(func(fc goja.FunctionCall, ctx context.Context) error {
		return page.Screenshot(ctx, arg(fc, 0).String())
	}))
	_ = obj.Set("close", action(func(fc goja.FunctionCall, ctx context.Context) error {
		return page.Close()
	}))
	_ = obj.Set("title", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		return page.Title(), nil
	}))
	_ = obj.Set("url", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		return page.URL(), nil
	}))
	_ = obj.Set("browser", value(func(fc goja.FunctionCall, ctx context.Context) (any, error) {
		return page.Browser(), nil
	}))
	return obj
}
