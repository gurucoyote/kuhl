CREATE TABLE users(
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  score REAL,
  note TEXT,
  avatar BLOB
);
CREATE INDEX users_name ON users(name);
CREATE VIEW named_users AS SELECT id, name FROM users;
CREATE TABLE audit(what TEXT, at TEXT DEFAULT '');
CREATE TRIGGER users_ai AFTER INSERT ON users
BEGIN
  INSERT INTO audit(what) VALUES ('insert ' || new.name);
END;
CREATE TABLE kv(k TEXT PRIMARY KEY, v TEXT) WITHOUT ROWID;
CREATE TABLE gen(a INTEGER, b INTEGER GENERATED ALWAYS AS (a * 2) VIRTUAL);
INSERT INTO users VALUES
  (1, 'Ada', 9.5, 'first line
second line', x'00ff00'),
  (2, 'O''Brien', NULL, '', x''),
  (3, 'Ümlaut', 3, NULL, NULL),
  (4, 'quote"inside', -0.25, 'tab	here', x'0102');
INSERT INTO kv VALUES ('a', '1'), ('b', '2');
INSERT INTO gen(a) VALUES (1), (21);
