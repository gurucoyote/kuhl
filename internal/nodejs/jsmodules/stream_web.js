// node:stream/web - the very classes globalThis carries. Same objects, not
// copies: a script that compares them expects identity, and node has it.
"use strict";

var G = globalThis;

module.exports = {
  ByteLengthQueuingStrategy: G.ByteLengthQueuingStrategy,
  CompressionStream: G.CompressionStream,
  CountQueuingStrategy: G.CountQueuingStrategy,
  DecompressionStream: G.DecompressionStream,
  ReadableByteStreamController: G.ReadableByteStreamController,
  ReadableStream: G.ReadableStream,
  ReadableStreamBYOBReader: G.ReadableStreamBYOBReader,
  ReadableStreamBYOBRequest: G.ReadableStreamBYOBRequest,
  ReadableStreamDefaultController: G.ReadableStreamDefaultController,
  ReadableStreamDefaultReader: G.ReadableStreamDefaultReader,
  TextDecoderStream: G.TextDecoderStream,
  TextEncoderStream: G.TextEncoderStream,
  TransformStream: G.TransformStream,
  TransformStreamDefaultController: G.TransformStreamDefaultController,
  WritableStream: G.WritableStream,
  WritableStreamDefaultController: G.WritableStreamDefaultController,
  WritableStreamDefaultWriter: G.WritableStreamDefaultWriter,
};
