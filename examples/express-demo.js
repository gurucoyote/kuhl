// Eine kleine express-App unter kuhl, von außen mit curl geprüft. express
// liegt nicht bei: vorher in dem Verzeichnis installieren, in dem kuhl läuft
// (npm install express, oder kpm add express).
//
//   kuhl examples/express-demo.js
//   curl -s http://127.0.0.1:<port>/
//   curl -s http://127.0.0.1:<port>/user/42
//   curl -s -X POST -H 'content-type: application/json' -d '{"a":1}' \
//        http://127.0.0.1:<port>/echo
//
// Erwartet: 200 "root", /user/42 antwortet id und user-agent, /echo antwortet
// {"got":{...}} mit 201, alles andere 404 "nope". app.listen hält den Prozess
// offen, wie in node; beenden mit Strg-C.
const express = require('express');
const app = express();
app.use(express.json());
app.get('/', (req, res) => res.send('root'));
app.get('/user/:id', (req, res) => res.json({ id: req.params.id, ua: req.headers['user-agent'] || '-' }));
app.post('/echo', (req, res) => res.status(201).json({ got: req.body }));
app.use((req, res) => res.status(404).send('nope'));
const server = app.listen(0, '127.0.0.1', () => console.log('listening ' + server.address().port));
