// stream/promises: finished and pipeline as promises.
//
// Playwright requires it while it loads. Both are thin wrappers over the callback
// versions in stream.js - the work is the same, only the shape of the answer
// changes, so nothing here pretends.
"use strict";

var stream = require("stream");

function finished(s, options) {
  return new Promise(function (resolve, reject) {
    stream.finished(s, function (err) {
      if (err) reject(err);
      else resolve();
    });
  });
}

function pipeline() {
  var args = Array.prototype.slice.call(arguments);
  return new Promise(function (resolve, reject) {
    args.push(function (err) {
      if (err) reject(err);
      else resolve();
    });
    try {
      stream.pipeline.apply(stream, args);
    } catch (e) {
      reject(e);
    }
  });
}

module.exports = {
  finished: finished,
  pipeline: pipeline,
  setDefaultHighWaterMark: stream.setDefaultHighWaterMark || function () {},
  getDefaultHighWaterMark: stream.getDefaultHighWaterMark || function () {
    return 16384;
  },
};
