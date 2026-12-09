// querystring and diagnostics_channel: Node's string corners and the
// tracing seam router 2.x asks for at load time.
const qs = require('querystring');
const http = require('http');

console.log('parse1 ' + JSON.stringify(qs.parse('a=1&b=2&a=3&c')));
console.log('parse2 ' + JSON.stringify(qs.parse('?x=hello+world&y=%C3%A4')));
console.log('parse3 ' + JSON.stringify(qs.parse('a=1;b=2', ';')));
console.log('parse4 ' + JSON.stringify(qs.parse('a=1&b=2&c=3', '&', '=', { maxKeys: 2 })));
console.log('stringify1 ' + qs.stringify({ a: 1, b: [2, 3], c: null, d: 'x y', e: '!( )' }));
console.log('stringify2 ' + qs.stringify({ 'k l': 'v&w' }, ';', ':'));
console.log('escape ' + qs.escape("a b!'()*"));
console.log('unescape ' + qs.unescape('a%20b%C3%A4'));
console.log('node-prefix ' + require('node:querystring').stringify({ z: 'q' }));

const dc = require('node:diagnostics_channel');
const ch = dc.channel('kuhl.test');
let got = null;
function sub(m) { got = m; }
ch.subscribe(sub);
console.log('dc-has ' + ch.hasSubscribers);
ch.publish({ a: 1 });
console.log('dc-got ' + JSON.stringify(got));
ch.unsubscribe(sub);
console.log('dc-after ' + ch.hasSubscribers);
const tc = dc.tracingChannel('kuhl.trace');
console.log('dc-trace ' + (typeof tc.traceSync === 'function'));
console.log('dc-trace-call ' + tc.traceSync(function (x) { return x * 2; }, null, null, 21));
