// WebAssembly.Global: constructed ones and those an instance exports.
const show = (label, f) => {
  try { console.log(label, f()); } catch (e) { console.log(label, e.name); }
};
const n = new WebAssembly.Global({ value: 'i32', mutable: true }, 41);
n.value++;
show('mutable', () => [n.value, n.valueOf(), n instanceof WebAssembly.Global, Object.prototype.toString.call(n)].join());
show('wraps', () => { n.value = 2 ** 32 + 5; return n.value; });
show('immutable', () => { new WebAssembly.Global({ value: 'f64' }, 1.5).value = 2; });
show('i64', () => { const g = new WebAssembly.Global({ value: 'i64', mutable: true }); const zero = g.value; g.value = 7n; return typeof zero + zero + g.value; });
show('i64 from number', () => new WebAssembly.Global({ value: 'i64' }, 7).value);
show('no descriptor', () => new WebAssembly.Global());
show('bad type', () => new WebAssembly.Global({ value: 'i8' }));
show('receiver', () => Object.getOwnPropertyDescriptor(WebAssembly.Global.prototype, 'value').get.call({}));
const bytes = new Uint8Array([
  0, 0x61, 0x73, 0x6d, 1, 0, 0, 0, 6, 11, 2, 0x7f, 0, 0x41, 42, 0x0b, 0x7f, 1, 0x41, 7, 0x0b, 7, 9, 2, 1, 0x61, 3, 0, 1, 0x62, 3, 1,
]);
const { a, b } = new WebAssembly.Instance(new WebAssembly.Module(bytes)).exports;
b.value = 9;
show('exported', () => [a.value, b.value, a instanceof WebAssembly.Global].join());
show('exported immutable', () => { a.value = 1; });
