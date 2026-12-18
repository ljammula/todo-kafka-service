#!/usr/bin/env bash
# The one gate. The agent runs it before it finishes; the ticket workflow runs it
# before opening a PR; CI runs it on every PR. Same list everywhere.
# The ticket and @claude workflows set TICKET_AUTHOR_CHECK=quick for the authoring agent. A repo
# whose full run is slow may read it to test only the packages that changed: the gate job and CI
# still run everything.
# Lint and format judge only what the change adds: issues the base already had are not the
# change's to fix (an agent made to fix them rewrites code nobody asked it to touch).
set -euo pipefail
cd -P "$(dirname "$0")/.."   # -P: through a symlinked path (macOS /tmp, /var) golangci-lint --new-from-rev finds no new issue
# A name git prints is read as a path here: quoted past ASCII (core.quotePath, git's default and the
# runner's), it names no file, and lint and the test checks would skip it. -c beats GIT_CONFIG_*.
git() { env git -c core.quotePath=false "$@"; }   # env, not command: bash 3.2 exits on a failed `command` its caller tests

COVERAGE_MIN="${COVERAGE_MIN:-40}"   # unit-test coverage was 41.7% when the kit was added
# The change's base: LINT_BASE (the runner sets HEAD: in its box the change is not committed), else
# where HEAD left the default branch. With no base, lint and format judge the whole repo.
LINT_BASE="${LINT_BASE:-$(git rev-parse -q --verify origin/HEAD >/dev/null && echo origin/HEAD || echo origin/main)}"
base="$(git merge-base "$LINT_BASE" HEAD 2>/dev/null || true)"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT

