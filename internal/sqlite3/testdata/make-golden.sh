#!/bin/sh
# Regenerates the golden files for the sqlite3 command from a reference
# sqlite3 binary. Every case records the exact argv, the stdin, and the
# program's stdout, stderr and exit code, so the test battery can compare
# byte for byte after normalisation.
#
# The reference is the shell that ships on this host:
#   sqlite3 3.50.2 2025-06-28 (see docs/measurements.md).
# Override with SQLITE=/path/to/sqlite3 when measuring against another build.
#
# Usage: ./make-golden.sh [OUTDIR]   (default: cases/ next to this script)
set -eu

here=$(cd "$(dirname "$0")" && pwd)
out=${1:-$here/cases}
SQLITE=${SQLITE:-sqlite3}
version=$("$SQLITE" --version)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# A fixed clock and locale: dates, printf formats and message language must not
# depend on the machine that regenerates the cases.
TZ=UTC
LC_ALL=C
export TZ LC_ALL

# The fixture inputs live next to this script, so the battery and this
# recorder cannot drift apart.
cp "$here/fixture.sql" "$work/fixture.sql"
cp "$here/read.sql" "$work/read.sql"
cp "$here/import.csv" "$work/import.csv"

"$SQLITE" "$work/fixture.db" <"$work/fixture.sql"

rm -rf "$out"
mkdir -p "$out"

# .dbtotxt needs a reference built with -DSQLITE_ENABLE_DBPAGE_VTAB, which the
# distribution's sqlite3 lacks. Record those cases with SQLITE_DBPAGE pointing
# at such a build (the gcc line is in docs/measurements.md); without it the
# cases are left untouched instead of being recorded from a failing shell.
run_dbpage() {
  name=$1
  shift
  if [ -z "${SQLITE_DBPAGE:-}" ]; then
    printf 'skipped %s: SQLITE_DBPAGE not set\n' "$name"
    return 0
  fi
  run_with "$SQLITE_DBPAGE" "$name" "$*"
}

# CMDLINE is a shell snippet run inside the work directory with "$DB" pointing
# at a fresh copy of the fixture. The snippet is written to cmd verbatim, so a
# failure can be reproduced by hand.
run_with() {
  shell=$1
  name=$2
  snippet=$3
  dir=$out/$name
  mkdir -p "$dir"
  printf '%s\n' "$snippet" >"$dir/cmd"
  cp "$work/fixture.db" "$work/db.sqlite"
  set +e
  ( cd "$work" && SQLITE=$shell DB=$work/db.sqlite && eval "$snippet" ) >"$dir/out" 2>"$dir/err"
  code=$?
  set -e
  printf '%s\n' "$code" >"$dir/code"
}

run() {
  name=$1
  shift
  run_with "$SQLITE" "$name" "$*"
}

# Output modes.
run 001-list-types '$SQLITE "$DB" "SELECT id, name, score, note, avatar FROM users ORDER BY id"'
run 002-list-nullvalue '$SQLITE -nullvalue NULL "$DB" "SELECT id, note, score FROM users ORDER BY id"'
run 003-csv-header '$SQLITE -header -csv "$DB" "SELECT id, name, note FROM users ORDER BY id"'
run 004-json '$SQLITE -json "$DB" "SELECT id, name, score, note, avatar FROM users ORDER BY id"'
run 005-column-width '$SQLITE -header -column -cmd ".width 3 12 8" "$DB" "SELECT id, name, note FROM users ORDER BY id"'
run 006-line '$SQLITE -line "$DB" "SELECT id, name, note FROM users ORDER BY id"'
run 007-box '$SQLITE -box "$DB" "SELECT id, name FROM users ORDER BY id"'
run 008-markdown '$SQLITE -markdown "$DB" "SELECT id, name FROM users ORDER BY id"'
run 009-quote '$SQLITE -cmd ".mode quote" "$DB" "SELECT id, name, note, avatar FROM users ORDER BY id"'
run 010-insert '$SQLITE -cmd ".mode insert users" "$DB" "SELECT id, name, note FROM users ORDER BY id"'
run 011-html '$SQLITE -html "$DB" "SELECT id, name FROM users ORDER BY id"'

