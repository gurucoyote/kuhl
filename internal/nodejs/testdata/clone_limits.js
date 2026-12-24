"use strict";

// structuredClone handles what node handles: deep and wide values and cycles.
// Only past node's own stack does it refuse, with node's RangeError instead of
// overflowing the goja stack. Run under node too (TestSameAsRealNode).
function nested(n) {
  var o = {};
  for (var i = 0; i < n; i++) o = { child: o };
  return o;
}

var shallow = structuredClone(nested(10));
console.log("shallow=" + typeof shallow);

try {
  var d = structuredClone(nested(1000));
  var depth = 0;
  while (d.child) { d = d.child; depth++; }
  console.log("deep=" + depth);
} catch (e) {
  console.log("deep=" + e.name);
}

try {
  console.log("wide=" + structuredClone(new Array(30000).fill(0)).length);
} catch (e) {
  console.log("wide=" + e.name);
}

try {
  structuredClone(nested(50000));
  console.log("past-stack=ok");
} catch (e) {
  console.log("past-stack=" + e.name + ": " + e.message);
}

var c = {};
c.self = c;
var cc = structuredClone(c);
console.log("cycle=" + (cc.self === cc));
