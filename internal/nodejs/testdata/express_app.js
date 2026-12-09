// An express app with a route parameter, a JSON body and a 404. The port goes
// to stdout for the test; the app itself is the one in the cookbook.
const express = require('express');

const app = express();
app.use(express.json());
app.get('/', function (req, res) {
  res.send('root');
});
app.get('/user/:id', function (req, res) {
  res.json({ id: req.params.id });
});
app.post('/echo', function (req, res) {
  res.status(201).json({ got: req.body });
});
app.use(function (req, res) {
  res.status(404).send('nope');
});

const server = app.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
