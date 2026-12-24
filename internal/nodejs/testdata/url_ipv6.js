// IPv6 literals in WHATWG URL and the legacy parser: brackets stay in host,
// hostname and href, origin keeps a non-default port, file: has an opaque origin.
for (const s of ["ws://[::1]:8080/x", "http://[::1]/", "https://[2001:db8::1]:443/a?b=1", "http://user:pw@[fe80::1]:81/"]) {
  const u = new URL(s);
  console.log(JSON.stringify([u.href, u.host, u.hostname, u.port, u.origin, u.username, u.password]));
}
const u = new URL("http://[::1]:8080/"); u.hostname = "example.com"; console.log(u.href);
const v = new URL("http://example.com:81/"); v.hostname = "[::2]"; console.log(v.href, v.hostname);
console.log(require("url").parse("http://[::1]:8080/p").hostname);
console.log(new URL("http://a.example:81/x").origin, new URL("http://a.example:80/x").origin, new URL("file:///tmp/x").origin);
const w = new URL("http://[FE80::1]:8080/"); console.log(w.hostname, w.host, w.href);
