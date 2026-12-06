const chalk = require("chalk");
const { parse } = require("csv-parse/sync");

const csv = "name,email\nSmith,smith@example.com\nJohn,john@example.com";
const rows = parse(csv, { columns: true, skip_empty_lines: true });
console.log("rows", rows.length, rows[0].name, rows[1].email);
console.log("chalk", chalk.level, JSON.stringify(String(chalk.green("ok"))));
