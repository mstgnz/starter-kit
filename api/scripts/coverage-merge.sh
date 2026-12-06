#!/usr/bin/env bash
# Merges Go cover profiles and prints statement coverage per package and in
# total. A block counts as covered when any profile covers it, so the unit run
# and the integration suites add up instead of averaging.
#
# Usage: coverage-merge.sh [--floor N] profile...
# With --floor the script exits 1 when the total is below N (a percentage).
set -euo pipefail

floor=""
if [ "${1:-}" = "--floor" ]; then
	floor="${2:?--floor needs a value}"
	shift 2
	# A non-number would compare as 0 and pass everything.
	if ! [[ "$floor" =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
		echo "coverage-merge: floor must be a number, got '$floor'" >&2
		exit 2
	fi
fi
if [ "$#" -lt 1 ]; then
	echo "usage: coverage-merge.sh [--floor N] profile..." >&2
	exit 2
fi
for f in "$@"; do
	[ -s "$f" ] || { echo "coverage-merge: missing or empty profile $f" >&2; exit 2; }
done

report=$(awk '
	/^mode:/ { next }
	{
		# file:startLine.startCol,endLine.endCol numStmts count
		stmts[$1] = $2
		if ($3 > 0) hit[$1] = 1
	}
	END {
		for (k in stmts) {
			file = k; sub(/:.*/, "", file)
			pkg = file; sub(/\/[^\/]*$/, "", pkg)
			pn[pkg] += stmts[k]; tn += stmts[k]
			if (k in hit) { ph[pkg] += stmts[k]; th += stmts[k] }
		}
		if (tn == 0) { print "TOTAL 0 0.0 0"; exit }
		for (p in pn) printf "%s %d %.1f\n", p, pn[p], 100 * ph[p] / pn[p]
		# Rounded for the reader, full precision for the floor check.
		printf "TOTAL %d %.1f %.6f\n", tn, 100 * th / tn, 100 * th / tn
	}' "$@")

stmts=$(echo "$report" | awk '$1 == "TOTAL" { print $2 }')
if [ "$stmts" = "0" ]; then
	echo "coverage-merge: the profiles hold no statements" >&2
	exit 2
fi
echo "$report" | { grep -v '^TOTAL' || true; } | sort | awk '{ printf "%-60s %7d stmts %6s%%\n", $1, $2, $3 }'
total=$(echo "$report" | awk '$1 == "TOTAL" { print $3 }')
exact=$(echo "$report" | awk '$1 == "TOTAL" { print $4 }')
echo "total: ${total}% of ${stmts} statements"

if [ -n "$floor" ]; then
	if awk -v t="$exact" -v f="$floor" 'BEGIN { exit !(t + 0 >= f + 0) }'; then
		echo "floor ${floor}%: ok"
	else
		echo "floor ${floor}%: FAILED (total ${exact}%)" >&2
		exit 1
	fi
fi
