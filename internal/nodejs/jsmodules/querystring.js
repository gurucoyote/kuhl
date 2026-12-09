// querystring: Node's module, written in JS because the work is string
// handling, not I/O.
//
// Node's corners matter: '+' is a space, duplicate keys become an array, an
// empty field is skipped, a key without '=' gets the empty string, and
// stringify escapes ! ' ( ) * because encodeURIComponent leaves them alone.
// maxKeys defaults to 1000; a negative number means no limit.
"use strict";

// Node's escape is encodeURIComponent with nothing added: ! ' ( ) * stay as
// they are (measured against node 24: qs.escape("!'()*") returns "!'()*").
function percentEncode(str) {
  return encodeURIComponent(str);
}

function percentDecode(str) {
  try {
    return decodeURIComponent(str.replace(/\+/g, " "));
  } catch (e) {
    // Node does not throw on a bad escape; it keeps the text as it came in.
    // Dropping the pair would change the shape of the result.
    return str;
  }
}

function add(obj, key, value) {
  if (obj[key] === undefined) {
    obj[key] = value;
  } else if (Array.isArray(obj[key])) {
    obj[key].push(value);
  } else {
    obj[key] = [obj[key], value];
  }
}

function parse(qs, sep, eq, options) {
  if (typeof qs !== "string") {
    throw new TypeError('The "input" argument must be of type string');
  }
  if (typeof sep !== "string") sep = "&";
  if (typeof eq !== "string") eq = "=";
  options = options || {};
  const decode = typeof options.decodeURIComponent === "function"
    ? options.decodeURIComponent
    : percentDecode;
  const maxKeys = typeof options.maxKeys === "number" ? options.maxKeys : 1000;

  const obj = {};
  const str = qs;
  if (str === "") return obj;

  const fields = str.split(sep);
  const limit = maxKeys < 0 ? fields.length : Math.min(maxKeys, fields.length);
  for (let i = 0; i < limit; i++) {
    const field = fields[i];
    if (field === "") continue;
    const at = field.indexOf(eq);
    if (at === -1) {
      add(obj, decode(field), "");
    } else {
      const key = decode(field.slice(0, at));
      const value = decode(field.slice(at + eq.length));
      add(obj, key, value);
    }
  }
  return obj;
}

function stringify(obj, sep, eq, options) {
  if (obj === null || typeof obj !== "object") {
    throw new TypeError('The "obj" argument must be of type object');
  }
  if (typeof sep !== "string") sep = "&";
  if (typeof eq !== "string") eq = "=";
  options = options || {};
  const encode = typeof options.encodeURIComponent === "function"
    ? options.encodeURIComponent
    : percentEncode;

  const parts = [];
  const keys = Object.keys(obj);
  for (let i = 0; i < keys.length; i++) {
    const k = keys[i];
    const v = obj[k];
    const ek = encode(k);
    if (Array.isArray(v)) {
      for (let j = 0; j < v.length; j++) {
        parts.push(v[j] === undefined || v[j] === null
          ? ek + eq
          : ek + eq + encode(String(v[j])));
      }
      continue;
    }
    if (v === undefined || v === null) {
      parts.push(ek + eq);
    } else if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") {
      parts.push(ek + eq + encode(String(v)));
    } else {
      parts.push(ek + eq);
    }
  }
  return parts.join(sep);
}

function escape(str) { return percentEncode(String(str)); }
function unescape(str) { return percentDecode(String(str)); }

module.exports = {
  parse: parse,
  stringify: stringify,
  escape: escape,
  unescape: unescape,
  encode: escape,
  decode: unescape,
};
