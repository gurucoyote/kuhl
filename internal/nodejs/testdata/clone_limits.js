"use strict";

// structuredClone keeps a bounded clone: cycles still work, but nesting and
// value count are capped with DataCloneError instead of a stack overflow.
function nested(n) {
  var o = {};
  for (var i = 0; i < n; i++) o = { child: o };
  return o;
}

var shallow = structuredClone(nested(10));
console.log("shallow=" + typeof shallow);

try {
  structuredClone(nested(200));
  console.log("deep=ok");
} catch (e) {
  console.log("deep=" + e.name);
}

var c = {};
c.self = c;
var d = structuredClone(c);
console.log("cycle=" + (d.self === d));
