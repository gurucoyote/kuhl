'use strict';

// A spec runner in the shape of Bruno's workflow, written for kuhl. It is not
// Bruno and does not read .bru files: it carries the same stages, so the work
// an API test does is covered - pre-request script, request, tests,
// post-response script, environment variables, a report and an exit code.
//
//   kuhl api-runner.js spec.json
//
// The spec is JSON:
//   vars      name -> value, usable as {{name}} in url, headers and body
//   requests  [ { name, method, url, headers, body, preRequest, tests,
//                 postResponse } ]  (scripts are strings of JavaScript)
//
// Inside a script: req (method, url, headers, body), res (status, headers,
// text, json()), vars, sign(method, path, body), expect(x).toBe(...) and
// log(). The request is sent after preRequest; tests and postResponse run on
// the parsed response.

const fs = require('fs');
const path = require('path');
const crypto = require('crypto');
const http = require('http');
const https = require('https');

const specPath = process.argv[2];
if (!specPath) {
  process.stderr.write('usage: kuhl api-runner.js spec.json\n');
  process.exit(9);
}

const spec = JSON.parse(fs.readFileSync(specPath, 'utf8'));
const vars = Object.assign({}, process.env, spec.vars || {});

function fill(text) {
  if (typeof text !== 'string') return text;
  return text.replace(/\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}/g, function (all, name) {
    if (Object.prototype.hasOwnProperty.call(vars, name)) return String(vars[name]);
    throw new Error('unknown variable: ' + name);
  });
}

function expect(actual) {
  function fail(message) {
    throw new Error('expect: ' + message);
  }
  return {
    toBe: function (want) {
      if (actual !== want) fail('expected ' + JSON.stringify(want) + ', got ' + JSON.stringify(actual));
    },
    toEqual: function (want) {
      if (JSON.stringify(actual) !== JSON.stringify(want)) {
        fail('expected ' + JSON.stringify(want) + ', got ' + JSON.stringify(actual));
      }
    },
    toContain: function (part) {
      if (String(actual).indexOf(part) < 0) fail('expected ' + JSON.stringify(actual) + ' to contain ' + JSON.stringify(part));
    },
    toMatch: function (re) {
      if (!re.test(String(actual))) fail('expected ' + JSON.stringify(actual) + ' to match ' + String(re));
    },
    toBeTruthy: function () {
      if (!actual) fail('expected a truthy value, got ' + JSON.stringify(actual));
    }
  };
}

function sign(method, pathName, body) {
  const secret = vars.secret || '';
  const h = crypto.createHmac('sha256', secret);
  h.update(method.toUpperCase() + ' ' + pathName + '\n' + (body || ''));
  return h.digest('hex');
}

function compile(code) {
  // eslint-disable-next-line no-new-func
  return new Function('req', 'res', 'vars', 'expect', 'sign', 'log', code);
}

function emptyResponse() {
  return { status: 0, headers: {}, text: '', json: function () { return null; } };
}

function wrapResponse(res, text) {
  let parsed = null;
  let isJson = false;
  try {
    parsed = JSON.parse(text);
    isJson = true;
  } catch (e) {
    isJson = false;
  }
  return {
    status: res.statusCode,
    headers: res.headers,
    text: text,
    json: function () {
      if (!isJson) throw new Error('response is not JSON: ' + text.slice(0, 80));
      return parsed;
    }
  };
}

function send(request, done) {
  const target = fill(request.url);
  const method = (request.method || 'GET').toUpperCase();
  const headers = {};
  Object.keys(request.headers || {}).forEach(function (k) {
    headers[k] = fill(String(request.headers[k]));
  });
  const body = request.body ? fill(request.body) : '';
  const payload = {
    method: method,
    url: target,
    headers: headers,
    body: body,
    setHeader: function (name, value) {
      headers[name] = value;
    }
  };
  const module = target.indexOf('https:') === 0 ? https : http;
  const req = module.request(target, { method: method, headers: headers }, function (res) {
    let text = '';
    res.setEncoding('utf8');
    res.on('data', function (chunk) { text += chunk; });
    res.on('end', function () { done(wrapResponse(res, text)); });
  });
  req.on('error', function (e) {
    throw new Error('request failed: ' + (e.code || e.message));
  });
  if (body) req.write(body);
  req.end();
}

const results = [];
let index = 0;

function next() {
  if (index >= (spec.requests || []).length) {
    report();
    return;
  }
  const request = spec.requests[index++];
  const name = request.name || ('request ' + index);
  const req = { method: (request.method || 'GET').toUpperCase(), url: fill(request.url), headers: Object.assign({}, request.headers || {}), body: request.body ? fill(request.body) : '' };
  const started = Date.now();
  let failure = '';
  try {
    if (request.preRequest) {
      compile(request.preRequest)(req, emptyResponse(), vars, expect, sign, log);
    }
    request.method = req.method;
    request.url = req.url;
    request.headers = req.headers;
    request.body = req.body;
    send(request, function (res) {
      try {
        if (request.tests) {
          compile(request.tests)(req, res, vars, expect, sign, log);
        }
        if (request.postResponse) {
          compile(request.postResponse)(req, res, vars, expect, sign, log);
        }
      } catch (e) {
        failure = e.message;
      }
      const took = Date.now() - started;
      if (failure) {
        results.push({ name: name, ok: false, note: failure });
        process.stdout.write('[FAIL] ' + name + ': ' + failure + '\n');
      } else {
        results.push({ name: name, ok: true });
        process.stdout.write('[ok]   ' + name + ' (' + res.status + ', ' + took + ' ms)\n');
      }
      next();
    });
  } catch (e) {
    failure = e.message;
    results.push({ name: name, ok: false, note: failure });
    process.stdout.write('[FAIL] ' + name + ': ' + failure + '\n');
    next();
  }
}

function log(message) {
  process.stdout.write('# ' + message + '\n');
}

function report() {
  const passed = results.filter(function (r) { return r.ok; }).length;
  process.stdout.write('\n' + passed + ' von ' + results.length + ' bestanden\n');
  process.exit(passed === results.length && results.length > 0 ? 0 : 1);
}

next();
