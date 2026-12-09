// http.METHODS and http.STATUS_CODES: routers and send/finalhandler read them
// while they load. Both lists have to be Node's.
const http = require('http');
const https = require('https');

console.log('methods ' + (Array.isArray(http.METHODS) && http.METHODS.indexOf('GET') >= 0));
console.log('methods-count ' + http.METHODS.length);
console.log('methods-has-query ' + (http.METHODS.indexOf('QUERY') >= 0));
console.log('status-200 ' + http.STATUS_CODES[200]);
console.log('status-404 ' + http.STATUS_CODES[404]);
console.log('status-500 ' + http.STATUS_CODES[500]);
console.log('https-no-tables ' + (typeof https.STATUS_CODES === 'undefined' &&
  typeof https.METHODS === 'undefined'));
