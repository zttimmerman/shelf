#!/usr/bin/env bash
# check-lint-gates.sh proves that each lint gate in .golangci.yml fails when it
# should, and checks the pins and suppressions that lint alone cannot see.
#
# Each deploy/ci/lint-fixtures/*.go.txt starts with a header line:
#   // lint-gate: target=<path in repo> expect=<linter|pass|nolint-check> [setup=unlisted-module] [match=<text>]
# match= comes last and takes the rest of the line, spaces included.
# For each fixture the script copies the module to a fresh temp dir, drops the
# fixture in at <target>, and runs `golangci-lint run`. A linter fixture must
# make golangci-lint exit non-zero with one issue line that starts with the
# target path, ends with "(<linter>)" and holds the match text; a `pass`
# fixture must lint clean; a `nolint-check` fixture must fail the nolint check
# below.
#
# It is a shell script, not a Go test: running golangci-lint from Go needs
# os/exec, which INV-02 bans.
#
# Every case runs, even after a FAIL; the script exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
fixtures="$repo/deploy/ci/lint-fixtures"
lint=${GOLANGCI_LINT:-golangci-lint}
fails=0

ok()   { printf 'ok   %s\n' "$*"; }
fail() { printf 'FAIL %s\n' "$*"; fails=$((fails + 1)); }

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-lint-gates.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
trap 'rm -rf "$work"' EXIT

# nolint_check DIR: fail on any //nolint that is bare, names all, or names
# forbidigo or depguard. Those two gates carry the invariants and are never
# suppressed in code; an exception needs an ADR and a config change.
nolint_check() {
	local dir=$1 hits
	hits=$(grep -rnE --include='*.go' '//[[:space:]]*nolint([^:a-z]|:[^/]*\b(all|forbidigo|depguard)\b|$)' "$dir" || true)
	if [[ -n $hits ]]; then
		printf '%s\n' "$hits" | sed "s|^$dir/||"
		return 1
	fi
	return 0
}

# --- Pins -------------------------------------------------------------------

pin_sum=(
	'github.com/pelletier/go-toml/v2 v2.4.3 h1:GTRvJQutkOSftxIFD5xw9aepkYNuPWmVJpffdDPYVpY='
	'github.com/pelletier/go-toml/v2 v2.4.3/go.mod h1:2gIqNv+qfxSVS7cM2xJQKtLSTLUE9V8t9Stt+h56mCY='
)
for line in "${pin_sum[@]}"; do
	if grep -qxF "$line" "$repo/go.sum"; then
		ok "go.sum pin: $line"
	else
		fail "go.sum lacks the TOML parser ADR line: $line"
	fi
done
if [[ $(grep -cvE '^[[:space:]]*$' "$repo/go.sum") -eq 2 ]]; then
	ok "go.sum holds only the two pinned lines"
else
	fail "go.sum holds lines beyond the TOML parser ADR pin"
fi

if grep -qxE 'require github\.com/pelletier/go-toml/v2 v2\.4\.3' "$repo/go.mod"; then
	ok "go.mod requires github.com/pelletier/go-toml/v2 v2.4.3"
else
	fail "go.mod does not require exactly github.com/pelletier/go-toml/v2 v2.4.3"
fi

if mods=$(cd "$repo" && GOWORK=off GOFLAGS=-mod=readonly go list -m all 2>&1); then
	want=$'github.com/zttimmerman/shelf\ngithub.com/pelletier/go-toml/v2 v2.4.3'
	if [[ $mods == "$want" ]]; then
		ok "go list -m all: only shelf and go-toml v2.4.3"
	else
		fail "go list -m all lists other modules:"$'\n'"$mods"
	fi
else
	fail "go list -m all: $mods"
fi

