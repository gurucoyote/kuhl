// TextEncoder.encodeInto: UTF-8 boundary handling and UTF-16 read counts.
"use strict";

function probe(label, text, size) {
  var dest = new Uint8Array(size);
  var r = new TextEncoder().encodeInto(text, dest);
  console.log(label + " read=" + r.read + " written=" + r.written + " bytes=" + Array.prototype.slice.call(dest).join(","));
}

probe("ascii1", "a", 1);
probe("ae1", "ä", 1);
probe("ae2", "ä", 2);
probe("emoji3", "😀", 3);
probe("emoji4", "😀", 4);
probe("mix4", "aä😀b", 4);
probe("mix5", "aä😀b", 5);
