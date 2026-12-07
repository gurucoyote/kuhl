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
  }
  Event.prototype.preventDefault = function () {
    if (this.cancelable) this.defaultPrevented = true;
  };
  Event.prototype.stopPropagation = function () {};
  Event.prototype.stopImmediatePropagation = function () {};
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
  EventTarget.prototype.addEventListener = function (type, listener) {
    if (typeof listener !== "function" && (listener === null || typeof listener !== "object")) return;
    if (!this.__listeners) this.__listeners = {};
    (this.__listeners[type] = this.__listeners[type] || []).push(listener);
  };
  EventTarget.prototype.removeEventListener = function (type, listener) {
    var list = this.__listeners && this.__listeners[type];
    if (!list) return;
    var i = list.indexOf(listener);
    if (i >= 0) list.splice(i, 1);
  };
  EventTarget.prototype.dispatchEvent = function (event) {
    event.target = event.target || this;
    event.currentTarget = this;
    var list = (this.__listeners && this.__listeners[event.type]) || [];
    var copy = list.slice();
    for (var i = 0; i < copy.length; i++) {
      var fn = copy[i];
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