# The strict depguard allow list: $gostd, Shelf itself, and go-toml only.
allow=$(awk '
	/^        main:/ { inmain = 1; next }
	inmain && /^        [a-z]/ { inmain = 0 }
	inmain && /^          allow:/ { inallow = 1; next }
	inallow && /^            - / { sub(/^            - /, ""); print; next }
	inallow && !/^[[:space:]]*#/ { inallow = 0 }
' "$repo/.golangci.yml")
want_allow=$'$gostd\ngithub.com/zttimmerman/shelf\ngithub.com/pelletier/go-toml/v2'
if [[ $allow == "$want_allow" ]]; then
	ok "depguard allow list: \$gostd, shelf, github.com/pelletier/go-toml/v2"
else
	fail "depguard allow list is not exactly \$gostd, shelf and go-toml:"$'\n'"$allow"
fi

# --- Suppressions in the real tree -----------------------------------------

if out=$(nolint_check "$repo"); then
	ok "no bare //nolint and none naming all, forbidigo or depguard"
else
	fail "forbidden //nolint in the tree:"$'\n'"$out"
fi

# --- Fixtures ---------------------------------------------------------------

base="$work/base"
mkdir -p "$base"
for p in go.mod go.sum .golangci.yml cmd internal web; do
	if [[ -e "$repo/$p" ]]; then
		cp -a "$repo/$p" "$base/"
	fi
done

# The clean copy must lint clean, or every "must fail" case below is moot.
if out=$(cd "$base" && "$lint" run ./... 2>&1); then
	ok "clean tree lints clean"
else
	fail "clean tree does not lint clean:"$'\n'"$out"
fi

shopt -s nullglob
cases=("$fixtures"/*.go.txt)
if [[ ${#cases[@]} -eq 0 ]]; then
	fail "no fixtures in $fixtures"
fi

for fx in "${cases[@]}"; do
	name=$(basename "$fx" .go.txt)
	header=$(head -n 1 "$fx")
	target=$(sed -nE 's/.*[[:space:]]target=([^[:space:]]+).*/\1/p' <<<"$header")
	expect=$(sed -nE 's/.*[[:space:]]expect=([^[:space:]]+).*/\1/p' <<<"$header")
	setup=$(sed -nE 's/.*[[:space:]]setup=([^[:space:]]+).*/\1/p' <<<"$header")
	match=$(sed -nE 's/.*[[:space:]]match=(.*)$/\1/p' <<<"$header")
	if [[ $header != '// lint-gate: '* || -z $target || -z $expect || $target == *..* || $target == /* ]]; then
		fail "$name: bad header: $header"
		continue
	fi

	dir="$work/case-$name"
	cp -a "$base" "$dir"
	mkdir -p "$dir/$(dirname "$target")"
	cp "$fx" "$dir/$target"

	case $setup in
	'') ;;
	unlisted-module)
		# A local module, so the case needs no network.
		mkdir -p "$dir/_unlisted"
		printf 'module example.com/unlisted\n\ngo 1.21\n' >"$dir/_unlisted/go.mod"
		printf 'package unlisted\n\nconst Name = "unlisted"\n' >"$dir/_unlisted/unlisted.go"
		printf '\nrequire example.com/unlisted v0.0.0\n\nreplace example.com/unlisted => ./_unlisted\n' >>"$dir/go.mod"
		;;
	*)
		fail "$name: unknown setup $setup"
		continue
		;;
	esac

	if [[ $expect == nolint-check ]]; then
		if out=$(nolint_check "$dir"); then
			fail "$name: nolint check passed; expected it to refuse the //nolint"
		else
			ok "$name: nolint check refused it"
		fi
		continue
	fi

	out=$(cd "$dir" && "$lint" run ./... 2>&1)
	code=$?
	if [[ $expect == pass ]]; then
		if [[ $code -eq 0 ]]; then
			ok "$name: lint passes as expected"
		else
			fail "$name: expected lint to pass, exit $code:"$'\n'"$out"
		fi
	elif [[ $code -eq 0 ]]; then
		fail "$name: lint passed; expected $expect to fail"
	elif with=${match:+" with \"$match\""}; awk -v t="$target:" -v e="($expect)" -v m="$match" '
		index($0, t) == 1 && substr($0, length($0) - length(e) + 1) == e && index($0, m) { found = 1 }
		END { exit !found }' <<<"$out"; then
		ok "$name: $expect fails$with (exit $code)"
	else
		fail "$name: exit $code, but no $expect issue$with on a $target line:"$'\n'"$out"
	fi
done

if [[ $fails -ne 0 ]]; then
	printf '%d check(s) FAILED\n' "$fails"
	exit 1
fi
echo "all lint gate checks ok"
