// node:punycode (punycode.js 2.1.0 API), written from RFC 3492 rather than
// copied from the npm package: the algorithm is the RFC's, the code here is
// ours. node marks the module deprecated and still ships it; packages that
// internationalise domains load it, so the answers have to match.
"use strict";

var maxInt = 2147483647; // aka. 0x7FFFFFFF or 2^31-1
var base = 36;
var tMin = 1;
var tMax = 26;
var skew = 38;
var damp = 700;
var initialBias = 72;
var initialN = 128; // 0x80
var delimiter = "-";

var regexNonASCII = /[^\0-\x7F]/;
var regexSeparators = /[\x2E\u3002\uFF0E\uFF61]/g;
var regexPunycode = /^xn--/;

function error(type) {
  throw new RangeError(type === "overflow"
    ? "Overflow: input needs wider integers to process"
    : "Invalid input");
}

function adapt(delta, numPoints, firstTime) {
  var k = 0;
  delta = firstTime ? Math.floor(delta / damp) : delta >> 1;
  delta += Math.floor(delta / numPoints);
  for (; delta > ((base - tMin) * tMax) >> 1; k += base) {
    delta = Math.floor(delta / (base - tMin));
  }
  return Math.floor(k + (base - tMin + 1) * delta / (delta + skew));
}

function digitToBasic(digit) {
  return digit + 22 + 75 * (digit < 26);
}

function basicToDigit(codePoint) {
  if (codePoint >= 48 && codePoint <= 57) return codePoint - 22;
  if (codePoint >= 65 && codePoint <= 90) return codePoint - 65;
  if (codePoint >= 97 && codePoint <= 122) return codePoint - 97;
  return base;
}

function ucs2decode(string) {
  var output = [];
  var counter = 0;
  var length = string.length;
  while (counter < length) {
    var value = string.charCodeAt(counter++);
    if (value >= 0xD800 && value <= 0xDBFF && counter < length) {
      var extra = string.charCodeAt(counter++);
      if ((extra & 0xFC00) === 0xDC00) {
        output.push(((value & 0x3FF) << 10) + (extra & 0x3FF) + 0x10000);
      } else {
        output.push(value);
        counter--;
      }
    } else {
      output.push(value);
    }
  }
  return output;
}

function ucs2encode(array) {
  return array.map(function (value) {
    var output = "";
    if (value > 0xFFFF) {
      value -= 0x10000;
      output += String.fromCharCode(value >>> 10 & 0x3FF | 0xD800);
      value = 0xDC00 | value & 0x3FF;
    }
    return output + String.fromCharCode(value);
  }).join("");
}

// decodePunycode is the RFC's algorithm; node's module hands the result back
// as a string, so decode() wraps it in ucs2encode, exactly as node does.
function decodePunycode(input) {
  var output = [];
  var inputLength = input.length;
  var i = 0;
  var n = initialN;
  var bias = initialBias;
  var basic = input.lastIndexOf(delimiter);
  if (basic < 0) basic = 0;

  for (var j = 0; j < basic; ++j) {
    if (input.charCodeAt(j) >= 0x80) error("not-basic");
    output.push(input.charCodeAt(j));
  }

  for (var index = basic > 0 ? basic + 1 : 0; index < inputLength;) {
    var oldi = i;
    for (var w = 1, k = base;; k += base) {
      if (index >= inputLength) error("invalid-input");
      var digit = basicToDigit(input.charCodeAt(index++));
      if (digit >= base) error("invalid-input");
      if (digit > Math.floor((maxInt - i) / w)) error("overflow");
      i += digit * w;
      var t = k <= bias ? tMin : (k >= bias + tMax ? tMax : k - bias);
      if (digit < t) break;
      if (w > Math.floor(maxInt / (base - t))) error("overflow");
      w *= base - t;
    }
    var out = output.length + 1;
    bias = adapt(i - oldi, out, oldi === 0);
    if (Math.floor(i / out) > maxInt - n) error("overflow");
    n += Math.floor(i / out);
    i %= out;
    output.splice(i++, 0, n);
  }

  return output;
}

function decode(input) {
  return ucs2encode(decodePunycode(input));
}

function encode(input) {
  var n = initialN;
  var delta = 0;
  var bias = initialBias;
  var output = [];

  // node's encode takes the domain label as a string; the code points are
  // normalised first so that surrogate pairs count once.
  input = ucs2decode(input);

  for (var j = 0; j < input.length; ++j) {
    if (input[j] < 0x80) output.push(String.fromCharCode(input[j]));
  }

  var basicLength = output.length;
  var handledCPCount = basicLength;
  if (basicLength) output.push(delimiter);

  while (handledCPCount < input.length) {
    var m = maxInt;
    for (j = 0; j < input.length; ++j) {
      if (input[j] >= n && input[j] < m) m = input[j];
    }
    if (m - n > Math.floor((maxInt - delta) / (handledCPCount + 1))) error("overflow");
    delta += (m - n) * (handledCPCount + 1);
    n = m;

    for (j = 0; j < input.length; ++j) {
      if (input[j] < n && ++delta > maxInt) error("overflow");
      if (input[j] === n) {
        var q = delta;
        for (var k = base;; k += base) {
          var t = k <= bias ? tMin : (k >= bias + tMax ? tMax : k - bias);
          if (q < t) break;
          var qMinusT = q - t;
          var baseMinusT = base - t;
          output.push(String.fromCharCode(digitToBasic(t + qMinusT % baseMinusT)));
          q = Math.floor(qMinusT / baseMinusT);
        }
        output.push(String.fromCharCode(digitToBasic(q)));
        bias = adapt(delta, handledCPCount + 1, handledCPCount === basicLength);
        delta = 0;
        ++handledCPCount;
      }
    }
    ++delta;
    ++n;
  }

  return output.join("");
}

function mapDomain(domain, callback) {
  var parts = domain.replace(regexSeparators, ".").split(".");
  return parts.map(function (part) {
    return callback(part);
  }).join(".");
}

function toASCII(input) {
  return mapDomain(input, function (string) {
    return regexNonASCII.test(string) ? "xn--" + encode(string) : string;
  });
}

function toUnicode(input) {
  return mapDomain(input, function (string) {
    return regexPunycode.test(string) ? decode(string.slice(4).toLowerCase()) : string;
  });
}

var punycode = {
  version: "2.1.0",
  ucs2: {
    decode: ucs2decode,
    encode: ucs2encode
  },
  decode: decode,
  encode: encode,
  toASCII: toASCII,
  toUnicode: toUnicode
};

module.exports = punycode;
