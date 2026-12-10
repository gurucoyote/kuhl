// http2: the server and the client live in Go (__kuhlHTTP2); this module only
// carries node's names. The request and response classes are the http ones,
// because kuhl hands a handler the same objects on both protocols.
"use strict";

var http = require("http");
var bridge = globalThis.__kuhlHTTP2;

if (!bridge) {
  throw new Error("http2 is not available in kuhl: no bridge");
}

module.exports = {
  createServer: bridge.createServer,
  createSecureServer: bridge.createSecureServer,
  connect: bridge.connect,
  constants: bridge.constants,
  Http2ServerRequest: http.IncomingMessage,
  Http2ServerResponse: http.ServerResponse,
};
