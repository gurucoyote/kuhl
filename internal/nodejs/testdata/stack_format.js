// The text of .stack as V8 writes it: parsers of traces depend on the shape.
const path = require('path');
const shape = (e) => String(e.stack).split('\n').slice(0, 2)
  .map((l) => l.replace(__filename, path.basename(__filename)).replace(/:\d+\)?$/, ':COL')).join(' | ');
function make(C, m) { return new C(m); }
class Own extends Error { constructor(m) { super(m); this.name = 'Own'; } }
class Deep extends Own { get extra() { return 1; } }

console.log(shape(make(Error, 'a')));
console.log(shape(make(TypeError, 'b')));
console.log(shape(make(Error)));
console.log(shape(Error('called')).split(' | ')[0]);
for (const C of [Error, TypeError, RangeError, SyntaxError, ReferenceError, EvalError, URIError]) {
  const e = new C('m');
  console.log(C.name, C.length, e instanceof C, e instanceof Error, e.constructor === C, e.name, Object.keys(e).length,
    Object.getPrototypeOf(e) === C.prototype, Object.prototype.toString.call(e), Object.getPrototypeOf(C) === (C === Error ? Function.prototype : Error));
}
const d = new Deep('x');
console.log(d instanceof Deep, d instanceof Own, d instanceof Error, d.extra, d.name, String(d), d.constructor.name);
console.log(new Error('c', { cause: 5 }).cause, 'cause' in new Error('c'), new AggregateError([1], 'agg').errors.length);
function Old(m) { const e = Error.call(this, m); this.message = e.message; }
Old.prototype = Object.create(Error.prototype);
console.log(new Old('old') instanceof Error, new Old('old').message);
console.log(Reflect.construct(Error, ['r'], Own) instanceof Own);
const desc = Object.getOwnPropertyDescriptor(new Error('p'), 'stack');
console.log(desc.enumerable, desc.configurable);
const limit = Error.stackTraceLimit;
Error.stackTraceLimit = 1;
(function a() { (function b() { console.log(new Error('l').stack.split('\n').length); })(); })();
Error.stackTraceLimit = limit;
const prep = Error.prepareStackTrace;
Error.prepareStackTrace = (e, frames) => e.message + ':' + frames[0].getLineNumber();
const viaHook = new Error('hook').stack;
Error.prepareStackTrace = prep;
console.log(viaHook);
try { null.x; } catch (e) { console.log(e instanceof TypeError, e.constructor === TypeError); }
try { JSON.parse('{'); } catch (e) { console.log(e instanceof SyntaxError); }
