// Package url is a copy of github.com/dop251/goja_nodejs/url at
// v0.0.0-20261204204235-85041cb04762 (MIT, see LICENSE), carried in kuhl to fix
// it in place. Changes against upstream, each marked "kuhl:" in the code:
//
//   - an IPv6 literal keeps its brackets wherever Host is rebuilt (default port
//     cleared, port set, punycode) and in the hostname getter; the setter
//     accepts a bracketed literal
//   - origin keeps a non-default port, and is "null" for non-special schemes
//   - new URL(relative, base) resolves the reference before cleaning its path,
//     so "../package.json" against a file URL keeps the base directory;
//     an empty reference drops the base's fragment, and one
//     with a host gets the port and host checks of a full URL; a port above 65535 is invalid
//   - nodeURL is no fmt.Stringer, so toString.call(url) is "[object URL]"
//   - testdata requires the copied assert.js beside it; TestGetters expects
//     node's origin (with port), not upstream's
//
// Drop the copy once upstream has the same fixes: import goja_nodejs/url again
// and run the url_ipv6.js comparison against node.
package url
