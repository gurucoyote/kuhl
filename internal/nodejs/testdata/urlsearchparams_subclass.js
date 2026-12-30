// class X extends URLSearchParams keeps X.prototype; a Proxy around the
// instance still passes the brand check when it forwards the target
// (SvelteKit's fetch polyfill Headers extends URLSearchParams).
"use strict";
class Sub extends URLSearchParams {}
var sub = new Sub("a=1&b=2");
console.log("sub", sub instanceof Sub, Object.getPrototypeOf(sub) === Sub.prototype, sub.get("a"));
class Headers extends URLSearchParams {
  constructor(init) {
    super(init);
    return new Proxy(this, {
      get(target, prop, receiver) {
        if (prop === "get") {
          return function (name) {
            return URLSearchParams.prototype.get.call(target, String(name).toLowerCase());
          };
        }
        return Reflect.get(target, prop, receiver);
      }
    });
  }
}
var h = new Headers([["content-type", "text/html"]]);
console.log("headers", h.get("Content-Type"), h instanceof URLSearchParams);
