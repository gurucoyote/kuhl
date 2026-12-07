// dns, constants and http2: the names a bundle reads while it loads.
//
// None of the three does work in kuhl. dns would need a resolver, constants is a
// bag of numbers, and http2 a protocol stack with a socket. They are here so a
// library can load and check for them; anything that really wants an answer
// throws instead of returning a made-up one.
"use strict";

module.exports = {};
