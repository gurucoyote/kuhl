#!/bin/sh
# Keep the CDP transport identical in kuhl and suntoad without sharing a module.
#
#   scripts/cdp-sync.sh check [other-repo]   compare, write nothing
#   scripts/cdp-sync.sh pull  [other-repo]   take the other repository's files
#   scripts/cdp-sync.sh push  [other-repo]   send our files to the other one
#
# The files are COPIES.txt's list in each repository's transport directory.
# Both sides' COPIES.txt are rewritten after a pull or push, and the test
# TestCopiesAreMarked fails in either repository when a copy was edited without
# being carried over.
set -eu

REPO_ROOT=$(cd "$(dirname "$0")/.." && pwd)
if [ -d "$REPO_ROOT/internal/browser/cdp" ]; then
	LOCAL_DIR=internal/browser/cdp
	REMOTE_DIR=internal/render/cdp
	OTHER_NAME=suntoad
else
	LOCAL_DIR=internal/render/cdp
	REMOTE_DIR=internal/browser/cdp
	OTHER_NAME=kuhl
fi

# The other repository is a sibling checkout by default; KOPIE_OTHER names a
# different one. No absolute path in here: the script is public.
ACTION=${1:-check}
OTHER=${2:-${KOPIE_OTHER:-$(dirname "$REPO_ROOT")/$OTHER_NAME}}

SRC_DIR=$REPO_ROOT/$LOCAL_DIR
DST_DIR=$OTHER/$REMOTE_DIR

FILES=$(sed -n 's/^sha256  \([^ ]*\) .*/\1/p' "$SRC_DIR/COPIES.txt")
if [ -z "$FILES" ]; then
	echo "cdp-sync: no files listed in $SRC_DIR/COPIES.txt" >&2
	exit 2
fi

write_marker() {
	dir=$1
	other_name=$2
	{
		echo "# Transport files copied between repositories."
		echo "#"
		echo "# kuhl and suntoad each keep a copy of the CDP transport. They are not a"
		echo "# shared module on purpose: kuhl must not pull suntoad's dependencies"
		echo "# (tcell, pdfkit) into its module graph, and suntoad must not depend on kuhl."
		echo "#"
		echo "# The copies must stay identical. This file records what the copies looked"
		echo "# like when they last matched; TestCopiesAreMarked fails when a file here"
		echo "# was edited without being copied to the other repository."
		echo "#"
		echo "# Copy with scripts/cdp-sync.sh (pull, push or check; the other repository"
		echo "# is $other_name)."
		echo ""
		for f in $FILES; do
			printf 'sha256  %-11s %s\n' "$f" "$(sha256sum "$dir/$f" | cut -d' ' -f1)"
		done
	} >"$dir/COPIES.txt"
}

missing=0
for f in $FILES; do
	[ -f "$DST_DIR/$f" ] || missing=1
done

case "$ACTION" in
check)
	if [ "$missing" = 1 ]; then
		echo "cdp-sync: $DST_DIR has no copy to compare with" >&2
		exit 1
	fi
	rc=0
	for f in $FILES; do
		a=$(sha256sum "$SRC_DIR/$f" | cut -d' ' -f1)
		b=$(sha256sum "$DST_DIR/$f" | cut -d' ' -f1)
		if [ "$a" = "$b" ]; then
			echo "same   $f"
		else
			echo "different $f  $a != $b"
			rc=1
		fi
	done
	exit $rc
	;;
pull)
	if [ "$missing" = 1 ]; then
		echo "cdp-sync: $DST_DIR has no copy to pull from" >&2
		exit 1
	fi
	for f in $FILES; do
		cp "$DST_DIR/$f" "$SRC_DIR/$f"
	done
	write_marker "$SRC_DIR" "$OTHER_NAME"
	write_marker "$DST_DIR" "$(basename "$REPO_ROOT")"
	echo "pulled $(echo $FILES | wc -w) files from $DST_DIR"
	;;
push)
	for f in $FILES; do
		cp "$SRC_DIR/$f" "$DST_DIR/$f"
	done
	write_marker "$SRC_DIR" "$OTHER_NAME"
	write_marker "$DST_DIR" "$(basename "$REPO_ROOT")"
	echo "pushed $(echo $FILES | wc -w) files to $DST_DIR"
	;;
*)
	echo "usage: $0 check|pull|push [other-repo]" >&2
	exit 2
	;;
esac
