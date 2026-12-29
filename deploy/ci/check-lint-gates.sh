#!/usr/bin/env bash
# check-lint-gates.sh proves that each lint gate in .golangci.yml fails when it
# should, and checks what lint alone cannot see: the gate-config pin, the
# pin on the one file with raw syscalls, the dependency pins
# (deploy/ci/pins.txt, for go.mod, go.sum, the Dockerfiles and the workflows),
# and the repo tree (files, directives, imports and suppressions that build tags
# or odd paths would hide from lint).
# docs/ci-gates.md lists every check. Changes to this script, its fixtures,
# pins.txt or .golangci.yml need the author's review.
#
# Each deploy/ci/lint-fixtures/*.go.txt starts with a header line:
#   // lint-gate: target=<path in repo> expect=<what> [setup=unlisted-module] [match=<text>]
# match= comes last and takes the rest of the line, spaces included. It is
# required for every expect except pass.
# For each fixture the script copies the module to a fresh temp dir, drops the
# fixture in at <target>, and runs the check that expect names:
#   expect=<linter>   `golangci-lint run -c .golangci.yml` must exit 1, with no
#                     typecheck issue and one issue line that starts with the
#                     target path, ends with "(<linter>)" and holds the match
#                     text.
#   expect=pass       lint must pass.
#   expect=tree-check the repo-tree checks must fail, on a FAIL line holding the
#                     target path and the match text.
#   expect=pins-check the dependency-pin checks must fail the same way.
#   expect=standin-check the stand-in module's checks must fail the same way.
# For the three -check values the header line is dropped, so the target gets
# only the lines after it (a go.mod or go.sum fixture is then exact).
# A lint fixture under deploy/dev/standin/ is linted in that module, with the
# same .golangci.yml.
#
# It is a shell script, not a Go test: running golangci-lint from Go needs
# os/exec, which INV-02 bans.
#
# Every check runs, even after a FAIL; the script exits non-zero on any FAIL.
set -uo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
fixtures="$repo/deploy/ci/lint-fixtures"
lint=${GOLANGCI_LINT:-golangci-lint}
fails=0

# SHA-256 of .golangci.yml. Every rule, exclusion and setting in it is a gate,
# so any edit must update this hash, and that change needs the author's review.
golangci_sha256=95cbde635908a0e414f975cd40d955d5bb282d57b23c796c979b14cc521c2b05

# The one file that may import unsafe and make raw syscalls (Landlock ADR), and
# its SHA-256. Lint's exclusions for it go by path, so this hash is what keeps
# other code out of it: any edit must update it, and needs the author's review.
raw_syscall_file=internal/fsroot/landlock_syscall.go
raw_syscall_sha256=ade3a2ed87173d1fa036fb72ab2f442da5a5f21f9696eae257f5a00de02e085d

# The Landlock ADR's probe: a module and a Dockerfile that are never shipped.
landlock_probe=_bmad-output/initiative-shelf-v1/decision-record-landlock/probe

# Directories holding a separate Go module, which the Shelf module cannot
# import (go.mod allows no replace). Their files are skipped by the tree
# checks; any other nested go.mod fails.
nested_modules=(
	"$landlock_probe"
	deploy/dev/standin
)

# The development identity stand-in's module. It is never part of a release, but
# it is built and run, so standin_check and lint cover it too.
standin=deploy/dev/standin

# //go:build or // +build lines allowed in Shelf's own code, as
# "<path>: <line text>". None today: lint sees every file only while no file
# is behind a build constraint.
build_tag_allow=()

# Imports banned in every file, whatever its build tags or file name suffix.
# Only raw_syscall_file may import unsafe.
banned_imports=(os/exec plugin unsafe net/http/cgi go/build go/importer text/template)

# Known GOOS and GOARCH values (go/build's syslist). A file name suffix with any
# of these other than linux/amd64 hides the file from lint.
known_os=" aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos "
known_arch=" 386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x sparc sparc64 wasm "

# Inside a check function, ok and fail print a line; fail also marks the
# check failed through the caller's local _bad.
ok()   { printf 'ok   %s\n' "$*"; }
fail() { printf 'FAIL %s\n' "$*"; _bad=1; }

# run_check LABEL CMD...: run a check function, print its lines and count its
# FAIL lines. A non-zero exit with no FAIL line also counts as a FAIL.
run_check() {
	local label=$1 out code n
	shift
	out=$("$@" 2>&1)
	code=$?
	[[ -n $out ]] && printf '%s\n' "$out"
	n=$(grep -c '^FAIL' <<<"$out")
	fails=$((fails + n))
	if [[ $code -ne 0 && $n -eq 0 ]]; then
		printf 'FAIL %s: exited %d without a FAIL line\n' "$label" "$code"
		fails=$((fails + 1))
	fi
}

work=$(mktemp -d "${TMPDIR:-/tmp}/shelf-lint-gates.XXXXXX") || { echo "FAIL mktemp"; exit 1; }
trap 'rm -rf "$work"' EXIT

# list_files DIR MODE: NUL-separated paths, relative to DIR, of its regular
# files. MODE git: tracked plus untracked files not ignored (what a commit
# would hold). MODE find: every file (for fixture copies, which are not repos).
list_files() {
	local dir=$1 mode=$2 f
	local -a raw=()
	if [[ $mode == git ]]; then
		mapfile -d '' raw < <(git -C "$dir" ls-files -z --cached --others --exclude-standard) || return 1
		git -C "$dir" rev-parse --git-dir >/dev/null 2>&1 || return 1
	else
		mapfile -d '' raw < <(cd "$dir" && find . -type f -not -path './.git/*' -print0 | sed -z 's|^\./||')
	fi
	for f in "${raw[@]}"; do
		[[ -f $dir/$f ]] && printf '%s\0' "$f"
	done
	return 0
}

# --- Gate-config pin -------------------------------------------------------

