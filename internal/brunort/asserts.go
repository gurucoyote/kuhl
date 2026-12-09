package brunort

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gurucoyote/kuhl/internal/bru"
)

// An assert block is Bruno's declarative form of the same thing test() does:
// one line per check, "path: operator operand". It is read here as JavaScript
// and handed to the same expect, so there is one truth about what a failed
// check looks like.
//
// Bruno's own asserts.bru is the reference: it types the operand (123 is a
// number, '123' a string, undefined the missing path) and uses a JS expression
// as the path (res.body.numberBig.toString()).

// RunAsserts evaluates an assert block and returns one result per line.
func (c *Context) RunAsserts(block bru.Block, where string) ([]Result, error) {
	if len(block.Entries) == 0 {
		return nil, nil
	}
	var src strings.Builder
	for _, e := range block.Entries {
		op, operand := splitOperator(e.Value)
		if op == "" {
			return nil, fmt.Errorf("%s:%d: assert needs an operator, got %q", where, e.Line, e.Value)
		}
		expr, err := assertExpression(op, operand)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %s: %w", where, e.Line, e.Key, err)
		}
		lhs, err := assertPath(e.Key)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", where, e.Line, err)
		}
		fmt.Fprintf(&src, "test(%q, function () { expect(%s).to.%s; });\n",
			fmt.Sprintf("%s %s %s", e.Key, op, operand), lhs, expr)
	}
	return c.RunTests(src.String(), where+" assert")
}

// splitOperator takes "eq 'foo'" apart into the operator and the operand. The
// operand keeps its quotes and its spaces; only the first word is the operator.
func splitOperator(v string) (op, operand string) {
	v = strings.TrimSpace(v)
	i := strings.IndexAny(v, " \t")
	if i < 0 {
		return v, ""
	}
	return v[:i], strings.TrimSpace(v[i+1:])
}

// assertPath turns the left side into JavaScript. Only res.body needs work: on
// the script side the parsed body is a function, because Bruno's API has
// res.body as a value and res.getBody() as the call.
func assertPath(key string) (string, error) {
	key = strings.TrimSpace(key)
	switch {
	case key == "":
		return "", fmt.Errorf("assert without a path")
	case key == "res.body":
		return "res.getBody()", nil
	case strings.HasPrefix(key, "res.body."):
		return "res.getBody()." + strings.TrimPrefix(key, "res.body."), nil
	}
	return key, nil
}

// assertExpression builds the Chai chain for one operator. An operator that is
// not here is an error: a check that is silently dropped is worse than a check
// that fails to parse.
func assertExpression(op, operand string) (string, error) {
	// Unary operators come without an operand ("res.body.x: isString"), as Bruno writes them.
	switch op {
	case "isString":
		return `be.a("string")`, nil
	case "isNumber":
		return `be.a("number")`, nil
	case "isBoolean":
		return `be.a("boolean")`, nil
	case "isArray":
		return `be.an("array")`, nil
	case "isNull":
		return `equal(null)`, nil
	case "isTruthy":
		return `be.ok`, nil
	case "isEmpty":
		return `satisfy(function (v) { if (v === null || v === undefined) return false; return String(v).length === 0 || (typeof v === "object" && Object.keys(v).length === 0); }, "be empty")`, nil
	case "isJson":
		return `satisfy(function (v) { try { JSON.parse(typeof v === "string" ? v : JSON.stringify(v)); return true; } catch (e) { return false; } }, "be JSON")`, nil
	}
	lit, err := operandLiteral(operand)
	if err != nil {
		return "", err
	}
	switch op {
	case "eq":
		return "eql(" + lit + ")", nil
	case "neq":
		return "not.eql(" + lit + ")", nil
	case "gt":
		return "be.above(" + lit + ")", nil
	case "gte":
		return "be.at.least(" + lit + ")", nil
	case "lt":
		return "be.below(" + lit + ")", nil
	case "lte":
		return "be.at.most(" + lit + ")", nil
	case "contains":
		return "include(" + lit + ")", nil
	case "startsWith":
		return "satisfy(function (v) { return String(v).indexOf(" + lit + ") === 0; }, 'start with ' + " + lit + ")", nil
	case "endsWith":
		return "satisfy(function (v) { var s = String(v); var t = " + lit + "; return s.slice(s.length - t.length) === t; }, 'end with ' + " + lit + ")", nil
	case "matches":
		return "match(new RegExp(" + lit + "))", nil
	case "length":
		return "have.lengthOf(" + lit + ")", nil
	case "in":
		return "satisfy(function (v) { return " + lit + ".indexOf(v) !== -1; }, 'be one of ' + JSON.stringify(" + lit + "))", nil
	}
	return "", fmt.Errorf("assert operator %q is not supported", op)
}

// operandLiteral types the right side the way Bruno reads it: a number is a
// number, true/false/null/undefined are themselves, and everything else is a
// string whose quotes are syntax, not content.
func operandLiteral(v string) (string, error) {
	v = strings.TrimSpace(v)
	switch v {
	case "true", "false", "null":
		return v, nil
	case "undefined":
		return "undefined", nil
	case "":
		return "", fmt.Errorf("assert operator without an operand")
	}
	if !strings.HasPrefix(v, "0") || v == "0" {
		if _, err := strconv.ParseFloat(v, 64); err == nil {
			return v, nil
		}
	}
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
		return strconv.Quote(v[1 : len(v)-1]), nil
	}
	return strconv.Quote(v), nil
}
