// Function and its async and generator siblings: the constructors a function
// names are the global ones, and their bodies may import().
const AsyncFunction = (async () => {}).constructor;
const GeneratorFunction = (function* () {}).constructor;
console.log((function () {}).constructor === Function, Function.prototype.constructor === Function, (() => 1) instanceof Function);
console.log(Function.name, Function.length, String(Function));
console.log(JSON.stringify(Object.getOwnPropertyDescriptor(Function.prototype, 'constructor')), Object.keys(globalThis).includes('Function'));
class Sub extends Function {
  constructor() { super('return 7'); }
  extra() { return 1; }
}
const sub = new Sub();
console.log(sub(), sub instanceof Sub, sub.extra());
console.log(new Function('a', 'b = 2', 'return a + b')(1), Function('return this')() === globalThis, typeof new Function()());
console.log(String(new Function('a', 'return a')).replace(/\s+/g, ' '));
console.log(AsyncFunction.name, Object.getPrototypeOf(AsyncFunction) === Function, [...new GeneratorFunction('a', 'yield a')(3)].join());
try { new Function('return )'); } catch (e) { console.log(e.name, e instanceof SyntaxError); }
console.log(Object.keys(globalThis).filter((k) => /kuhl/i.test(k)).length);
(async () => {
  console.log((await new Function('s', 'return import(s)')('node:path')).sep.length);
  console.log((await AsyncFunction('return (await import("node:path")).sep')()).length);
})();