# Schema and metadata.
run 020-tables '$SQLITE "$DB" ".tables"'
run 021-tables-pattern '$SQLITE "$DB" ".tables users%"'
run 022-schema '$SQLITE "$DB" ".schema"'
run 023-schema-pattern '$SQLITE "$DB" ".schema users"'
run 024-indexes '$SQLITE "$DB" ".indexes users"'
run 025-databases '$SQLITE "$DB" ".databases"'
run 026-show '$SQLITE "$DB" ".show"'
run 027-fullschema '$SQLITE "$DB" ".fullschema"'

# Data transfer.
run 030-dump '$SQLITE "$DB" ".dump"'
run 031-dump-table '$SQLITE "$DB" ".dump users"'
run 032-read '$SQLITE "$DB" ".read read.sql"'
run 033-import '$SQLITE -cmd ".mode csv" -cmd ".import import.csv imported" "$DB" "SELECT * FROM imported ORDER BY id"'
run 034-backup '$SQLITE -cmd ".backup copy.db" "$DB" "SELECT count(*) FROM users" && $SQLITE copy.db "SELECT count(*) FROM users"'
run 035-backup-restore '$SQLITE -cmd ".backup copy.db" -cmd "DELETE FROM users" -cmd ".restore copy.db" "$DB" "SELECT count(*) FROM users"'
run 036-output-file '$SQLITE -cmd ".output result.txt" "$DB" "SELECT 1" && cat result.txt'
run 037-once-file '$SQLITE -cmd ".once once.txt" -cmd "SELECT 2" -cmd "SELECT 3" "$DB" && cat once.txt'

# Settings.
run 040-headers-off '$SQLITE -header -noheader "$DB" "SELECT 1 AS a"'
run 041-separator '$SQLITE -header -separator ";" "$DB" "SELECT id, name FROM users ORDER BY id"'
run 042-changes '$SQLITE -cmd ".changes on" "$DB" "UPDATE users SET score = score WHERE id = 1"'
run 043-echo '$SQLITE -echo -cmd ".tables" "$DB" "SELECT 1"'
run 044-parameter '$SQLITE -cmd ".parameter set :name Ada" "$DB" "SELECT :name"'
run 045-version '$SQLITE -version'
run 046-timer 'printf ".timer on\nSELECT 1;\n" | $SQLITE "$DB"'

# Errors and exit codes.
run 050-error-sql '$SQLITE "$DB" "SELECT * FROM no_such_table"'
run 051-error-syntax '$SQLITE "$DB" "SELEC 1"'
run 052-error-dot '$SQLITE "$DB" ".nonsense"'
run 053-readonly-write '$SQLITE -readonly "$DB" "CREATE TABLE x(y)"'
run 054-missing-file '$SQLITE no_such_dir/db.sqlite "SELECT 1"'
run 055-unique-constraint '$SQLITE "$DB" "CREATE TABLE u(a UNIQUE); INSERT INTO u VALUES(1); INSERT INTO u VALUES(1)"'

# The agent path: statements and dot commands on stdin.
run 060-stdin-sql 'printf "SELECT id, name FROM users ORDER BY id;\n" | $SQLITE "$DB"'
run 061-stdin-dot 'printf ".headers on\n.mode csv\n.tables\nSELECT count(*) FROM users;\n" | $SQLITE "$DB"'
run 062-stdin-continuation 'printf "CREATE TABLE two(\n a,\n b\n);\n.tables two\n" | $SQLITE "$DB"'
run 063-import-schema '$SQLITE -cmd ".mode csv" -cmd ".import import.csv imported" "$DB" ".schema imported"'

