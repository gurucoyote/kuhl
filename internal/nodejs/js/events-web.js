// Event and EventTarget: the DOM names a library expects without requiring
// anything. playwright-core's signal handling and its websocket bundle construct
// them while they load.
//
// They are small and behave like the specification says: preventDefault marks
// the event, dispatchEvent calls the listeners in order and returns false when
// an event was cancelled. What they do not do is anything browser-specific -
// there is no rendering and no capture phase beyond the simple form.
(function () {
  if (typeof globalThis.Event !== "undefined") return;

  function Event(type, options) {
    options = options || {};
    this.type = String(type);
    this.bubbles = !!options.bubbles;
    this.cancelable = !!options.cancelable;
    this.composed = !!options.composed;
    this.defaultPrevented = false;
    this.target = null;
    this.currentTarget = null;
    this.timeStamp = Date.now();
    this.isTrusted = false;
    // Internal: not enumerable, so Object.keys(event) shows no private state.
    Object.defineProperty(this, "_stopImmediate", { value: false, writable: true });
  }
  Event.prototype.preventDefault = function () {
    if (this.cancelable) this.defaultPrevented = true;
  };
  Event.prototype.stopPropagation = function () {};
  Event.prototype.stopImmediatePropagation = function () {
    this._stopImmediate = true;
  };
  Event.prototype.composedPath = function () {
    return [];
  };
  Object.defineProperty(Event.prototype, "NONE", { value: 0 });
  Object.defineProperty(Event.prototype, "CAPTURING_PHASE", { value: 1 });
  Object.defineProperty(Event.prototype, "AT_TARGET", { value: 2 });
  Object.defineProperty(Event.prototype, "BUBBLING_PHASE", { value: 3 });

  function CustomEvent(type, options) {
    Event.call(this, type, options);
    this.detail = options && options.detail !== undefined ? options.detail : null;
  }
  CustomEvent.prototype = Object.create(Event.prototype);
  CustomEvent.prototype.constructor = CustomEvent;

  function EventTarget() {
    this.__listeners = {};
  }
  // options is a boolean (capture) or an object; capture is part of a
  // listener's identity, as in the DOM.
  function listenerOptions(options) {
    if (typeof options === "boolean") return { capture: options };
    return options !== null && typeof options === "object" ? options : {};
  }
  EventTarget.prototype.addEventListener = function (type, listener, options) {
    if (typeof listener !== "function" && (listener === null || typeof listener !== "object")) return;
    var opts = listenerOptions(options);
    var signal = opts.signal;
    if (signal && signal.aborted) return;
    var capture = !!opts.capture;
    if (!this.__listeners) this.__listeners = {};
    var list = (this.__listeners[type] = this.__listeners[type] || []);
    for (var i = 0; i < list.length; i++) {
      if (list[i].listener === listener && list[i].capture === capture) return;
    }
    list.push({ listener: listener, once: !!opts.once, capture: capture });
    if (signal && typeof signal.addEventListener === "function") {
      var self = this;
      signal.addEventListener("abort", function () {
        self.removeEventListener(type, listener, { capture: capture });
      });
    }
  };
  EventTarget.prototype.removeEventListener = function (type, listener, options) {
    var list = this.__listeners && this.__listeners[type];
    if (!list) return;
    var capture = !!listenerOptions(options).capture;
    for (var i = 0; i < list.length; i++) {
      if (list[i].listener === listener && list[i].capture === capture) {
        list.splice(i, 1);
        return;
      }
    }
  };
  EventTarget.prototype.dispatchEvent = function (event) {
    event.target = event.target || this;
    event.currentTarget = this;
    event._stopImmediate = false;
    var list = (this.__listeners && this.__listeners[event.type]) || [];
    var copy = list.slice();
    for (var i = 0; i < copy.length; i++) {
      if (event._stopImmediate) break;
      var entry = copy[i];
      var pos = list.indexOf(entry);
      if (pos < 0) continue;
      if (entry.once) list.splice(pos, 1);
      var fn = entry.listener;
      try {
        if (typeof fn === "function") fn.call(this, event);
        else if (fn && typeof fn.handleEvent === "function") fn.handleEvent(event);
      } catch (e) {
        // A listener that throws must not stop the others, as in the browser.
        reportListenerError(e);
      }
    }
    return !event.defaultPrevented;
  };

  function reportListenerError(e) {
    if (typeof process !== "undefined" && typeof process.emit === "function" && process.listenerCount && process.listenerCount("uncaughtException") > 0) {
      process.emit("uncaughtException", e);
      return;
    }
    throw e;
  }

  globalThis.Event = Event;
  globalThis.CustomEvent = CustomEvent;
  globalThis.EventTarget = EventTarget;
  globalThis.MessageEvent = function MessageEvent(type, options) {
    Event.call(this, type, options);
    this.data = options && options.data;
    this.origin = options && options.origin;
  };
  globalThis.MessageEvent.prototype = Object.create(Event.prototype);
})();