config_pin_check() {
	local _bad=0 sum
	sum=$(sha256sum "$repo/.golangci.yml" | cut -d' ' -f1)
	if [[ $sum == "$golangci_sha256" ]]; then
		ok ".golangci.yml matches its pinned SHA-256"
	else
		fail ".golangci.yml SHA-256 is $sum, pinned $golangci_sha256: a lint-gate change must update golangci_sha256 in deploy/ci/check-lint-gates.sh, and needs the author's review"
	fi
	return $_bad
}

# --- Dependency pins (deploy/ci/pins.txt) ----------------------------------

# workflows_check DIR: every workflow installs the pinned Go, every tool and
# action has an exact version, and these and the GO* settings are the same
# everywhere. Uses _bad and go_pin of pins_check.
workflows_check() {
	local dir=$1 before=$_bad f line n go_lines setups versions key value
	local -a files=()
	local -A seen=() seen_in=()
	local re_go='^[[:space:]]*GO_VERSION: (.*)$'
	local re_use='^[[:space:]]*go-version: \$\{\{ env\.GO_VERSION \}\}$'
	local re_tool='^[[:space:]]*([A-Z0-9_]+_VERSION): (v[0-9]+\.[0-9]+\.[0-9]+)$'
	local re_action='^[[:space:]]*(- )?uses: ([A-Za-z0-9-]+/[A-Za-z0-9._/-]+)@([0-9a-f]{40})([[:space:]]+#.*)?$'
	local re_env='^[[:space:]]*(GO[A-Z0-9]*): (.*)$'
	local re_install='^[[:space:]]*run: go install "[A-Za-z0-9._/-]+@\$\{[A-Z0-9_]+_VERSION\}"$'
	# Anything that looks like one of these but is not in the form above fails.
	local re_any_tool='_VERSION["'\'']?[[:space:]]*:' re_any_action='uses["'\'']?[[:space:]]*:'
	local re_any_install='go[[:space:]]+install' re_fetch='go[[:space:]]+(get([[:space:]]|$)|run[[:space:]].*@)'
	local re_image='(^|[^A-Za-z0-9_-])(container|services)["'\'']?[[:space:]]*:'
	mapfile -t files < <(cd "$dir" && find .github/workflows -type f \( -name '*.yml' -o -name '*.yaml' \) | LC_ALL=C sort)
	if [[ ${#files[@]} -eq 0 ]]; then
		fail ".github/workflows: no workflow found"
		return
	fi
	for f in "${files[@]}"; do
		n=0 go_lines=0 setups=0 versions=0
		while IFS= read -r line || [[ -n $line ]]; do
			n=$((n + 1)) key=''
			[[ ! $line =~ ^[[:space:]]*# ]] || continue
			if [[ $line =~ $re_go ]]; then
				go_lines=$((go_lines + 1))
				[[ ${BASH_REMATCH[1]} == "\"$go_pin\"" ]] ||
					fail "$f:$n: GO_VERSION is ${BASH_REMATCH[1]}, not the pinned Go \"$go_pin\""
			elif [[ $line =~ $re_use ]]; then
				versions=$((versions + 1))
			elif [[ $line == *GO_VERSION* || $line == *go-version* ]]; then
				fail "$f:$n: the Go version comes only from the workflow's one GO_VERSION: $line"
			elif [[ $line =~ $re_tool || $line =~ $re_env ]]; then
				key=${BASH_REMATCH[1]} value=${BASH_REMATCH[2]}
			elif [[ $line =~ $re_action ]]; then
				key=${BASH_REMATCH[2],,} value=${BASH_REMATCH[3]}
				[[ $key != actions/setup-go ]] || setups=$((setups + 1))
			elif [[ $line =~ $re_any_tool ]]; then
				fail "$f:$n: the version of a tool is not an exact vX.Y.Z: $line"
			elif [[ $line =~ $re_any_action ]]; then
				fail "$f:$n: an action is not OWNER/REPO@<commit SHA>: $line"
			elif [[ $line =~ $re_any_install && ! $line =~ $re_install ]]; then
				fail "$f:$n: want only 'run: go install \"PACKAGE@\${NAME_VERSION}\"': $line"
			elif [[ $line =~ $re_fetch ]]; then
				fail "$f:$n: go get, and go run of another module, are not allowed: $line"
			elif [[ $line =~ $re_image ]]; then
				fail "$f:$n: a container or service image is not allowed: $line"
			fi
			[[ -n $key ]] || continue
			if [[ ! -v seen[$key] ]]; then
				seen[$key]=$value seen_in[$key]=$f
			elif [[ ${seen[$key]} != "$value" ]]; then
				fail "$f:$n: $key is $value, but ${seen[$key]} in ${seen_in[$key]}"
			fi
		done <"$dir/$f"
		[[ $setups -eq $versions ]] || fail "$f: $setups setup-go steps, but $versions with a go-version"
		[[ $go_lines -le 1 && ($setups -eq 0 || $go_lines -eq 1) ]] || fail "$f: want one GO_VERSION, found $go_lines"
	done
	[[ $_bad -ne $before ]] || ok "workflows: Go $go_pin, and one exact version of each tool and action"
}

# instruction_check FILE LINE TEXT: one Dockerfile instruction, continuation
# lines joined. Only the forms listed here pass, so a new way to bring something
# into an image fails until it is added, instead of being guessed at. Uses _bad,
# go_pin, downloads, used, stages, golang and golang_in of its callers.
instruction_check() {
	local at="$1:$2" file=$1 text=$3 inst args name word addr
	local -a words=() parts=()
	local re_from='^([^[:space:]]+)([[:space:]]+[Aa][Ss][[:space:]]+([A-Za-z0-9._-]+))?[[:space:]]*$'
	local re_get='(^|&&)[[:space:]]*curl -fsSL -o ([A-Za-z0-9._/-]+) (https://[A-Za-z0-9._/:%+-]+)[[:space:]]+&& echo "([0-9a-f]{64})  ([A-Za-z0-9._/-]+)" \| sha256sum -c -[[:space:]]*(&&|$)'
	local re_pinned='^[a-z0-9._/:-]+@sha256:[0-9a-f]{64}$'
	read -r inst args <<<"$text"
	case ${inst^^} in
	WORKDIR | USER | ENTRYPOINT) ;;
	FROM)
		if [[ ! $args =~ $re_from ]]; then
			fail "$at: FROM not in the form 'IMAGE [AS NAME]': $args"
			return
		fi
		name=${BASH_REMATCH[1]} word=${BASH_REMATCH[3]}
		if [[ $name != scratch && ! -v stages[${name,,}] ]]; then
			[[ $name =~ $re_pinned ]] || fail "$at: base image not pinned by digest: $name"
			if [[ $name == *golang* ]]; then
				[[ $name == "golang:$go_pin@"* || $name == "golang:$go_pin-"* ]] ||
					fail "$at: base image is not the pinned Go $go_pin: $name"
				if [[ -z $golang ]]; then
					golang=$name golang_in=$file
				elif [[ $name != "$golang" ]]; then
					fail "$at: base image differs from the one in $golang_in: $name"
				fi
			fi
		fi
		[[ -z $word ]] || stages[${word,,}]=1
		;;
	COPY)
		read -ra words <<<"$args"
		for word in "${words[@]}"; do
			case $word in
			--from=*)
				name=${word#--from=}
				[[ -n $name && -v stages[${name,,}] ]] || fail "$at: COPY from something other than a stage of this file: $args"
				;;
			--* | *'<<'*) fail "$at: COPY with $word is not allowed: $args" ;;
			esac
		done
		;;
	RUN)
		while [[ $args =~ $re_get ]]; do
			addr=${BASH_REMATCH[3]}
			if [[ ${BASH_REMATCH[5]} != "${BASH_REMATCH[2]}" ]]; then
				fail "$at: the checksum is for ${BASH_REMATCH[5]}, but the download is ${BASH_REMATCH[2]}"
			fi
			if [[ ! -v downloads[$addr] ]]; then
				fail "$at: download not in pins.txt: $addr"
			else
				used[$addr]=1
				[[ ${BASH_REMATCH[4]} == "${downloads[$addr]}" ]] ||
					fail "$at: checksum ${BASH_REMATCH[4]} is not the pinned ${downloads[$addr]} for $addr"
			fi
			args=${args/"${BASH_REMATCH[0]}"/"${BASH_REMATCH[1]} true ${BASH_REMATCH[6]}"}
		done
		# Only the options in use: others can run a program (go build -toolexec,
		# tar -I, --to-command, --checkpoint-action).
		mapfile -t parts <<<"${args//&&/$'\n'}"
		for word in "${parts[@]}"; do
			read -r word <<<"$word"
			while [[ $word =~ ^(CGO_ENABLED=0|GOWORK=off|GOTOOLCHAIN=local)[[:space:]]+(.*)$ ]]; do word=${BASH_REMATCH[2]}; done
			case $word in
			*[\;\|\&\<\>\`\$]*) ;;
			'go build '* | 'tar -xzf '*)
				read -ra words <<<"${word#tar -xzf }"
				for name in "${words[@]}"; do
					case $name in
					-trimpath | -o | -C | --strip-components=[0-9] | --no-same-owner) ;;
					-* | *[\"\'\\]*) fail "$at: option not allowed: $name" ;;
					esac
				done
				continue
				;;
			true | 'go mod download' | 'deploy/ci/build-release.sh '*) continue ;;
			'mkdir '* | 'chmod '* | 'chown '* | 'cp '*) continue ;;
			esac
			fail "$at: command not allowed: $word (a download is: curl -fsSL -o FILE ADDRESS && echo \"SHA256  FILE\" | sha256sum -c -, with its pin in pins.txt)"
		done
		;;
	*) fail "$at: instruction not allowed: $text" ;;
	esac
}

# dockerfiles_check DIR MODE: every Dockerfile that builds something we run uses
# the pinned Go and brings in only pinned downloads. Uses _bad, go_pin and
# downloads of pins_check. MODE is as for list_files.
dockerfiles_check() {
	local dir=$1 before=$_bad f line n at text golang='' golang_in=''
	local -a all=() files=()
	local -A used=() stages=()
	mapfile -d '' all < <(list_files "$dir" "$2")
	for f in "${all[@]}"; do
		[[ $f != "$landlock_probe"/* ]] || continue
		[[ ${f##*/} != *[Dd]ockerfile* && ${f##*/} != *[Cc]ontainerfile* ]] || files+=("$f")
	done
	for f in deploy/Dockerfile "$standin/Dockerfile"; do
		[[ -f $dir/$f ]] || fail "$f: missing"
	done
	for f in "${files[@]}"; do
		n=0 at=0 text='' stages=()
		while IFS= read -r line || [[ -n $line ]]; do
			n=$((n + 1))
			if [[ $line =~ ^[[:space:]]*# ]]; then
				# Docker drops comments, even between continuation lines, but
				# reads its own directives from them.
				[[ ! $line =~ ^[[:space:]]*#[[:space:]]*[A-Za-z]+[[:space:]]*= ]] || fail "$f:$n: parser directive not allowed: $line"
				continue
			fi
			[[ -n $text ]] || at=$n
			if [[ $line =~ \\[[:space:]]*$ ]]; then
				text+=${line%\\*}
				continue
			fi
			text+=$line
			[[ ! $text =~ [^[:space:]] ]] || instruction_check "$f" "$at" "$text"
			text=''
		done <"$dir/$f"
		[[ -z $text ]] || fail "$f:$at: the last line continues: $text"
	done
	for f in "${!downloads[@]}"; do
		[[ -v used[$f] ]] || fail "deploy/ci/pins.txt: no Dockerfile uses the pinned download $f"
	done
	[[ $_bad -ne $before ]] || ok "Dockerfiles: Go $go_pin, and only the ${#downloads[@]} pinned download(s): ${files[*]}"
}

# pins_check DIR MODE: MODE is as for list_files.
pins_check() {
	local dir=$1 _bad=0 line word go_pin='' mods want_list got_first
	local -a req_pins=() sum_pins=() direct=()
	local -A req_seen=() downloads=()
	local re_download='^download ([0-9a-f]{64}) (https://[A-Za-z0-9._/:%+-]+)$'
	local pins=$dir/deploy/ci/pins.txt
	if [[ ! -f $pins ]]; then
		fail "deploy/ci/pins.txt: missing"
		return 1
	fi
	while IFS= read -r line || [[ -n $line ]]; do
		case $line in
		'' | '#'*) ;;
		'go '*)
			if [[ -n $go_pin ]]; then fail "pins.txt: more than one go line"; fi
			go_pin=${line#go }
			;;
		'require '*)
			line=${line#require }
			req_pins+=("$line")
			[[ $line != *'// indirect' ]] && direct+=("${line%% *}")
			;;
		'sum '*) sum_pins+=("${line#sum }") ;;
		'download '*)
			if [[ ! $line =~ $re_download ]]; then
				fail "deploy/ci/pins.txt: want 'download <sha256> <https address>': $line"
			elif [[ -v downloads[${BASH_REMATCH[2]}] ]]; then
				fail "deploy/ci/pins.txt: more than one pin for ${BASH_REMATCH[2]}"
			else
				downloads[${BASH_REMATCH[2]}]=${BASH_REMATCH[1]}
			fi
			;;
		*) fail "pins.txt: unrecognized line: $line" ;;
		esac
	done <"$pins"
	[[ -n $go_pin ]] || fail "pins.txt: no go line"

	# go.sum holds exactly the pinned lines.
	local got want
	got=$(LC_ALL=C sort "$dir/go.sum")
	want=$(printf '%s\n' "${sum_pins[@]}" | LC_ALL=C sort)
	if [[ $got == "$want" ]]; then
		ok "go.sum holds exactly the ${#sum_pins[@]} lines in pins.txt"
	else
		while IFS= read -r line; do
			[[ -n $line ]] && fail "go.sum: line not in pins.txt: $line"
		done < <(LC_ALL=C comm -23 <(printf '%s\n' "$got") <(printf '%s\n' "$want"))
		while IFS= read -r line; do
			[[ -n $line ]] && fail "go.sum: lacks pinned line: $line"
		done < <(LC_ALL=C comm -13 <(printf '%s\n' "$got") <(printf '%s\n' "$want"))
		if [[ $(LC_ALL=C sort -u <<<"$got" | wc -l) -ne $(wc -l <<<"$got") ]]; then
			fail "go.sum: duplicate lines"
		fi
		[[ $_bad -eq 1 ]] || fail "go.sum: does not match pins.txt"
	fi

	# go.mod holds exactly the module line, the pinned go line and the pinned
	# requires, in either single-line or block form.
	local inblock=0 module_seen=0 go_seen=0 n=0 r
	for r in "${req_pins[@]}"; do req_seen[$r]=0; done
	while IFS= read -r line || [[ -n $line ]]; do
		n=$((n + 1))
		# Collapse runs of blanks so tabs and spaces compare alike.
		line=$(sed -E 's/[[:space:]]+/ /g; s/^ //; s/ $//' <<<"$line")
		word=${line%% *}
		if [[ -z $line ]]; then
			continue
		elif [[ $inblock -eq 1 ]]; then
			if [[ $line == ')' ]]; then
				inblock=0
			elif [[ -v req_seen[$line] ]]; then
				req_seen[$line]=$((req_seen[$line] + 1))
			else
				fail "go.mod:$n: require not in pins.txt: $line"
			fi
		elif [[ $line == 'module github.com/zttimmerman/shelf' ]]; then
			module_seen=$((module_seen + 1))
		elif [[ $line == "go $go_pin" ]]; then
			go_seen=$((go_seen + 1))
		elif [[ $line == 'require (' ]]; then
			inblock=1
		elif [[ $word == require && -v req_seen[${line#require }] ]]; then
			req_seen[${line#require }]=$((req_seen[${line#require }] + 1))
		else
			case $word in
			toolchain | godebug | replace | exclude | retract | tool | ignore)
				fail "go.mod:$n: $word directive is not allowed: $line" ;;
			go) fail "go.mod:$n: go line is not the pinned 'go $go_pin': $line" ;;
			require) fail "go.mod:$n: require not in pins.txt: $line" ;;
			*) fail "go.mod:$n: unexpected line: $line" ;;
			esac
		fi
	done <"$dir/go.mod"
	[[ $inblock -eq 0 ]] || fail "go.mod: unclosed block"
	[[ $module_seen -eq 1 ]] || fail "go.mod: want exactly one 'module github.com/zttimmerman/shelf' line, found $module_seen"
	[[ $go_seen -eq 1 ]] || fail "go.mod: want exactly one 'go $go_pin' line, found $go_seen"
	for r in "${req_pins[@]}"; do
		[[ ${req_seen[$r]} -eq 1 ]] || fail "go.mod: want pinned 'require $r' once, found ${req_seen[$r]}"
	done
	[[ $_bad -eq 1 ]] || ok "go.mod: exactly the module line, 'go $go_pin' and the pinned requires"

	# The module graph is Shelf plus the pinned modules, nothing else.
	if mods=$(cd "$dir" && GOWORK=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local go list -m all 2>&1); then
		got_first=$(head -n 1 <<<"$mods")
		got=$(tail -n +2 <<<"$mods" | LC_ALL=C sort)
		want_list=$(for r in "${req_pins[@]}"; do printf '%s\n' "${r%% // indirect}"; done | LC_ALL=C sort)
		if [[ $got_first == github.com/zttimmerman/shelf && $got == "$want_list" ]]; then
			ok "go list -m all: only shelf and the pinned modules"
		else
			fail "go.mod: go list -m all lists other modules:"$'\n'"$mods"
		fi
	else
		fail "go.mod: go list -m all: $mods"
	fi

	# The strict depguard allow list: $gostd, Shelf itself and the direct
	# pinned modules.
	local allow want_allow
	allow=$(awk '
		/^        main:/ { inmain = 1; next }
		inmain && /^        [a-z]/ { inmain = 0 }
		inmain && /^          allow:/ { inallow = 1; next }
		inallow && /^            - / { sub(/^            - /, ""); print; next }
		inallow && !/^[[:space:]]*#/ { inallow = 0 }
	' "$dir/.golangci.yml" | LC_ALL=C sort)
	want_allow=$(printf '%s\n' "\$gostd" github.com/zttimmerman/shelf "${direct[@]}" | LC_ALL=C sort)
	if [[ $allow == "$want_allow" ]]; then
		ok "depguard allow list: \$gostd, shelf and the direct modules in pins.txt"
	else
		fail ".golangci.yml: depguard allow list is not exactly \$gostd, shelf and the direct modules in pins.txt:"$'\n'"$allow"
	fi

	dockerfiles_check "$dir" "$2"
	workflows_check "$dir"
	return $_bad
}

# --- Repo tree ---------------------------------------------------------------

# tree_check DIR MODE: files, directives, imports and suppressions.
tree_check() {
	local dir=$1 mode=$2 _bad=0 f m d hit code skip name stem
	local -a all=() gofiles=() parts=()
	if ! list_files "$dir" "$mode" >"$work/list"; then
		fail "tree: cannot list files in $dir ($mode)"
		return 1
	fi
	mapfile -d '' all <"$work/list"

	# Nested modules.
	for f in "${all[@]}"; do
		case $f in
		go.mod) ;;
		*/go.mod)
			d=${f%/go.mod} skip=0
			for m in "${nested_modules[@]}"; do [[ $d == "$m" ]] && skip=1; done
			if [[ $skip -eq 1 ]]; then
				ok "tree: $d is an allowlisted nested module, not part of Shelf; its files are skipped"
			else
				fail "$f: a nested module that is not in check-lint-gates.sh's nested_modules"
			fi
			;;
		go.work | */go.work | go.work.sum | */go.work.sum) fail "$f: go.work files are not allowed" ;;
		esac
	done

	# Shelf's own files: everything outside the allowlisted nested modules.
	local -a own=()
	for f in "${all[@]}"; do
		skip=0
		for m in "${nested_modules[@]}"; do [[ $f == "$m/"* ]] && skip=1; done
		[[ $skip -eq 1 ]] || own+=("$f")
	done
	for f in "${own[@]}"; do
		[[ $f == *.go ]] && gofiles+=("$f")
	done
	if [[ ${#gofiles[@]} -eq 0 ]]; then
		fail "tree: no .go files found in $dir"
		return 1
	fi

	# vendor/ switches the build to source that go mod verify never checks.
	local v=0
	for f in "${own[@]}"; do
		if [[ $f == vendor/* ]]; then fail "$f: a vendor directory is not allowed"; v=1; break; fi
	done
	if [[ $v -eq 0 && -e $dir/vendor ]]; then fail "vendor/: a vendor directory is not allowed"; v=1; fi
	[[ $v -eq 1 ]] || ok "tree: no vendor directory"

	# Assembly, objects and C-family sources compile in but are never linted.
	local nongo=0
	for f in "${own[@]}"; do
		case $f in
		*.s | *.S | *.sx | *.syso | *.c | *.h | *.cc | *.cpp | *.cxx | *.hh | *.hpp | *.hxx | *.m | *.f | *.F | *.for | *.f90 | *.swig | *.swigcxx)
			fail "$f: non-Go source files are not allowed (assembly, objects, C, Fortran, SWIG)"
			nongo=1
			;;
		esac
	done
	[[ $nongo -eq 1 ]] || ok "tree: no assembly, object, C, Fortran or SWIG files"

	# Whatever directory this is, a file at the path that lint excludes must be
	# the reviewed one.
	if [[ -f $dir/$raw_syscall_file ]]; then
		local sum
		sum=$(sha256sum "$dir/$raw_syscall_file" | cut -d' ' -f1)
		if [[ $sum == "$raw_syscall_sha256" ]]; then
			ok "tree: $raw_syscall_file matches its pinned SHA-256"
		else
			fail "$raw_syscall_file: SHA-256 is $sum, pinned $raw_syscall_sha256: an edit to the one file with raw syscalls must update raw_syscall_sha256 in deploy/ci/check-lint-gates.sh, and needs the author's review"
		fi
	fi

	# Go files that ./... (and so lint) skips but that can still be imported,
	# or that a file name suffix hides from a linux/amd64 lint.
	local hidden=0 suffix=0 os arch re_hidden='/(_[^/]*|\.[^/]*|testdata)/'
	for f in "${gofiles[@]}"; do
		if [[ $f != deploy/ci/lint-fixtures/* && /$f =~ $re_hidden ]]; then
			fail "$f: Go file under a directory that lint skips (_*, .*, testdata)"
			hidden=1
		fi
		name=${f##*/}
		stem=${name%.go}
		stem=${stem%_test}
		[[ $stem == *_* ]] || continue
		IFS=_ read -ra parts <<<"${stem#*_}"
		os='' arch=''
		local n=${#parts[@]}
		[[ $n -ge 1 ]] || continue
		if [[ $n -ge 2 && $known_os == *" ${parts[n-2]} "* && $known_arch == *" ${parts[n-1]} "* ]]; then
			os=${parts[n-2]} arch=${parts[n-1]}
		elif [[ $known_os == *" ${parts[n-1]} "* ]]; then
			os=${parts[n-1]}
		elif [[ $known_arch == *" ${parts[n-1]} "* ]]; then
			arch=${parts[n-1]}
		fi
		if [[ (-n $os && $os != linux) || (-n $arch && $arch != amd64) ]]; then
			fail "$f: GOOS/GOARCH file name suffix other than linux/amd64 hides the file from lint"
			suffix=1
		fi
	done
	[[ $hidden -eq 1 ]] || ok "tree: no Go files under _*, .* or testdata directories"
	[[ $suffix -eq 1 ]] || ok "tree: no GOOS/GOARCH file name suffix other than linux/amd64"

	# //go: directives. Only //go:embed is allowed, plus allowlisted //go:build
	# lines (none today). // +build is the old form of //go:build.
	local hits dir_bad=0 text stripped allowed a
	hits=$(cd "$dir" && grep -nHE -e '//go:[[:alnum:]_]' -e '^[[:space:]]*//[[:space:]]*\+build' -- "${gofiles[@]}")
	code=$?
	if [[ $code -gt 1 ]]; then
		fail "tree: grep exit $code scanning //go: directives"
	fi
	while IFS= read -r hit; do
		[[ -n $hit ]] || continue
		f=${hit%%:*}
		text=${hit#*:*:}
		stripped=${text//\/\/go:embed[[:space:]]/}
		if [[ $stripped != *//go:* && ! $stripped =~ ^[[:space:]]*//[[:space:]]*\+build ]]; then
			continue
		elif [[ $text =~ //go:build || $text =~ ^[[:space:]]*//[[:space:]]*\+build ]]; then
			allowed=0
			for a in "${build_tag_allow[@]}"; do [[ $a == "$f: $text" ]] && allowed=1; done
			if [[ $allowed -eq 0 ]]; then fail "$hit: build constraint lines are not allowed (lint would not see the file)"; dir_bad=1; fi
		elif [[ $text =~ //go:linkname ]]; then
			fail "$hit: //go:linkname is not allowed"; dir_bad=1
		elif [[ $text =~ //go:cgo_ ]]; then
			fail "$hit: //go:cgo_ directives are not allowed"; dir_bad=1
		elif [[ $text =~ //go:generate ]]; then
			fail "$hit: //go:generate is not allowed"; dir_bad=1
		elif [[ $text =~ //go:debug ]]; then
			fail "$hit: //go:debug is not allowed"; dir_bad=1
		else
			fail "$hit: unknown //go: directive (only //go:embed is allowed)"; dir_bad=1
		fi
	done <<<"$hits"
	[[ $dir_bad -eq 1 || $code -gt 1 ]] || ok "tree: no //go: directive but //go:embed, and no build constraint lines"

	# //line directives move an issue to another path, where an exclusion
	# could hide it.
	hits=$(cd "$dir" && grep -nHE -e '(//|/\*)line[[:space:]]' -- "${gofiles[@]}")
	code=$?
	case $code in
	0) while IFS= read -r hit; do fail "$hit: //line directives are not allowed"; done <<<"$hits" ;;
	1) ok "tree: no //line directives" ;;
	*) fail "tree: grep exit $code scanning //line directives" ;;
	esac

	# Imports, read from the source text whatever the build tags: banned
	# packages, cgo, escaped paths and import lines that are not in gofmt form
	# (fail closed rather than guess).
	local imp_bad=0 kind loc path b
	while IFS=$'\t' read -r kind loc path; do
		[[ -n $kind ]] || continue
		if [[ $kind == BAD ]]; then
			fail "$loc: import line not in gofmt form (one '[name] \"path\" [// comment]' per line): $path"
			imp_bad=1
			continue
		fi
		if [[ $path == *\\* ]]; then
			fail "$loc: escaped import path $path is not allowed"
			imp_bad=1
		elif [[ $path == C ]]; then
			fail "$loc: import \"C\" (cgo) is not allowed"
			imp_bad=1
		fi
		for b in "${banned_imports[@]}"; do
			if [[ $path == "$b" ]]; then
				[[ $b == unsafe && ${loc%:*} == "$raw_syscall_file" ]] && continue
				fail "$loc: imports $b, banned in every file whatever its build tags"
				imp_bad=1
			fi
		done
	done < <(cd "$dir" && awk '
		function entry(s,   m) {
			sub(/^[ \t]+/, "", s)
			sub(/[ \t]*(\/\/.*)?$/, "", s)
			if (s == "") return
			if (match(s, /^([A-Za-z_][A-Za-z0-9_]*[ \t]+|[._][ \t]+)?("[^"]*"|`[^`]*`)$/)) {
				sub(/^([A-Za-z_][A-Za-z0-9_]*[ \t]+|[._][ \t]+)?/, "", s)
				printf "IMP\t%s:%d\t%s\n", FILENAME, FNR, substr(s, 2, length(s) - 2)
			} else {
				printf "BAD\t%s:%d\t%s\n", FILENAME, FNR, s
			}
		}
		FNR == 1 { inblock = 0; done = 0 }
		done { next }
		/^(func|var|const|type)([[:space:](]|$)/ { done = 1; next }
		inblock {
			if ($0 ~ /^[ \t]*\)/) { inblock = 0; next }
			entry($0); next
		}
		/^[ \t]*import[ \t]*\(/ {
			s = $0; sub(/^[ \t]*import[ \t]*\(/, "", s)
			if (s !~ /^[ \t]*(\/\/.*)?$/) printf "BAD\t%s:%d\t%s\n", FILENAME, FNR, $0
			inblock = 1; next
		}
		/^[ \t]*import([ \t]|$)/ {
			s = $0; sub(/^[ \t]*import/, "", s)
			if (s ~ /^[ \t]*$/) { printf "BAD\t%s:%d\t%s\n", FILENAME, FNR, $0; next }
			entry(s)
		}
	' "${gofiles[@]}" || printf 'BAD\tawk\tawk failed\n')
	[[ $imp_bad -eq 1 ]] || ok "tree: no banned, cgo, escaped or irregular imports in any .go file"

	# Suppressions: no //nolint (or /* nolint */, any case) that is bare, names
	# all, or names forbidigo or depguard. Those two gates carry the
	# invariants and are never suppressed in code; an exception needs an ADR
	# and a config change.
	hits=$(cd "$dir" && grep -niHE '(//|/\*)[[:space:]]*nolint([^:a-z]|:[^/]*\b(all|forbidigo|depguard)\b|$)' -- "${gofiles[@]}")
	code=$?
	case $code in
	0) while IFS= read -r hit; do fail "$hit: //nolint that is bare or names all, forbidigo or depguard"; done <<<"$hits" ;;
	1) ok "tree: no bare //nolint and none naming all, forbidigo or depguard" ;;
	*) fail "tree: grep exit $code scanning //nolint" ;;
	esac
	return $_bad
}

