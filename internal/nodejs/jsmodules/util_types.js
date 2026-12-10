// node:util/types - the predicates packages use to tell types apart without
// instanceof, so they also work across realms. Nearly all of it is readable
// from JS through Object.prototype.toString; only two answers need Go.
//
// Written here from the observable behaviour of node v24, not copied.
"use strict";

function tag(value) {
  return Object.prototype.toString.call(value).slice(8, -1);
}

function isObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function ctor(name) {
  var c = globalThis[name];
  return typeof c === "function" ? c : null;
}

function instanceOfCtor(name, value) {
  var c = ctor(name);
  return c !== null && value instanceof c;
}

function typedArray(name) {
  return function (value) {
    return instanceOfCtor(name, value) && tag(value) === name;
  };
}

function boxed(kind) {
  return function (value) {
    return isObject(value) && tag(value) === kind;
  };
}

var isAnyArrayBuffer = function (value) {
  var t = tag(value);
  return t === "ArrayBuffer" || t === "SharedArrayBuffer";
};

var isArrayBufferView = function (value) {
  if (typeof ArrayBuffer.isView === "function") {
    return ArrayBuffer.isView(value);
  }
  return /^(Int|Uint|Float|BigInt)\w*Array$|^DataView$/.test(tag(value));
};

var isKeyObject;
try {
  var crypto = require("crypto");
  var KeyObject = crypto && crypto.KeyObject;
  isKeyObject = function (value) {
    return typeof KeyObject === "function" && value instanceof KeyObject;
  };
} catch (e) {
  isKeyObject = function () {
    return false;
  };
}

// kuhl has no WebCrypto yet, so nothing can be a CryptoKey here.
var isCryptoKey = function () {
  return false;
};

// goja keeps its proxy objects behind an unexported type, so a proxy cannot be
// told apart from the object it wraps from the outside. node answers true for
// new Proxy({}, {}); kuhl answers false and says so.
var isProxy = function () {
  return false;
};

// Nothing in kuhl is an external, the way node has none outside addons.
var isExternal = function () {
  return false;
};

module.exports = {
  isAnyArrayBuffer: isAnyArrayBuffer,
  isArgumentsObject: function (value) {
    return tag(value) === "Arguments";
  },
  isArrayBuffer: function (value) {
    return tag(value) === "ArrayBuffer";
  },
  isArrayBufferView: isArrayBufferView,
  isAsyncFunction: function (value) {
    return tag(value) === "AsyncFunction";
  },
  isBigInt64Array: typedArray("BigInt64Array"),
  isBigIntObject: boxed("BigInt"),
  isBigUint64Array: typedArray("BigUint64Array"),
  isBooleanObject: boxed("Boolean"),
  isBoxedPrimitive: function (value) {
    var t = tag(value);
    return isObject(value) &&
      (t === "Boolean" || t === "Number" || t === "String" || t === "Symbol" || t === "BigInt");
  },
  isCryptoKey: isCryptoKey,
  isDataView: function (value) {
    return tag(value) === "DataView";
  },
  isDate: function (value) {
    return tag(value) === "Date";
  },
  isExternal: isExternal,
  isFloat16Array: typedArray("Float16Array"),
  isFloat32Array: typedArray("Float32Array"),
  isFloat64Array: typedArray("Float64Array"),
  isGeneratorFunction: function (value) {
    return tag(value) === "GeneratorFunction";
  },
  isGeneratorObject: function (value) {
    return tag(value) === "Generator";
  },
  isInt16Array: typedArray("Int16Array"),
  isInt32Array: typedArray("Int32Array"),
  isInt8Array: typedArray("Int8Array"),
  isKeyObject: isKeyObject,
  isMap: function (value) {
    return tag(value) === "Map";
  },
  isMapIterator: function (value) {
    return tag(value) === "Map Iterator";
  },
  isModuleNamespaceObject: function (value) {
    return tag(value) === "Module";
  },
  isNativeError: function (value) {
    return tag(value) === "Error" || instanceOfCtor("Error", value);
  },
  isNumberObject: boxed("Number"),
  isPromise: function (value) {
    return tag(value) === "Promise";
  },
  isProxy: isProxy,
  isRegExp: function (value) {
    return tag(value) === "RegExp";
  },
  isSet: function (value) {
    return tag(value) === "Set";
  },
  isSetIterator: function (value) {
    return tag(value) === "Set Iterator";
  },
  isSharedArrayBuffer: function (value) {
    return tag(value) === "SharedArrayBuffer";
  },
  isStringObject: boxed("String"),
  isSymbolObject: boxed("Symbol"),
  isTypedArray: function (value) {
    return isArrayBufferView(value) && tag(value) !== "DataView";
  },
  isUint16Array: typedArray("Uint16Array"),
  isUint32Array: typedArray("Uint32Array"),
  isUint8Array: typedArray("Uint8Array"),
  isUint8ClampedArray: typedArray("Uint8ClampedArray"),
  isWeakMap: function (value) {
    return tag(value) === "WeakMap";
  },
  isWeakSet: function (value) {
    return tag(value) === "WeakSet";
  },
};
