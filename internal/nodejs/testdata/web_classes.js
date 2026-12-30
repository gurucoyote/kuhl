// Classes to inherit from keep their methods, and toString names them.
const make = {
  URL: (C) => new C('http://a/b'), URLSearchParams: (C) => new C('a=1'), TextEncoder: (C) => new C(), TextDecoder: (C) => new C(),
  Headers: (C) => new C(), Response: (C) => new C('x'), AbortController: (C) => new C(), Event: (C) => new C('x'),
  EventTarget: (C) => new C(), Blob: (C) => new C(['a']), File: (C) => new C(['a'], 'n'), FormData: (C) => new C(),
};
for (const name of Object.keys(make)) {
  const Sub = class extends globalThis[name] { extra() { return 1; } };
  const o = make[name](Sub);
  console.log(name, o.extra(), o instanceof globalThis[name], Object.prototype.toString.call(o), Object.keys(globalThis[name].prototype).includes('Symbol(Symbol.toStringTag)'));
}
console.log(Object.prototype.toString.call(new AbortController().signal), String(new URL('http://a/b')), String(new URLSearchParams('a=1')));
class Agent extends require('http').Agent { extra() { return 1; } }
console.log(new Agent().extra(), new Agent() instanceof require('http').Agent, require('http').globalAgent instanceof require('http').Agent);
console.log(require('util').TextDecoder === TextDecoder, require('util').TextEncoder === TextEncoder);