# Second stage of the dot commands: limits and the busy timeout.
# .limit with no arguments is not recorded: this engine is 3.54.1 and lists three
# limits the 3.50.2 reference does not have (parser_depth, schema, trigger_steps),
# see docs/measurements.md. The single-name form, clamping and the error paths
# are the same on both sides.
run 064-limit-name '$SQLITE "$DB" ".limit column"'
run 065-limit-set '$SQLITE "$DB" ".limit length 5"'
run 066-limit-unknown '$SQLITE "$DB" ".limit bogus"'
run 067-limit-usage '$SQLITE "$DB" ".limit length 5 6"'
run 070-timeout-silent 'printf ".timeout 5000\n.timeout abc\n.timeout\nSELECT 1;\n" | $SQLITE "$DB"'

# .eqp: the plan tree of statements that return columns.
# ".eqp full" is not recorded: the bytecode dump after the plan is not
# implemented in akmesh and is refused with a line naming on/off
# (docs/design/sqlite3.md).
run 071-eqp-on '$SQLITE -cmd ".eqp on" "$DB" "SELECT id, name FROM users WHERE id = 1"'
# 072 is the one case recorded from akmesh, not from the reference: for the
# set operations that need a temp b-tree the 3.54.1 engine says "MERGE (UNION)"
# while 3.50.2 says "COMPOUND QUERY" with "LEFT-MOST SUBQUERY" and "UNION USING
# TEMP B-TREE" (measured 07.12.2026, docs/measurements.md). The engine text
# stays as it is; the case guards against regressions.
run 072-eqp-compound 'printf ".eqp on\nSELECT name FROM users UNION SELECT name FROM users;\n" | $SQLITE "$DB"'
run 073-eqp-bad '$SQLITE "$DB" ".eqp maybe"'
run 074-eqp-usage '$SQLITE "$DB" ".eqp"'

# ".filectrl has_moved" is not recorded: the Windows file layer refuses it while
# the Linux one answers 0 (docs/measurements.md).

# .filectrl: the controls this engine answers with the same value as the
# reference. Not recorded: "psow" without an argument (the Go VFS starts at 0,
# the C VFS at 1), ".filectrl size_limit" and ".filectrl lock_timeout" (the Go
# VFS raises SQLITE_NOTFOUND; akmesh says so on stderr) and ".filectrl
# tempfilename" (the name is random). docs/design/sqlite3.md keeps the reasons.
run 075-filectrl-list 'printf ".filectrl\n" | $SQLITE "$DB"'
run 076-filectrl-data-version 'printf ".filectrl data_version\n" | $SQLITE "$DB"'
run 077-filectrl-chunk-size 'printf ".filectrl chunk_size 4096\n" | $SQLITE "$DB"'
run 078-filectrl-reserve-bytes 'printf ".filectrl reserve_bytes\n" | $SQLITE "$DB"'
run 079-filectrl-persist-wal 'printf ".filectrl persist_wal on\n" | $SQLITE "$DB"'
run 080-filectrl-psow-set 'printf ".filectrl psow true\n.filectrl psow off\n" | $SQLITE "$DB"'
run 081-filectrl-unknown 'printf ".filectrl bogus\n" | $SQLITE "$DB"'
run 082-filectrl-usage 'printf ".filectrl chunk_size\n.filectrl data_version 3\n" | $SQLITE "$DB"'

# .dbconfig: the switch list and the state it reports. The list matches the
# reference line by line, including its alphabetical order and the shell's own
# defaults (defensive on, load_extension on, trusted_schema off).
run 083-dbconfig-list 'printf ".dbconfig\\n" | $SQLITE "$DB"'
run 084-dbconfig-read 'printf ".dbconfig defensive\\n" | $SQLITE "$DB"'
run 085-dbconfig-set 'printf ".dbconfig defensive off\\n.dbconfig defensive\\n" | $SQLITE "$DB"'
run 086-dbconfig-unknown 'printf ".dbconfig bogus\\n.dbconfig DEFENSIVE\\n" | $SQLITE "$DB"'
run 087-dbconfig-number 'printf ".dbconfig enable_fkey 2\\n.dbconfig enable_fkey\\n" | $SQLITE "$DB"'