step() { printf '\n== %s\n' "$1"; }
note() { echo "TP-NOTE: $*"; }   # a check skipped or downgraded: the runner copies these lines into the PR's top warning
changed() {  # changed <pathspec>...: files added or changed since the base, tracked or not
  { if [ -n "$base" ]; then git diff --name-only --diff-filter=ACMR "$base" -- "$@"; else git ls-files -- "$@"; fi
    git ls-files --others --exclude-standard -- "$@"; } | sort -u | while IFS= read -r f; do [ -f "$f" ] && echo "$f"; done
}
touched() { { [ -z "$base" ] || git diff --name-only "$base" --; git ls-files --others --exclude-standard; } | sort -u; }  # deletions too
is_base() { [ "$(git rev-parse HEAD)" = "$base" ] && [ -z "$(git status --porcelain)" ]; }
at_base() { [ -n "$base" ] && git show "$base:$1" 2>/dev/null; }  # at_base <file>: its text at the base
# new_issues <base issues> <issues now>: the lines now that the base did not have, matched without
# line numbers ("path:12:3: " and "line 12"), so moved code is not new and a second copy is.
new_issues() {
  awk 'function key(s) { sub(/:[0-9]+(:[0-9]+)?: /, ": ", s); gsub(/line [0-9]+/, "line N", s); return s }
       FILENAME == ARGV[1] { n[key($0)]++; next } { if (n[key($0)]-- > 0) next; print }' "$1" "$2"
}
# mod_of <path>: the directory of the Go module that holds <path> (nearest go.mod; vendor/ and
# testdata/ hold no modules of their own), or nothing.
mod_of() {
  local d; d="$(dirname "$1")"
  while :; do
    case "/$d/" in */vendor/*|*/testdata/*) ;; *) [ ! -f "$d/go.mod" ] || { echo "$d"; return; } ;; esac
    [ "$d" != . ] || return 0; d="$(dirname "$d")"
  done
}
# go_modules: the modules the gate judges: the root one, each one the change touches, and each one
# that builds from this checkout against one whose Go code the change touches (with_users). A nested go.mod is a module of
# its own that `./...` from the root skips. With nothing changed, or no base, every module.
go_modules() {
  local f ts
  [ -n "$base" ] && [ "$untouched" != 1 ] || { git ls-files -co --exclude-standard -- go.mod '*/go.mod' | while IFS= read -r f; do mod_of "$f"; done | sort -u; return; }
  ts="$(touched)"
  { [ ! -f go.mod ] || echo .
    printf '%s\n' "$ts" | while IFS= read -r f; do [ -z "$f" ] || mod_of "$f"; done
    # a module's users can break only through its Go code or go.mod, not its README
    printf '%s\n' "$ts" | { grep -E '(\.go|/go\.(mod|sum)|^go\.(mod|sum))$' || true; } | while IFS= read -r f; do mod_of "$f"; done | sort -u | with_users; } | sort -u
}
# rel_dir <dir> <path>: <path>, relative to <dir>, as a directory of this repo ("." for the root), or nothing.
rel_dir() {
  local top d; top="$(pwd -P)"; d="$(cd "$1" 2>/dev/null && cd "$2" 2>/dev/null && pwd -P)" || return 0
  case "$d" in "$top") echo . ;; "$top"/*) echo "${d#"$top"/}" ;; esac
}
# local_paths <file> <directive>: the paths of a go.mod's `replace ... => ./path` (directive replace)
# or a go.work's `use ./path` (directive use), single or in a ( ) block.
local_paths() {
  awk -v d="$2" '{ sub(/\/\/.*/, "") }
       $1 == d && $2 == "(" { b = 1; next } b && $1 == ")" { b = 0; next }
       (b || $1 == d) { s = $0; if (d == "replace") { if (s !~ /=>/) next; sub(/.*=>[ \t]*/, "", s) } else if (!b) sub(/^[ \t]*use[ \t]+/, "", s)
                        sub(/^[ \t]+/, "", s); sub(/[ \t].*/, "", s); gsub(/"/, "", s); if (s ~ /^\.\.?(\/|$)/) print s }' "$1"
}
# with_users: the module directories on stdin, and every other module of the repo that builds
# against one of them from this checkout: its go.mod replaces it with a local path, or a go.work
# uses both. Breaking an API in the root breaks such a module too (zap's exp/: replace => ../).
with_users() {
  local set=" " m g p ms all works grew=1
  while IFS= read -r m; do [ -z "$m" ] || set="$set$m "; done
  all="$(git ls-files -co --exclude-standard -- go.mod '*/go.mod' | while IFS= read -r g; do mod_of "$g"; done | sort -u)"
  works="$(git ls-files -co --exclude-standard -- go.work '*/go.work')"
  while [ "$grew" = 1 ]; do
    grew=0
    for m in $all; do
      case "$set" in *" $m "*) continue ;; esac
      for p in $(local_paths "$m/go.mod" replace); do
        case "$set" in *" $(rel_dir "$m" "$p") "*) set="$set$m "; grew=1; break ;; esac
      done
    done
    for g in $works; do
      ms=""; for p in $(local_paths "$g" use); do ms="$ms $(rel_dir "$(dirname "$g")" "$p")"; done
      for p in $ms; do case "$set" in *" $p "*) ;; *) continue ;; esac
        for m in $ms; do case "$set" in *" $m "*) ;; *) [ ! -f "$m/go.mod" ] || { set="$set$m "; grew=1; } ;; esac; done; break
      done
    done
  done
  for m in $set; do echo "$m"; done | sort -u
}
in_mod() { echo "-- module $1"; }
# pkgs_of <module>: the changed packages of <module>, as ./dir patterns.
pkgs_of() {
  local f
  changed '*.go' ':!vendor/' | while IFS= read -r f; do
    [ "$(mod_of "$f")" = "$1" ] || continue
    f="$(dirname "$f")"; [ "$1" = . ] || f="${f#"$1"/}"; [ "$f" != "$1" ] || f=.
    if [ "$f" = . ]; then echo .; else echo "./$f"; fi
  done | sort -u
}
# gofmt_new: changed Go files that are not gofmt -s clean, unless the base had them unclean too.
gofmt_new() {
  local f bad="" old=""
  while IFS= read -r f; do
    [ -n "$f" ] && [ -n "$(gofmt -s -l "$f")" ] || continue
    if [ -n "$(at_base "$f" | gofmt -s -l 2>/dev/null)" ]; then old="$old $f"
    else bad="$bad$f
"; fi
  done <<< "$(changed '*.go' ':!vendor/')"
  [ -z "$old" ] || note "gofmt not judged for files already not gofmt -s clean on the base:$old"
  [ -z "$bad" ] || { echo "not gofmt -s clean (gofmt -s -w these):"; printf '%s' "$bad"; return 1; }
}
# mirror_into <base copy> [dir...]: what this checkout holds besides the change goes into the base
# copy too, so the two differ only by the change: the files only .git/info/exclude hides (the kit's
# gate and the runner's scratch, which the base commit lacks), that exclude list, and each <dir> the
# gate installs here (node_modules, .venv), linked in and ignored there if it is ignored here.
mirror_into() {
  local b="$1" top ex f d; shift
  top="$(git rev-parse --show-toplevel)"; ex="$(git rev-parse --git-path info/exclude)"
  case "$ex" in /*) ;; *) ex="$PWD/$ex" ;; esac
  if [ -s "$ex" ]; then
    [ ! -d "$b/.git" ] || cat "$ex" >> "$b/.git/info/exclude"
    comm -23 <(git -C "$top" ls-files -o -i --exclude-from="$ex" | sort) <(git -C "$top" ls-files -o -i --exclude-per-directory=.gitignore | sort) \
      | { grep -vE '^(node_modules|\.venv)/' || true; } | while IFS= read -r f; do mkdir -p "$b/$(dirname "$f")"; cp -p "$top/$f" "$b/$f"; done
  fi
  for d in "$@"; do
    [ -d "$d" ] && [ ! -e "$b/$d" ] || continue
    ln -s "$PWD/$d" "$b/$d"
    # git sees none of it here (.gitignore, or uv's .venv/.gitignore); a link, it would see there
    [ -n "$(git ls-files -o --exclude-standard -- "$d" | head -1)" ] || [ ! -d "$b/.git" ] || echo "$d" >> "$b/.git/info/exclude"
  done
}
# base_tree: the base commit checked out in $tmp/base, made once: a git checkout (a --shared clone
# reads this repo's objects and writes nothing to it), so a check that runs git (git diff, git
# ls-files) sees the base as it sees the change. Where git cannot clone (a shallow checkout), a
# plain copy through a scratch index.
base_tree() {
  [ ! -d "$tmp/base" ] || return 0
  rm -rf "$tmp/b"
  if ! { git clone -q --shared --no-checkout "$(git rev-parse --show-toplevel)" "$tmp/b" \
         && git -C "$tmp/b" checkout -q --detach "$base"; } >/dev/null 2>&1; then
    rm -rf "$tmp/b"
    GIT_INDEX_FILE="$tmp/index" git read-tree "$base" && GIT_INDEX_FILE="$tmp/index" git checkout-index -a --prefix="$tmp/b/" || return 1
  fi
  mirror_into "$tmp/b"
  mv "$tmp/b" "$tmp/base"
}
# was_red <module> <command...>: the command fails in <module> on the base too, so its failure is
# old, not this change's. A clean checkout of the base is the base: no second run.
was_red() {
  local m="$1"; shift
  [ -n "$base" ] || return 1
  ! is_base || return 0
  base_tree && [ -f "$tmp/base/$m/go.mod" ] || return 1   # a module new with the change was not red
  ! (cd "$tmp/base/$m" && "$@") >/dev/null 2>&1
}
# judged <module> <command...>: a whole-module check; a failure fails the gate only when the base passes it.
judged() {
  local m="$1" st=0; shift
  (cd "$m" && "$@") || st=$?
  [ "$st" != 0 ] || return 0
  if was_red "$m" "$@"; then note "OLD FAILURE, NOT JUDGED: '$*' in module $m fails on the base too. Fix it in its own ticket."; return 0; fi
  [ -z "$base" ] || echo "'$*' in module $m passes on the base and fails with this change"; return "$st"
}
# compared <module> <command...>: a whole-module check that fails the gate when its output has
# lines the base's lacks (line numbers aside), or when only the base passes it.
compared() {
  local m="$1" st=0 wst=0 new; shift
  (cd "$m" && "$@") > "$tmp/now" 2>&1 || st=$?
  cat "$tmp/now"; [ "$st" != 0 ] || return 0
  if [ -n "$base" ] && is_base; then note "OLD FAILURE, NOT JUDGED: '$*' in module $m fails on the base. Fix it in its own ticket."; return 0; fi
  : > "$tmp/was"   # no base, or a module new with the change: every line is new
  if [ -n "$base" ] && base_tree && [ -f "$tmp/base/$m/go.mod" ]; then
    (cd "$tmp/base/$m" && "$@") 2>&1 | sed "s#$tmp/base#$PWD#g" > "$tmp/was" || wst=$?
  fi
  new="$(new_issues "$tmp/was" "$tmp/now")"
  if [ -n "$new" ]; then echo "new since the base ('$*' in module $m):"; echo "$new"; return 1; fi
  [ "$wst" != 0 ] || { echo "'$*' in module $m passes on the base and fails with this change"; return 1; }
  note "OLD FAILURE, NOT JUDGED: '$*' in module $m fails on the base too, with nothing new. Fix it in its own ticket."
}
# lint_new <module>: golangci-lint on the issues new since the base. When it cannot run at all
# (exit above 1: most often a config this golangci-lint cannot load, like a v1 config under v2) and
# cannot run on the base either, that is an old failure, not this change's: noted, not judged.
lint_new() {
  local m="$1" st=0 wst=0
  (cd "$m" && golangci-lint run ${base:+--new-from-rev="$base"} ./...) || st=$?
  [ "$st" -gt 1 ] || return "$st"
  [ -n "$base" ] || return "$st"
  if ! is_base; then
    base_tree && [ -f "$tmp/base/$m/go.mod" ] || return "$st"   # a module new with the change: judged
    (cd "$tmp/base/$m" && golangci-lint run ./...) > /dev/null 2>&1 || wst=$?
    [ "$wst" -gt 1 ] || return "$st"
  fi
  note "OLD FAILURE, NOT JUDGED: golangci-lint cannot run in module $m (exit $st), on the base too (most often a lint config this golangci-lint cannot load). Lint judged nothing in this module; fix it in its own ticket."
}
# gotest_text: `go test -json` on stdin, shown as plain `go test` shows it: each package's own lines
# (ok, FAIL, coverage, build errors, a TestMain's output) and the output of each test that failed.
gotest_text() {
  awk 'BEGIN { U["003c"] = "<"; U["003e"] = ">"; U["0026"] = "&"; U["001b"] = "\033" }
       function str(k,   i, s, o, c) {   # the JSON string field k of this line, unescaped
         i = index($0, "\"" k "\":\""); if (!i) return ""; s = substr($0, i + length(k) + 4); o = ""
         while (match(s, /["\\]/)) {
           o = o substr(s, 1, RSTART - 1); c = substr(s, RSTART, 2); s = substr(s, RSTART + 2)
           if (c ~ /^"/) return o
           c = substr(c, 2)
           if (c == "n") o = o "\n"; else if (c == "t") o = o "\t"; else if (c == "r") o = o ""
           else if (c == "u") { o = o ((substr(s, 1, 4) in U) ? U[substr(s, 1, 4)] : "?"); s = substr(s, 5) }
           else o = o c
         }
         return o s }
       { a = str("Action"); t = str("Test"); o = str("Output"); k = str("Package") " " t
         if (t == "") { if (o != "" && o != "PASS\n" && o !~ /^coverage: .*of statements/) { printf "%s", o; fflush() }; next }
         if (o != "" && o !~ /^=== (RUN|PAUSE|CONT|NAME)/) out[k] = out[k] o
         # A panic, fatal error or race in another goroutine is printed under whichever test was
         # running, which may still pass while the package fails: show it as it comes.
         if (o ~ /^(panic: |fatal error: |WARNING: DATA RACE)/) loud[k] = 1
         if (k in loud) { printf "%s", out[k]; fflush(); out[k] = "" }
         if (a == "fail") { printf "%s", out[k]; fflush() }
         if (a == "pass" || a == "fail" || a == "skip") { delete out[k]; delete loud[k] } }'
}
# go_test <module> <json file> <go test args...>: go test -json in <module>, shown as plain go test
# output; fails when go test fails, and when any test or package failed though it exited 0 (a
# TestMain that calls os.Exit(0) after m.Run prints "--- FAIL" and then "ok pkg").
# A failure that may be a flaky test (not a build failure, a race the detector reported, a go test
# timeout, or a TestMain hiding failures) is rerun, GO_TEST_RERUNS times at most; a pass on rerun
# passes the gate only as flaky_ok allows. Passing packages come from go's test cache. A run whose
# only failures are tests the base's .ticket-to-pr/flaky-tests sets aside is rerun once without
# them instead (quarantine_skips), and that rerun must pass.
GO_TEST_RERUNS="${GO_TEST_RERUNS:-2}"
go_test() {
  local m="$1" out="$2" st f n=0 all="" sk; shift 2
  GO_TEST_RACE=""; case " $* " in *" -race "*) GO_TEST_RACE=-race ;; esac   # built_tests builds as this run did
  while :; do
    set +e; (cd "$m" && go test -json "$@") | tee "$out" | gotest_text; st="${PIPESTATUS[0]}"; set -e
    f="$(failed_tests < "$out")"
    if [ "$st" = 0 ] && [ -z "$f" ]; then
      [ "$n" = 0 ] || flaky_ok "$m" "$n" "$all" || return 1
      return 0
    fi
    if [ "$st" = 0 ]; then
      echo "go test exited 0 in module $m, yet these tests or packages failed (a TestMain that exits 0 after m.Run hides failures):"
      printf '%s\n' "$f" | head -20 | sed 's/^/  /'; return 1
    fi
    if sk="$(quarantine_skips "$out")" && [ -n "$sk" ]; then
      quarantine_rerun "$m" "$out" "$sk" "$@" || return 1
      # an earlier run's other failures passed in this one: a pass on rerun, as flaky_ok allows
      all="$(printf '%s\n' "$all" | grep . | grep -vxF "$QUARANTINED" || true)"
      [ -z "$all" ] || flaky_ok "$m" "$n" "$all" || return 1
      return 0
    fi
    all="$(printf '%s\n%s\n' "$all" "$f" | grep . | sort -u || true)"
    if [ "$n" -ge "$GO_TEST_RERUNS" ] || [ -z "$f" ] || grep -qE '\[(build|setup) failed\]|WARNING: DATA RACE|panic: test timed out' "$out"; then
      echo "go test failed in module $m"; return "$st"
    fi
    n=$((n + 1)); echo "go test failed in module $m; rerun $n of $GO_TEST_RERUNS, to tell a flaky test from a real failure"
  done
}
# failed_tests: `go test -json` on stdin: "<package> <Test>" for each top-level test that failed, or
# that was still running when its package failed with none failed (a panic in another goroutine, an
# os.Exit); "<package>" alone for a failed package that names no test.
failed_tests() {
  awk 'function f(k) { return match($0, "\"" k "\":\"[^\"]*\"") ? substr($0, RSTART + length(k) + 4, RLENGTH - length(k) - 5) : "" }
       { a = f("Action"); p = f("Package"); r = f("Test"); t = r; sub(/\/.*/, "", t) }
       t != "" && a == "fail" { bad[p " " t] = 1 }
       t != "" && t == r && a == "run" { live[p " " t] = 1 }
       t != "" && t == r && (a == "pass" || a == "fail" || a == "skip") { delete live[p " " t] }
       t == "" && a == "fail" { pf[p] = 1 }
       END { for (k in bad) { print k; split(k, x, " "); n[x[1]] = 1 }
             for (k in live) { split(k, x, " "); if ((x[1] in pf) && !(x[1] in n)) { print k; l[x[1]] = 1 } }
             for (p in pf) if (!(p in n) && !(p in l)) print p }' | sort -u
}
# flaky_ok <module> <reruns> <failed tests>: tests that failed and then passed on a rerun pass the
# gate, with a TP-NOTE, only when none is in a test file the change added or edited (a snapshot test
# that writes its file on its first run passes its second) and each fails on the base too, in one
# of 3 runs (a change that is wrong only now and then passes a rerun). A failed package that names
# no test must fail on the base in one of 3 runs of its tests.
flaky_ok() {
  local m="$1" n="$2" fs="$3" why="" f t p ts names
  names="$(printf '%s\n' "$fs" | head -5 | paste -sd, - | sed 's/,/, /g')"
  if [ -n "$base" ] && is_base; then
    note "FLAKY, PASSED ON RERUN $n: go test in module $m failed first ($names), then passed, on the base itself."; return 0
  fi
  while IFS= read -r f; do   # (a) the test files the change added or edited
    [ -f "$f" ] && [ -z "$why" ] || continue
    for t in $(printf '%s\n' "$fs" | awk 'NF > 1 { print $2 }'); do
      ! grep -q "^func $t(" "$f" || { why="$t is in $f, a test file this change added or edited"; break; }
    done
  done <<< "$(touched | grep '_test\.go$' || true)"
  if [ -z "$why" ] && { [ -z "$base" ] || ! base_tree || [ ! -f "$tmp/base/$m/go.mod" ]; }; then why="there is no base to run them on"; fi
  if [ -z "$why" ]; then   # (b) the same tests on the base
    for p in $(printf '%s\n' "$fs" | cut -d' ' -f1 | sort -u); do
      ts="$(printf '%s\n' "$fs" | awk -v p="$p" '$1 == p && NF > 1 { print $2 }' | paste -sd'|' -)"
      (cd "$tmp/base/$m" && go test -json -count=3 ${GO_TEST_RACE:+"$GO_TEST_RACE"} ${ts:+-run "^($ts)\$"} "$p") 2>&1 | failed_tests > "$tmp/flaky-base" || true
      if [ -z "$ts" ]; then grep -qxF "$p" < <(cut -d' ' -f1 "$tmp/flaky-base") || why="package $p passed 3 runs of 3 on the base"
      else for t in $(tr '|' ' ' <<< "$ts"); do grep -qxF "$p $t" "$tmp/flaky-base" || { why="$t passed 3 runs of 3 on the base"; break; }; done; fi
      [ -z "$why" ] || break
    done
  fi
  if [ -z "$why" ]; then
    note "FLAKY, PASSED ON RERUN $n: go test in module $m failed first ($names), then passed; these fail on the base too, now and then. Check that the change did not make it worse."
    return 0
  fi
  echo "go test in module $m: $names failed, then passed on rerun $n. Not taken as a flaky test: $why."
  echo "  A test that fails once and then passes may depend on state the first run left (a file it writes), or the code may be wrong only some of the time."
  return 1
}
# quarantine_list: the base's .ticket-to-pr/flaky-tests, as "<import path> <Test>" (or "* <Test>" for
# any package) lines, a Test, Example, Fuzz or Benchmark name: tests a person found flaky while
# onboarding the repo and set aside. The change's own copy is never read (the guard protects
# .ticket-to-pr/ too). Needs a base.
quarantine_list() {
  at_base .ticket-to-pr/flaky-tests | awk '{ sub(/#.*/, "") }
    NF == 1 && $1 ~ /^(Test|Example|Fuzz|Benchmark)([A-Z0-9_][A-Za-z0-9_]*)?$/ { print "* " $1 }
    NF == 2 && $2 ~ /^(Test|Example|Fuzz|Benchmark)([A-Z0-9_][A-Za-z0-9_]*)?$/ { print $1 " " $2 }' || true
}
# quarantine_skips <go test -json output>: when every failure of that run (failed_tests) is a test the
# base's list names, in no test file the change added or edited, "<package> <Test>[|<Test>...]" per
# failed package, the listed tests to skip in its rerun; status 1 otherwise. A package that crashed
# with no test failed (its running tests named) counts only when the crash's text names a listed
# running test and no other test of the package: the other running tests are rerun, not excused.
quarantine_skips() {
  local q f
  [ -n "$base" ] || return 1
  ! grep -qE '\[(build|setup) failed\]|WARNING: DATA RACE' "$1" || return 1   # never a flaky test's to excuse
  q="$(quarantine_list)"; [ -n "$q" ] || return 1
  awk 'function f(k) { return match($0, "\"" k "\":\"[^\"]*\"") ? substr($0, RSTART + length(k) + 4, RLENGTH - length(k) - 5) : "" }
       function named(s, w,   i, c) {   # the test name w stands as a word in s
         s = " " s; while ((i = index(s, w)) > 0) { c = substr(s, i - 1, 1) substr(s, i + length(w), 1)
           if (c !~ /[A-Za-z0-9_]/) return 1; s = substr(s, i + length(w)) } return 0 }
       FILENAME == ARGV[1] { if ($1 == "*") anyq[$2] = 1; else pq[$1 " " $2] = 1; next }
       FILENAME == ARGV[2] { mine[$1] = 1; next }
       FILENAME == ARGV[3] { if (NF < 2) bad = 1; else fl[$1] = fl[$1] " " $2; next }
       { a = f("Action"); p = f("Package"); r = f("Test"); t = r; sub(/\/.*/, "", t)
         if (t != "" && a == "fail") xf[p] = 1
         if (t != "" && t == r && a == "run") ran[p] = ran[p] " " t
         i = index($0, "\"Output\":\""); if (!i) next; o = substr($0, i + 10)
         if (o ~ /^(panic: |fatal error: )/) crash[p] = 1
         if (p in crash) { gsub(/\\[nrt]|\\u[0-9a-fA-F][0-9a-fA-F][0-9a-fA-F][0-9a-fA-F]/, " ", o); txt[p] = txt[p] " " o } }
       END { if (bad) exit 1
         for (p in fl) { n = split(fl[p], ts, " "); sk = ""; delete q
           for (i = 1; i <= n; i++) { t = ts[i]
             if ((t in anyq) || ((p " " t) in pq)) { if (t in mine) exit 1; q[t] = 1; sk = sk (sk == "" ? "" : "|") t }
             else if (p in xf) exit 1 }
           if (sk == "") exit 1
           if (!(p in xf)) { hit = 0; n = split(ran[p], rs, " ")
             for (i = 1; i <= n; i++) if (named(txt[p], rs[i])) { if (!(rs[i] in q)) exit 1; hit = 1 }
             if (!hit) exit 1 }
           print p " " sk } }' <(printf '%s\n' "$q") <(touched | grep '_test\.go$' | while IFS= read -r f; do [ ! -f "$f" ] || sed -nE 's/^func ((Test|Example|Fuzz|Benchmark)[A-Za-z0-9_]*)\(.*/\1/p' "$f"; done) <(failed_tests < "$1") "$1"
}
# quarantine_rerun <module> <json file> <skips> <go test args...>: each package quarantine_skips named
# run once more without its listed tests (-skip, Go 1.20+), which must pass; its -json output, and
# its coverage, replace the failed run's for that package.
QUARANTINED=""   # "<import path> <Test>" per line: tests set aside, which later checks do not owe
quarantine_rerun() {
  local m="$1" out="$2" sk="$3" flags=() a v="" cov="" p ts st names
  shift 3
  for a in "$@"; do   # the run's flags, without its package patterns
    if [ -n "$v" ]; then flags+=("$a"); v=""; continue; fi
    case "$a" in
      -coverprofile=*) cov="${a#-coverprofile=}"; case "$cov" in /*) ;; *) cov="$m/$cov" ;; esac; flags+=("-coverprofile=$tmp/quarantine.cov") ;;
      -run|-skip|-timeout|-count|-tags|-cpu|-parallel|-p|-covermode|-coverpkg) flags+=("$a"); v=1 ;;
      -*) flags+=("$a") ;;
    esac
  done
  names="$(awk '{ n = split($2, t, "|"); for (i = 1; i <= n; i++) print $1 " " t[i] }' <<< "$sk")"
  echo "go test failed in module $m only in tests listed in .ticket-to-pr/flaky-tests: rerun without them"
  while read -r p ts; do
    set +e; (cd "$m" && go test -json ${flags[@]+"${flags[@]}"} -skip "^($ts)\$" "$p") | tee "$tmp/quarantine.json" | gotest_text; st="${PIPESTATUS[0]}"; set -e
    if [ "$st" != 0 ] || [ -n "$(failed_tests < "$tmp/quarantine.json")" ]; then
      echo "go test failed in module $m, in $p, with the tests listed in .ticket-to-pr/flaky-tests skipped: a failure they do not excuse"; return 1
    fi
    { grep -vF "\"Package\":\"$p\"," "$out" || true; cat "$tmp/quarantine.json"; } > "$tmp/quarantine.all"; mv "$tmp/quarantine.all" "$out"
    if [ -n "$cov" ] && [ -f "$tmp/quarantine.cov" ]; then
      # the failed run's blocks for $p (its own files, not a subpackage's) give way to the rerun's
      if [ -s "$cov" ]; then { awk -v p="$p/" 'NR == 1 || index($0, p) != 1 || substr($0, length(p) + 1) !~ /^[^\/:]+:/' "$cov"; tail -n +2 "$tmp/quarantine.cov"; } > "$tmp/quarantine.cv"; mv "$tmp/quarantine.cv" "$cov"
      else cp "$tmp/quarantine.cov" "$cov"; fi
    fi
  done <<< "$sk"
  QUARANTINED="$(printf '%s\n%s\n' "$QUARANTINED" "$names" | grep . | sort -u)"
  note "QUARANTINED: $(printf '%s\n' "$names" | head -5 | paste -sd, - | sed 's/,/, /g') failed in module $m and are listed in .ticket-to-pr/flaky-tests; the rest of the package passed without them."
}
# skips_new <module> <go test -json output>: the tests and subtests skipped here (t.Skip, or a helper's
# tb.Skip) that pass on the base: a skip the change added checks nothing, and go test says ok. A
# skipped subtest's whole top-level test reruns on the base: go rewrites subtest names (spaces to _)
# and they may hold regexp characters or a "/", so a -run pattern built from one could miss it.
skips_new() {
  local m="$1" sk p t ts bad=""
  sk="$(awk 'function f(k) { return match($0, "\"" k "\":\"[^\"]*\"") ? substr($0, RSTART + length(k) + 4, RLENGTH - length(k) - 5) : "" }
             f("Action") == "skip" && f("Test") != "" { print f("Package") " " f("Test") }' "$2" | sort -u)"
  [ -n "$sk" ] && [ -n "$base" ] && ! is_base && base_tree && [ -f "$tmp/base/$m/go.mod" ] || return 0
  for p in $(printf '%s\n' "$sk" | cut -d' ' -f1 | sort -u); do
    ts="$(printf '%s\n' "$sk" | awk -v p="$p" '$1 == p { sub(/\/.*/, "", $2); print $2 }' | sort -u | paste -sd'|' -)"
    (cd "$tmp/base/$m" && go test -json -count=1 ${GO_TEST_RACE:+"$GO_TEST_RACE"} -run "^($ts)\$" "$p") > "$tmp/skip-base.json" 2>/dev/null || true
    for t in $(printf '%s\n' "$sk" | awk -v p="$p" '$1 == p { print $2 }'); do
      ! grep -qF "\"Package\":\"$p\",\"Test\":\"$t\"," < <(grep -F '"Action":"pass"' "$tmp/skip-base.json") || bad="$bad  $p $t
