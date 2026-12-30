// A small notes app to try the runner on: plain HTML, no framework, notes in
// memory only. Every start begins with the same two notes.
//
//   PORT=8130 kuhl examples/ui-tests/app/server.js
const http = require('http');
const fs = require('fs');
const path = require('path');

const page = fs.readFileSync(path.join(__dirname, 'index.html'));
let notes = [{ id: 1, title: 'Buy rope' }, { id: 2, title: 'Learn the bowline' }];
let nextId = 3;

const server = http.createServer((req, res) => {
  const json = (status, value) => {
    res.writeHead(status, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(value));
  };
  if (req.method === 'GET' && req.url === '/') {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    return res.end(page);
  }
  if (req.method === 'GET' && req.url === '/api/notes') return json(200, notes);
  if (req.method === 'POST' && req.url === '/api/notes') {
    const chunks = [];
    req.on('data', (c) => chunks.push(c));
    return req.on('end', () => {
      let title;
      try { title = JSON.parse(Buffer.concat(chunks).toString()).title; } catch (e) { /* answered below */ }
      if (typeof title !== 'string' || !title.trim()) return json(400, { error: 'title is required' });
      const note = { id: nextId++, title: title.trim() };
      notes.push(note);
      json(201, note);
    });
  }
  const id = /^\/api\/notes\/(\d+)$/.exec(req.url);
  if (req.method === 'DELETE' && id) {
    const before = notes.length;
    notes = notes.filter((n) => n.id !== Number(id[1]));
    return json(notes.length < before ? 200 : 404, {});
  }
  json(404, { error: 'not found' });
});

server.listen(Number(process.env.PORT || 8130), '127.0.0.1', () => {
  console.log('listening http://127.0.0.1:' + server.address().port + '/');
});