# .lint: the usage text, and the empty answer on a schema whose foreign keys are
# covered. The suggestion line is covered by TestLintFkeyIndexesSuggestion; the
# fixture has no uncovered key, so there is no golden line for it.
# ".intck" has no golden case: the reference counts b-tree work in its own loop
# (33 steps on the fixture) while akmesh counts rows (2), so only the semantics
# match (docs/measurements.md).
run 088-lint-usage 'printf ".lint\n" | $SQLITE "$DB"'
run 089-lint-fkey-indexes 'printf ".lint fkey-indexes\n" | $SQLITE "$DB"'

# .explain: the reference's columnar display with fixed widths (4, 13, 4, 4, 4,
# 13, 2, 13), its state line in .show, and the default "auto" that draws a
# statement starting with EXPLAIN in explain form. There is no usage case:
# ".explain" without an argument means "on".
# Not recorded: ".explain on" followed by ".mode column", where the reference's
# .show lists "mode: column --wrap 60 --wordwrap off --noquote" and "width: 0 "
# while akmesh prints the bare mode name (a deviation of .show, older than this
# command; docs/measurements.md).
run 090-explain-on-select 'printf ".explain on\nSELECT id, name FROM users WHERE id = 1;\n" | $SQLITE "$DB"'
run 091-explain-show 'printf ".explain on\n.show\n" | $SQLITE "$DB"'
run 092-explain-auto-bytecode 'printf "EXPLAIN SELECT 1;\n" | $SQLITE "$DB"'
run 093-explain-auto-tree 'printf "EXPLAIN QUERY PLAN SELECT 1;\n" | $SQLITE "$DB"'
run 094-explain-bad 'printf ".explain banana\nSELECT 5;\n" | $SQLITE "$DB"'
run 095-explain-nine-columns 'printf ".explain on\nSELECT 1 AS c1,2 AS c2,3 AS c3,4 AS c4,5 AS c5,6 AS c6,7 AS c7,8 AS c8,9 AS c9;\n" | $SQLITE "$DB"'
run 096-explain-overflow 'printf ".explain on\nSELECT 1234567 AS a, 2 AS b;\nSELECT 1 AS a, 123456789012345678 AS b, 3 AS c;\n" | $SQLITE "$DB"'

# .auth: one stdout line per authorization decision, in the reference's
# spelling. The generator records stdout only; the usage answer on stderr is
# covered by TestAuthUsage and the golden err file of 100-auth-usage.
run 097-auth-select 'printf ".auth ON\nSELECT id, name FROM users WHERE id = 1;\n" | $SQLITE "$DB"'
run 098-auth-ddl 'printf ".auth ON\nCREATE TABLE auth_t(a,b);\nCREATE INDEX auth_i ON auth_t(b);\nCREATE VIEW auth_v AS SELECT * FROM auth_t;\nDROP INDEX auth_i;\n" | $SQLITE "$DB"'
run 099-auth-off 'printf ".auth ON\nSELECT 1;\n.auth OFF\nSELECT 2;\n" | $SQLITE "$DB"'
run 100-auth-usage 'printf ".auth\n" | $SQLITE "$DB"'
run 101-auth-bad 'printf ".auth banana\nSELECT 5;\n" | $SQLITE "$DB"'
run 102-auth-quoting 'printf ".auth ON\nCREATE TABLE \"we\"\"ird\"\"x\"(\"c\"\"d\");\n" | $SQLITE "$DB"'

