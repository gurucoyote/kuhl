// Probe for node:sqlite, run under node and under kuhl, output compared.
"use strict";
const path = require("path");
const fs = require("fs");
const os = require("os");
const { DatabaseSync, backup } = require("node:sqlite");

const dir = fs.mkdtempSync(path.join(os.tmpdir(), "sqprobe-"));
const file = path.join(dir, "a.db");
const copy = path.join(dir, "b.db");

const db = new DatabaseSync(file);
console.log("isOpen", db.isOpen);
db.exec("create table t (id integer primary key, name text, n integer, b blob)");

const ins = db.prepare("insert into t (name, n) values (?, ?)");
const r1 = ins.run("alpha", 1);
const r2 = ins.run("beta", 2);
console.log("run", JSON.stringify({ c: r1.changes, id: typeof r1.lastInsertRowid }), r2.changes);

const byName = db.prepare("insert into t (name, n) values (:name, :n)");
const r3 = byName.run({ name: "gamma", n: 3 });
console.log("named", r3.changes);

const all = db.prepare("select id, name, n from t order by id").all();
console.log("all", JSON.stringify(all));

const one = db.prepare("select name from t where id = ?").get(2);
console.log("get", JSON.stringify(one));
console.log("get-missing", String(db.prepare("select name from t where id = ?").get(99)));

db.exec("insert into t (name, n) values ('big', 9223372036854775807)");
console.log("bigint-off-throws", (() => { try { db.prepare("select n from t where name = 'big'").get(); return "none"; } catch (e) { return e.code + " " + (e instanceof RangeError); } })());
const big = db.prepare("select n from t where name = 'big'");
big.setReadBigInts(true);
console.log("bigint", big.get().n.toString(), typeof big.get().n);

db.prepare("insert into t (name, b) values (?, ?)").run("blob", new Uint8Array([1, 2, 255]));
const blob = db.prepare("select b from t where name = 'blob'").get().b;
console.log("blob", blob instanceof Uint8Array, Array.from(blob).join(","));

const iter = db.prepare("select name from t order by id").iterate();
let names = [];
for (const row of iter) names.push(row.name);
console.log("iterate", names.join(","));

console.log("arrays", (() => {
  const s = db.prepare("select name, n from t where id = 1");
  s.setReturnArrays(true);
  return JSON.stringify(s.get());
})());

db.exec("begin");
console.log("in-tx", db.isTransaction);
db.exec("rollback");
console.log("after-tx", db.isTransaction);

try {
  console.log("two-statements", JSON.stringify(db.prepare("select 1 as a; select 2 as b;").get()));
} catch (e) {
  console.log("two-statements", e.code || e.message);
}

try {
  db.exec("create table u (v integer unique)");
  db.exec("insert into u values (1)");
  db.exec("insert into u values (1)");
} catch (e) {
  console.log("constraint", e.code, typeof e.errcode);
}

const d1 = db.prepare("select count(*) as c from t").get();
console.log("count", d1.c);
console.log("location", path.basename(db.location()));

backup(db, copy).then(() => {
  const other = new DatabaseSync(copy, { readOnly: true });
  console.log("backup", other.prepare("select count(*) as c from t").get().c);
  other.close();
  db.close();
  console.log("closed", db.isOpen);
  fs.rmSync(dir, { recursive: true, force: true });
});