# --- The stand-in module -------------------------------------------------------

# standin_check DIR MODE: the stand-in's go.mod is exact, so it can import only
# the standard library (E01-REQ-49, INV-15), and its files pass the tree checks.
# Every line names the module or the file by its path in the repo.
standin_check() {
	local dir=$1/$standin mode=$2 _bad=0 go_pin
	go_pin=$(sed -nE 's/^go (.+)$/\1/p' "$1/deploy/ci/pins.txt")
	if [[ ! -f $dir/go.mod ]]; then
		fail "$standin/go.mod: missing"
	elif cmp -s "$dir/go.mod" <(printf 'module github.com/zttimmerman/shelf/%s\n\ngo %s\n' "$standin" "$go_pin"); then
		ok "$standin/go.mod: exactly the module line and 'go $go_pin'"
	else
		fail "$standin/go.mod: must hold only the module line and 'go $go_pin'; the stand-in uses the standard library only"
	fi
	if [[ -e $dir/go.sum ]]; then
		fail "$standin/go.sum: not allowed; the stand-in uses the standard library only"
	fi
	tree_check "$dir" "$mode" | sed -E "
		s#^(ok  |FAIL) tree: #\\1 $standin: tree: #; t
		s#^(ok  |FAIL) #\\1 $standin/#"
	[[ ${PIPESTATUS[0]} -eq 0 ]] || _bad=1
	return $_bad
}