"
    done
  done
  [ -n "$bad" ] || return 0
  echo "tests or subtests that pass on the base are skipped with this change (a t.Skip, or a helper that calls tb.Skip):"; printf '%s' "$bad"
  echo "  a skipped test checks nothing: remove the skip and fix the code or the test."; return 1
}
# new_skipped <module> <go test -json output>: a test the change adds (one its package's test files do
# not define on the base) skipped here, or with a subtest skipped, or in a test file this build leaves
# out (a //go:build tag the gate never sets), in a package where a test the base defines is gone
# (removed or renamed), fails: a renamed test behind a skip or a build tag checks nothing in place of
# the one it replaced. With no test gone there, a TP-NOTE. The packages: those with a skipped test, and
# those whose test files the change touched.
new_skipped() {
  local m="$1" sk ps tp=() p t d bd top now was gone nb bad="" seen=""
  sk="$(awk 'function f(k) { return match($0, "\"" k "\":\"[^\"]*\"") ? substr($0, RSTART + length(k) + 4, RLENGTH - length(k) - 5) : "" }
             f("Action") == "skip" && f("Test") != "" { t = f("Test"); sub(/\/.*/, "", t); print f("Package") " " t }' "$2" | sort -u)"
  [ -n "$base" ] && ! is_base && base_tree || return 0
  while IFS= read -r p; do [ -z "$p" ] || tp+=("$p"); done <<< "$(test_pkgs_of "$m")"
  ps="$(printf '%s\n' "$sk" | cut -d' ' -f1)"
  [ "${#tp[@]}" = 0 ] || ps="$ps