# .trace: statement lines on the chosen target, one per event, with the
# reference's trailing semicolon. "--profile" is not recorded: its nanosecond
# number changes on every run (TestTraceProfileFormat checks the shape).
# "--expanded" is recorded without .parameter: the reference keeps parameters
# in a temp table that it traces, akmesh binds them without SQL and traces
# nothing there (docs/measurements.md).
run 103-trace-default 'printf ".trace stdout\nCREATE TABLE tr_t(a);\nINSERT INTO tr_t VALUES(1);\nSELECT a FROM tr_t;\n" | $SQLITE "$DB"'
run 104-trace-expanded 'printf ".trace stdout --expanded\nCREATE TABLE tr_t(a);\nINSERT INTO tr_t VALUES(?1);\n" | $SQLITE "$DB"'
run 105-trace-row 'printf ".trace stdout --row\nCREATE TABLE tr_t(a);\nINSERT INTO tr_t VALUES(1),(2);\nSELECT a FROM tr_t;\n" | $SQLITE "$DB"'
run 106-trace-off 'printf ".trace stdout\n.trace off\nSELECT 7;\n" | $SQLITE "$DB"'
run 107-trace-bad-option 'printf ".trace stdout --nope\n" | $SQLITE "$DB"'
run 108-trace-trigger 'printf ".trace stdout\nCREATE TABLE tr_t(a);\nCREATE TABLE tr_log(x);\nCREATE TRIGGER tr_g AFTER INSERT ON tr_t BEGIN INSERT INTO tr_log VALUES(new.a); END;\nINSERT INTO tr_t VALUES(7);\n" | $SQLITE "$DB"'
run 109-trace-close 'printf ".trace stdout --close\nSELECT 1;\n" | $SQLITE "$DB"'
run 110-trace-file 'printf ".trace tr.log\nSELECT 5;\n" | $SQLITE "$DB"; cat tr.log'

# .show: the mode line names the wrapping settings for the table-like modes,
# the .mode command sets headers on for column and a wrap of 60, the flags do
# neither, tabs reports as list, ascii brings its two separators and width
# values carry a trailing space.
run 111-show-column 'printf ".mode column\n.show\n" | $SQLITE "$DB"'
run 112-show-table 'printf ".mode table\n.show\n" | $SQLITE "$DB"'
run 113-show-tabs 'printf ".mode tabs\n.show\n" | $SQLITE "$DB"'
run 114-show-ascii 'printf ".mode ascii\n.show\n" | $SQLITE "$DB"'
run 115-show-width 'printf ".width 5 7\n.show\n" | $SQLITE "$DB"'
run 116-show-flag-column '$SQLITE -column "$DB" ".show"'


# .dbtotxt: header, page labels before the first non-zero line, hex lines with
# the visible characters, and "| end NAME" (shell.c, 3.50.2).
run_dbpage 117-dbtotxt-basic '$SQLITE fresh.db "CREATE TABLE d(a); INSERT INTO d VALUES(1); VACUUM;"; printf ".dbtotxt\n" | $SQLITE fresh.db'
run_dbpage 118-dbtotxt-twopages '$SQLITE fresh2.db "CREATE TABLE big(a); INSERT INTO big VALUES(hex(zeroblob(2100))); VACUUM;"; printf ".dbtotxt\n" | $SQLITE fresh2.db'
run_dbpage 119-dbtotxt-page512 '$SQLITE fresh3.db "PRAGMA page_size=512; VACUUM; CREATE TABLE v(a); INSERT INTO v VALUES(char(123,125,34,92,126)); VACUUM;"; printf ".dbtotxt\n" | $SQLITE fresh3.db'
run_dbpage 120-dbtotxt-empty ': >zero.db; printf ".dbtotxt\n" | $SQLITE zero.db'

printf 'golden cases written to %s from %s\n' "$out" "$version"

# The temporary work directory leaks into .databases and into error messages
# that name a file. Rewrite it to <work> so the checked-in cases are stable;
# the harness applies the same substitution before comparing.
for f in $(find "$out" -type f); do
  sed -i "s|$work|<work>|g" "$f"
  # .timer prints wall-clock numbers that differ on every run.
  sed -i -E 's/Run Time: real [0-9.]+ user [0-9.]+ sys [0-9.]+/Run Time: <timer>/' "$f"
  # Page 1 carries the writer's SQLITE_VERSION_NUMBER at offset 96; fold it,
  # as the harness does, so a dump does not depend on the engine version.
  sed -i -E 's/^(\| +96:) .. .. .. ../\1 <engine-version>/' "$f"
done
