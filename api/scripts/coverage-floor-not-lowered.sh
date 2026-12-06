#!/usr/bin/env bash
# Fails when api/.coverage-floor is lower than at the given base commit or ref.
# The floor only rises; CI runs this against the push's previous commit or the
# pull request's base.
#
# Usage (from api/): coverage-floor-not-lowered.sh <base-sha-or-ref>
set -euo pipefail

base="${1:-}"
if [ -z "$base" ] || [ "$base" = "0000000000000000000000000000000000000000" ]; then
	echo "coverage-floor: no base commit, nothing to compare"
	exit 0
fi

# A full checkout already holds the base; a shallow one fetches it.
if ! git cat-file -e "${base}^{commit}" 2>/dev/null; then
	git fetch --quiet --depth=1 origin "$base"
	base=FETCH_HEAD
fi
old=$(git show "${base}:api/.coverage-floor" 2>/dev/null || true)
new=$(cat .coverage-floor)
if [ -z "$old" ]; then
	echo "coverage-floor: the base has no floor file, nothing to compare"
	exit 0
fi
for v in "$old" "$new"; do
	if ! [[ "$v" =~ ^[0-9]+(\.[0-9]+)?$ ]]; then
		echo "coverage-floor: not a number: '$v'" >&2
		exit 2
	fi
done
if awk -v o="$old" -v n="$new" 'BEGIN { exit !(n + 0 >= o + 0) }'; then
	echo "coverage-floor: ${new} (base ${old}): ok"
else
	echo "coverage-floor: lowered from ${old} to ${new}; the floor is never lowered" >&2
	exit 1
fi