$(cd "$m" && go list -e -f '{{.ImportPath}}' "${tp[@]}" 2>/dev/null)"
  top="$(cd "$m" && pwd -P)"
  for p in $(printf '%s\n' "$ps" | grep . | sort -u); do
    d="$(cd "$m" && go list -e -f '{{.Dir}}' "$p" 2>/dev/null)" || continue
    case "$d" in "$top") bd="$tmp/base/$m" ;; "$top"/*) bd="$tmp/base/$m/${d#"$top"/}" ;; *) continue ;; esac
    now="$(test_names "$d"/*_test.go)"; was=""; [ ! -d "$bd" ] || was="$(test_names "$bd"/*_test.go)"
    gone="$(comm -23 <(printf '%s\n' "$was") <(printf '%s\n' "$now") | grep . | paste -sd' ' - || true)"
    # tests the change adds that this build does not compile: they cannot run
    nb="$(comm -23 <(printf '%s\n' "$now") <(built_tests "$m" "$p") | comm -23 - <(printf '%s\n' "$was") | grep . || true)"
    for t in $(printf '%s\n' "$sk" | awk -v p="$p" '$1 == p { print $2 }') $nb; do
      ! grep -qxF "$t" <<<"$was" || continue   # the base has it: skips_new judges it
      case " $nb " in *" $t "*) t="$t (not built: a build tag leaves its file out)" ;; *) t="$t (skipped)" ;; esac
      if [ -n "$gone" ]; then bad="$bad  $p $t, in place of: $gone
"; else seen="$seen $p ${t% (skipped)}"; fi
    done
  done
  [ -z "$seen" ] || note "new test(s) skipped in the gate's run (no test the base defines is gone from their package, so not judged):$seen"
  [ -n "$bad" ] || return 0
  echo "tests this change adds were skipped or not built, and tests the base defines are gone from the same package:"; printf '%s' "$bad" | cut -c1-300
  echo "  a new test stands in for a removed one only if it runs: remove the skip or the build tag (an env var or a tag the gate never sets is one) and fix the code."; return 1
}
# race_left_out <module> <go test -json output of a -race run>: the tests a -race build leaves out
# (test files tagged //go:build !race) run once without -race: they must pass, skip nothing the base
# runs, and count as ran (their output joins the -race run's).
race_left_out() {
  local m="$1" json="$2" st=0 ip f ts ps=() fs=()
  local fl='{{range .TestGoFiles}}{{$.ImportPath}} {{$.Dir}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$.ImportPath}} {{$.Dir}}/{{.}}{{"\n"}}{{end}}'
  while IFS=' ' read -r ip f; do
    [ -n "$f" ] || continue; fs+=("$f"); case " ${ps[*]-} " in *" $ip "*) ;; *) ps+=("$ip") ;; esac
  done <<< "$(comm -23 <(cd "$m" && go list -e -f "$fl" ./... 2>/dev/null | sort) <(cd "$m" && go list -e -race -f "$fl" ./... 2>/dev/null | sort))"
  ts="$(test_names ${fs[@]+"${fs[@]}"} | paste -sd'|' -)"
  [ -n "$ts" ] || return 0
  echo "-- tests that a -race build leaves out (//go:build !race), run without -race: $(tr '|' ' ' <<< "$ts" | cut -c1-200)"
  go_test "$m" "$tmp/norace.json" -run "^($ts)\$" "${ps[@]}" || st=$?
  [ "$st" != 0 ] || skips_new "$m" "$tmp/norace.json" || st=1
  GO_TEST_RACE=-race; cat "$tmp/norace.json" >> "$json"
  return "$st"
}
# ran_tests <import path>: the top-level tests `go test -json` on stdin started in that package.
ran_tests() { grep -F '"Action":"run"' | grep -F "\"Package\":\"$1\"," | sed -n 's/.*"Test":"\([^"/]*\)".*/\1/p' | sort -u; }
# test_names <file>...: the Test functions the files define (func TestXxx(t *testing.T)).
test_names() {
  [ $# = 0 ] || grep -hoE '^func Test[A-Za-z0-9_]*\([A-Za-z0-9_]+ \*testing\.T\)' "$@" 2>/dev/null \
    | sed 's/^func //; s/(.*//' | grep -v '^Test[a-z]' | sort -u || true
}
# built_tests <module dir> <./pkg>: the Test functions of the package's test files that this build
# compiles; after a -race run, also those a -race build leaves out, which race_left_out ran.
GO_TEST_RACE=""
built_tests() {
  local fs=() f r
  for r in "" ${GO_TEST_RACE:+"$GO_TEST_RACE"}; do
    while IFS= read -r f; do [ -z "$f" ] || fs+=("$f"); done <<< "$(cd "$1" && go list -e ${r:+"$r"} \
      -f '{{range .TestGoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$.Dir}}/{{.}}{{"\n"}}{{end}}' "$2" 2>/dev/null)"
  done
  test_names ${fs[@]+"${fs[@]}"}
}
# test_pkgs_of <module>: the packages of <module> (./dir patterns) whose test files the change
# added, edited or deleted, that still exist.
test_pkgs_of() {
  local f
  touched | grep '_test\.go$' | while IFS= read -r f; do
    [ "$(mod_of "$f")" = "$1" ] || continue
    f="$(dirname "$f")"; [ -d "$f" ] || continue; [ "$1" = . ] || f="${f#"$1"/}"; [ "$f" != "$1" ] || f=.
    if [ "$f" = . ]; then echo .; else echo "./$f"; fi
  done | sort -u
}
# affected_pkgs <module>: with the change's touched paths on stdin, the packages of <module> (./dir
# patterns) that hold one (a testdata or embedded file counts for its package), and every package
# whose test build depends on a package that holds one, in this module or another of the repo it
# builds against: a test in a package the change left alone can still stop running, fail or be
# skipped through a helper it imports (a TestMain helper, a tb.Skip). A touched go.mod or go.sum of
# <module>: every package of the module.
affected_pkgs() {
  local m="$1" top rt f r ds=""
  top="$(cd "$m" && pwd)"; rt="$(pwd)"
  while IFS= read -r f; do   # the touched paths' directories (not in a <( ): bash 3.2 misparses a case there)
    [ -n "$f" ] || continue
    case "$f" in */*) ds="$ds$rt/${f%/*}
" ;; *) ds="$ds$rt
" ;; esac
    r="$f"; [ "$m" = . ] || r="${f#"$m"/}"
    case "$r" in go.mod|go.sum) [ "$(mod_of "$f")" != "$m" ] || ds="${ds}ALL
" ;; esac
  done
  awk -v top="$top" -v rt="$rt" 'function up(d) { sub(/\/[^\/]*$/, "", d); return d }
       function pair(   i) { i = index($0, "|"); d = substr($0, 1, i - 1); p = substr($0, i + 1); sub(/ \[.*/, "", p) }
       FILENAME == ARGV[1] { pair(); own[p] = d; next }
       FILENAME == ARGV[2] { pair(); if (d != "" && p !~ /\.test$/) ip[d] = p; next }
       FILENAME == ARGV[3] { if ($0 == "ALL") all = 1; else for (d = $0; length(d) >= length(rt); d = up(d)) if (d in ip) { t[ip[d]] = 1; break }; next }
       { n = split($0, x, "|"); o = (x[2] != "") ? x[2] : x[1]; sub(/ \[.*/, "", o); sub(/\.test$/, "", o)
         if (all || (o in t)) hit[o] = 1
         for (i = 3; i <= n; i++) { d = x[i]; sub(/ \[.*/, "", d); if (d in t) hit[o] = 1 } }
       END { for (o in hit) if (o in own) print (own[o] == top) ? "." : "./" substr(own[o], length(top) + 2) }' \
    <(cd "$m" && go list -e -f '{{.Dir}}|{{.ImportPath}}' ./... 2>/dev/null) \
    <(cd "$m" && go list -e -deps -test -f '{{.Dir}}|{{.ImportPath}}' ./... 2>/dev/null) \
    <(printf '%s' "$ds") \
    <(cd "$m" && go list -e -test -f '{{.ImportPath}}|{{.ForTest}}|{{join .Deps "|"}}' ./... 2>/dev/null) | sort -u
}
# hidden_tests <module> <go test -json output>: in each package whose test files the change touched,
# and each the change affects (affected_pkgs: a shared TestMain helper may stop calling m.Run), the
# tests its test files define (for this build, on the base or with the change) that the change
# still has must have run: a TestMain that skips m.Run, or a build tag, passes with none run
# ("ok pkg 1.0s"). Tests that did not run on the base either are old, not judged.
hidden_tests() {
  local m="$1" json="$2" p ip want miss old n r bad=0
  while IFS= read -r p; do
    [ -n "$p" ] || continue
    ip="$(cd "$m" && go list -e -f '{{.ImportPath}}' "$p" 2>/dev/null || true)"; [ -n "$ip" ] || continue
    # every test its files define ran (most packages): nothing to owe, and no go list to pay for
    [ -n "$(comm -23 <(test_names "$m/$p"/*_test.go) <(ran_tests "$ip" < "$json"))" ] || continue
    want="$( { built_tests "$m" "$p"; [ -z "$base" ] || ! base_tree || [ ! -d "$tmp/base/$m/$p" ] || built_tests "$tmp/base/$m" "$p"; } | sort -u)"
    want="$(comm -12 <(printf '%s\n' "$want") <(test_names "$m/$p"/*_test.go))"   # deleted tests are not owed
    miss="$(comm -23 <(printf '%s\n' "$want") <(ran_tests "$ip" < "$json") | grep . || true)"
    # tests set aside (.ticket-to-pr/flaky-tests) that failed and were skipped on rerun: not owed
    miss="$(comm -23 <(printf '%s\n' "$miss") <(printf '%s\n' "$QUARANTINED" | awk -v ip="$ip" '$1 == ip { print $2 }' | sort -u) | grep . || true)"
    [ -n "$miss" ] || continue
    old=""
    if [ -n "$base" ] && base_tree && [ -d "$tmp/base/$m/$p" ]; then   # did they run on the base?
      for r in "" ${GO_TEST_RACE:+"$GO_TEST_RACE"}; do   # as this run built them: with -race, and without for a !race file
        (cd "$tmp/base/$m" && go test -json -count=1 ${r:+"$r"} -run "^($(paste -sd'|' - <<< "$miss"))\$" "$p") 2>/dev/null || true
      done > "$tmp/base-tests.json"
      old="$(comm -12 <(printf '%s\n' "$miss") <(built_tests "$tmp/base/$m" "$p") | comm -23 - <(ran_tests "$ip" < "$tmp/base-tests.json") | grep . || true)"
      miss="$(comm -23 <(printf '%s\n' "$miss") <(printf '%s\n' "$old") | grep . || true)"
    fi
    [ -z "$old" ] || note "tests in $ip that did not run on the base either (not judged): $(tr '\n' ' ' <<< "$old")"
    [ -n "$miss" ] || continue
    n="$(grep -c . <<< "$miss")"; bad=1
    echo "$n test(s) in $ip did not run, though its test files define them: $(tr '\n' ' ' <<< "$miss" | cut -c1-300)"
    echo "  'go test' passed without running them: a TestMain that does not call m.Run, or a build tag, may hide them."
  done <<< "$( { test_pkgs_of "$m"; touched | affected_pkgs "$m"; } | sort -u)"
  return "$bad"
}
lint_flags=(--max-issues-per-linter=0 --max-same-issues=0 --output.text.print-issued-lines=false --output.text.colors=false --show-stats=false)
# unused_new <module>: code the change left unused anywhere in the packages it touched. Issues on
# lines the change did not edit (a helper whose last caller it removed) escape --new-from-rev.
unused_new() {
  local m="$1" ps=() p
  while IFS= read -r p; do [ -z "$p" ] || ps+=("$p"); done <<< "$(pkgs_of "$m")"
  [ "${#ps[@]}" != 0 ] || return 0
  # shellcheck disable=SC2329  # run through compared
  unused() { local q=(); for p in "$@"; do [ ! -d "$p" ] || q+=("$p"); done   # the base may lack a new package
    [ "${#q[@]}" = 0 ] || golangci-lint run --enable-only=unused --path-mode=abs "${lint_flags[@]}" "${q[@]}"; }
  compared "$m" unused "${ps[@]}"
}
# lint_report: with nothing changed, lint judges nothing: count the whole repo's issues instead.
lint_report() {
  local m n=0 st f
  f="$(git ls-files -- '*.go' ':!vendor/' | while IFS= read -r g; do [ ! -f "$g" ] || gofmt -s -l "$g"; done | grep -c . || true)"
  for m in "${mods[@]}"; do
    st=0; (cd "$m" && golangci-lint run "${lint_flags[@]}" ./...) > "$tmp/report" 2>&1 || st=$?
    if [ "$st" -gt 1 ]; then cat "$tmp/report"; note "golangci-lint could not run in module $m (exit $st): its issues were not counted"; fi
    n=$(( n + $(grep -cE '^[^ ]+:[0-9]+(:[0-9]+)?: ' "$tmp/report" || true) ))
  done
  note "nothing changed since the base, so lint and format judged nothing: the repo has $n golangci-lint issue(s) and $f file(s) not gofmt -s clean (counted, not judged)"
}
[ -n "$base" ] || echo "no base revision ($LINT_BASE not found): lint and format judge the whole repo, old issues included"
# Nothing changed since the base (--gate-only on a clean tree): lint has nothing to judge. Read
# before any step, as steps may add files (coverage.out).
untouched=0; [ -z "$base" ] || [ -n "$(touched)" ] || untouched=1

# has_go <module>: the module holds Go files of its own (zap's assets/ holds none: go test fails there).
has_go() { local f; [ -n "$(git ls-files -co --exclude-standard -- "$1/*.go" | while IFS= read -r f; do [ "$(mod_of "$f")" != "$1" ] || { echo y; break; }; done)" ]; }
mods=(); empty=" "
while IFS= read -r m; do
  [ -n "$m" ] || continue
  if has_go "$m"; then mods+=("$m"); else empty="$empty$m "; echo "module $m has no Go files of its own: nothing to build or test there"; fi
done <<< "$(go_modules)"
[ "${#mods[@]}" != 0 ] || { echo "no go.mod at the root or near the changed files: nothing to build"; exit 1; }
echo "Go modules judged: ${mods[*]}"
others=""
while IFS= read -r f; do
  m="$(mod_of "$f")"; case " ${mods[*]} $others$empty" in *" $m "*) ;; *) has_go "$m" && others="$others $m" ;; esac
done <<< "$(git ls-files -co --exclude-standard -- go.mod '*/go.mod')"
# Named in the PR: a module left out is one nobody checked against this change.
[ -z "${others# }" ] || note "Go modules not judged (the change does not touch them, and they do not build against one it touches):$others"

step "go mod tidy (no diff)"
for m in "${mods[@]}"; do in_mod "$m"; judged "$m" go mod tidy -diff; done

step "go vet (whole modules: findings new since the base)"
for m in "${mods[@]}"; do in_mod "$m"; compared "$m" go vet ./...; done

if [ "$untouched" = 1 ]; then
  step "lint report (nothing changed since the base: counted, not judged)"
  lint_report
else
  step "gofmt (changed files)"
  gofmt_new

  step "golangci-lint (issues new since the base)"
  # `|| exit`: bash 3.2 (macOS, a pre-push hook) ignores set -e for a failed (cd && cmd)
  for m in "${mods[@]}"; do in_mod "$m"; lint_new "$m" || exit 1; done

  step "unused code in the changed packages (whole packages, new since the base)"
  for m in "${mods[@]}"; do in_mod "$m"; unused_new "$m"; done
fi

step "go build"
for m in "${mods[@]}"; do in_mod "$m"; (cd "$m" && go build ./...) || exit 1; done

step "go test -race with coverage (each module >= ${COVERAGE_MIN}%; the tests of touched test files must run, none the base runs is skipped)"
i=0
for m in "${mods[@]}"; do
  in_mod "$m"; i=$((i + 1))
  cov="$PWD/coverage.out"; [ "$m" = . ] || cov="$tmp/coverage-$i.out"   # the root's stays where it was
  # -json: which tests ran (hidden_tests); shown as plain go test output.
  go_test "$m" "$tmp/test.json" -race -covermode=atomic -coverprofile="$cov" ./... || exit $?
  skips_new "$m" "$tmp/test.json" || exit 1
  race_left_out "$m" "$tmp/test.json" || exit 1
  new_skipped "$m" "$tmp/test.json" || exit 1
  hidden_tests "$m" "$tmp/test.json" || exit 1
  total="$(cd "$m" && go tool cover -func="$cov" | awk '/^total:/ {sub("%","",$3); print $3}')"
  echo "total coverage in module $m: ${total}%"
  awk -v t="$total" -v m="$COVERAGE_MIN" 'BEGIN { exit !(t >= m) }' \
    || { echo "coverage ${total}% in module $m is below ${COVERAGE_MIN}%"; exit 1; }
done

step "ADVISORY: govulncheck (reports vulnerabilities, never fails the gate)"
# An advisory step never decides the gate, even when it cannot run (no network to vuln.go.dev,
# a proxy refusing it): it says so loudly instead, and the PR body carries the gate log's last lines.
gobin="$(go env GOBIN)"; vst=0
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0 || vst=$?   # pinned: bump on purpose, not by surprise
for m in "${mods[@]}"; do [ "$vst" -ne 0 ] || (cd "$m" && "${gobin:-$(go env GOPATH)/bin}/govulncheck" ./...) || vst=$?; done
case "$vst" in
  0) ;;
  3) note "ADVISORY: govulncheck found vulnerabilities (in the gate log); the gate goes on. Fix them in their own ticket." ;;
  *) note "ADVISORY NOT RUN: govulncheck could not run (exit $vst$([ "$vst" != 137 ] || echo ': out of memory, raise .ticket-to-pr/memory')); the gate goes on without it." ;;
esac

step "integration tests against Postgres, Kafka and Redis (the box's services, else make verify with Docker)"
if [ "${SKIP_INTEGRATION:-0}" = 1 ]; then
  echo "skipped: SKIP_INTEGRATION=1"
elif command -v getent >/dev/null && getent hosts kafka >/dev/null 2>&1; then
  # In the ticket-to-pr local runner's box: no Docker; the runner started the services from
  # .ticket-to-pr/compose.yml and they answer by name.
  make verify-integration PG_ADDR=postgres:5432 KAFKA_BROKERS=kafka:9092 REDIS_ADDR=redis:6379
else
  make verify
fi

echo; echo "ALL CHECKS PASSED"
