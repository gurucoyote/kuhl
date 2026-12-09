// Error.captureStackTrace and Error.prepareStackTrace: the frames must be real
// (file, line, column of this script), not fakes. Node computes stack lazily,
// so the stack is read once before the hook is removed.
console.log('capture ' + (typeof Error.captureStackTrace));
console.log('limit ' + Error.stackTraceLimit);

const prep = Error.prepareStackTrace;
let seen = null;
Error.prepareStackTrace = function (err, frames) {
  seen = frames;
  return frames.map(function (f) { return String(f.getFileName()); }).join(',');
};
const target = {};
Error.captureStackTrace(target);
const forced = target.stack;
Error.prepareStackTrace = prep;

console.log('frames ' + (Array.isArray(seen) ? seen.length >= 1 : 'no'));
console.log('frame-methods ' + (seen && typeof seen[0].getFileName === 'function' &&
  typeof seen[0].getLineNumber === 'function' && typeof seen[0].getColumnNumber === 'function'));
console.log('frame-file ' + (seen && String(seen[0].getFileName()).endsWith('stack_capture.js')));
console.log('frame-line ' + (seen && seen[0].getLineNumber() > 0));

const plain = {};
Error.captureStackTrace(plain);
const lines = String(plain.stack).split('\n');
console.log('plain-first ' + lines[0]);
console.log('plain-at ' + (lines[1] || '').trim().startsWith('at '));