# --- Lint-config messages and fixture headers --------------------------------

# header_field HEADER KEY
header_field() {
	if [[ $2 == match ]]; then
		sed -nE 's/.*[[:space:]]match=(.*)$/\1/p' <<<"$1"
	else
		sed -nE "s/.*[[:space:]]$2=([^[:space:]]+).*/\\1/p" <<<"$1"
	fi
}

# messages_check: every forbidigo msg and depguard desc is quoted, unique, and
# contains no other one, and each is the match= of a fixture for its linter.
messages_check() {
	local _bad=0 line kind text i j fx header covered
	local re='^[[:space:]]*(msg|desc):[[:space:]]*"([^"\]*)"[[:space:]]*$'
	local -a kinds=() texts=() fx_cover=()
	for fx in "$fixtures"/*.go.txt; do
		header=$(head -n 1 "$fx")
		fx_cover+=("$(header_field "$header" expect)|$(header_field "$header" match)")
	done
	while IFS= read -r line; do
		if [[ $line =~ $re ]]; then
			kinds+=("${BASH_REMATCH[1]}")
			texts+=("${BASH_REMATCH[2]}")
		else
			fail ".golangci.yml: msg/desc not a plain double-quoted string: $line"
		fi
	done < <(grep -E '^[[:space:]]*(msg|desc):' "$repo/.golangci.yml")
	[[ ${#texts[@]} -gt 0 ]] || fail ".golangci.yml: no msg or desc found"
	for ((i = 0; i < ${#texts[@]}; i++)); do
		for ((j = 0; j < ${#texts[@]}; j++)); do
			if [[ $i -ne $j && ${texts[j]} == *"${texts[i]}"* ]]; then
				fail ".golangci.yml: message \"${texts[i]}\" is contained in \"${texts[j]}\"; make each one distinct"
			fi
		done
		kind=forbidigo
		[[ ${kinds[i]} == desc ]] && kind=depguard
		covered=0
		for text in "${fx_cover[@]}"; do
			[[ $text == "$kind|${texts[i]}" ]] && covered=1
		done
		if [[ $covered -eq 1 ]]; then
			ok "fixture covers $kind \"${texts[i]}\""
		else
			fail ".golangci.yml: no fixture has expect=$kind match=${texts[i]}"
		fi
	done
	return $_bad
}

# --- Run the repo checks ----------------------------------------------------

run_check "config pin" config_pin_check
run_check "messages" messages_check
run_check "pins" pins_check "$repo" git
run_check "tree" tree_check "$repo" git
run_check "stand-in" standin_check "$repo" git

# --- Fixtures ---------------------------------------------------------------

# The base copy: go.mod, go.sum, .golangci.yml, pins.txt, the workflows and every
# top-level directory that holds a .go file, as a commit would hold them.
base="$work/base"
mkdir -p "$base"
if list_files "$repo" git >"$work/all-files"; then
	mapfile -d '' all_files <"$work/all-files"
	declare -A top=()
	for f in "${all_files[@]}"; do
		[[ $f == */*.go ]] && top[${f%%/*}]=1
	done
	: >"$work/base-files"
	for f in "${all_files[@]}"; do
		case $f in
		go.mod | go.sum | .golangci.yml | deploy/ci/pins.txt | .github/workflows/*) printf '%s\0' "$f" >>"$work/base-files" ;;
		*/*) [[ -v top[${f%%/*}] ]] && printf '%s\0' "$f" >>"$work/base-files" ;;
		esac
	done
	if tar -C "$repo" --null -T "$work/base-files" -cf - | tar -C "$base" -xf -; then
		ok "base copy: ${!top[*]} and the module files"
	else
		fail "base copy failed"
		fails=$((fails + 1))
	fi
else
	echo "FAIL base copy: cannot list the repo's files"
	fails=$((fails + 1))
fi

# The clean copy must pass every check, or every "must fail" case below is moot.
if out=$(cd "$base" && "$lint" run -c .golangci.yml ./... 2>&1); then
	ok "clean tree lints clean"
else
	fail "clean tree does not lint clean:"$'\n'"$out"
	fails=$((fails + 1))
fi
if out=$(cd "$base/$standin" && "$lint" run -c "$base/.golangci.yml" ./... 2>&1); then
	ok "clean stand-in module lints clean"
else
	fail "clean stand-in module does not lint clean:"$'\n'"$out"
	fails=$((fails + 1))
fi
run_check "base tree" tree_check "$base" find
run_check "base stand-in" standin_check "$base" find
run_check "base pins" pins_check "$base" find

shopt -s nullglob
cases=("$fixtures"/*.go.txt)
if [[ ${#cases[@]} -eq 0 ]]; then
	echo "FAIL no fixtures in $fixtures"
	fails=$((fails + 1))
fi

# case_fail and case_ok report one fixture case.
case_ok()   { printf 'ok   %s\n' "$*"; }
case_fail() { printf 'FAIL %s\n' "$*"; fails=$((fails + 1)); }

for fx in "${cases[@]}"; do
	name=$(basename "$fx" .go.txt)
	header=$(head -n 1 "$fx")
	target=$(header_field "$header" target)
	expect=$(header_field "$header" expect)
	setup=$(header_field "$header" setup)
	match=$(header_field "$header" match)
	if [[ $header != '// lint-gate: '* || -z $target || -z $expect || /$target/ == */../* || $target == /* ]]; then
		case_fail "$name: bad header: $header"
		continue
	fi
	if [[ $expect != pass && -z $match ]]; then
		case_fail "$name: expect=$expect needs match=<text>"
		continue
	fi
	if [[ ! $expect =~ ^([a-z]+|tree-check|pins-check|standin-check)$ ]]; then
		case_fail "$name: bad expect=$expect"
		continue
	fi

	dir="$work/case-$name"
	cp -a "$base" "$dir"
	mkdir -p "$dir/$(dirname "$target")"
	# The module the fixture belongs to, and the target's path in it.
	mod=$dir rel=$target
	if [[ $target == "$standin/"* ]]; then mod=$dir/$standin rel=${target#"$standin/"}; fi
	case $expect in
	tree-check | pins-check | standin-check) tail -n +2 "$fx" >"$dir/$target" ;;
	*) cp "$fx" "$dir/$target" ;;
	esac

	case $setup in
	'') ;;
	unlisted-module)
		# A local module, so the case needs no network.
		mkdir -p "$mod/_unlisted"
		printf 'module example.com/unlisted\n\ngo 1.21\n' >"$mod/_unlisted/go.mod"
		printf 'package unlisted\n\nconst Name = "unlisted"\n' >"$mod/_unlisted/unlisted.go"
		printf '\nrequire example.com/unlisted v0.0.0\n\nreplace example.com/unlisted => ./_unlisted\n' >>"$mod/go.mod"
		;;
	*)
		case_fail "$name: unknown setup $setup"
		continue
		;;
	esac

	case $expect in
	tree-check | pins-check | standin-check)
		case $expect in
		tree-check) out=$(tree_check "$dir" find 2>&1) ;;
		pins-check) out=$(pins_check "$dir" find 2>&1) ;;
		standin-check) out=$(standin_check "$dir" find 2>&1) ;;
		esac
		code=$?
		if [[ $code -eq 0 ]]; then
			case_fail "$name: $expect passed; expected it to fail with \"$match\""
		elif awk -v t="$target" -v m="$match" '
			index($0, "FAIL ") == 1 && index($0, t) && index($0, m) { found = 1 }
			END { exit !found }' <<<"$out"; then
			case_ok "$name: $expect fails with \"$match\""
		else
			case_fail "$name: $expect failed, but no FAIL line names $target with \"$match\":"$'\n'"$out"
		fi
		continue
		;;
	esac

	out=$(cd "$mod" && "$lint" run -c "$dir/.golangci.yml" ./... 2>&1)
	code=$?
	if [[ $expect == pass ]]; then
		if [[ $code -eq 0 ]]; then
			case_ok "$name: lint passes as expected"
		else
			case_fail "$name: expected lint to pass, exit $code:"$'\n'"$out"
		fi
	elif [[ $code -ne 1 ]]; then
		case_fail "$name: lint exit $code, want 1 (issues found); expected $expect to fail:"$'\n'"$out"
	elif grep -qE '\(typecheck\)$' <<<"$out"; then
		case_fail "$name: the fixture does not type-check, so it proves nothing:"$'\n'"$out"
	elif awk -v t="$rel:" -v e="($expect)" -v m="$match" '
		index($0, t) == 1 && substr($0, length($0) - length(e) + 1) == e && index($0, m) { found = 1 }
		END { exit !found }' <<<"$out"; then
		case_ok "$name: $expect fails with \"$match\""
	else
		case_fail "$name: exit $code, but no $expect issue with \"$match\" on a $target line:"$'\n'"$out"
	fi
done

if [[ $fails -ne 0 ]]; then
	printf '%d check(s) FAILED\n' "$fails"
	exit 1
fi
echo "all lint gate checks ok"
