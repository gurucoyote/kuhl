// class X extends URLSearchParams must keep X.prototype on the instance.
// SvelteKit's fetch polyfill defines Headers extends URLSearchParams and wraps
// the instance in a Proxy that calls URLSearchParams.prototype.get.call(target).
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
      },
    });
  }
}
var h = new Headers([["content-type", "text/html"]]);
console.log("headers", h.get("Content-Type"), h instanceof URLSearchParams);
