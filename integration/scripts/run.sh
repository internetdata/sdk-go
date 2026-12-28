#!/bin/bash

# Runs the integration suite against the module as PUBLISHED on the proxy, which
# is the one thing the unit suite cannot check: that suite tests this working
# tree, so it stays green through a tag that was never pushed, a nested module
# that swallowed a file, or an import path a consumer cannot resolve.
#
#   ./scripts/run.sh
#
# Two conditions make the run meaningless rather than failing, and each one skips
# with a reason instead:
#
#   1. Nothing published satisfies the version go.mod requires. Before the first
#      release there is no artifact to test, and unlike an interpreted language a
#      Go test file naming a method that version does not have will not COMPILE,
#      so this gate covers the whole suite rather than one test.
#   2. The staging key is missing. Each test that needs it skips from inside the
#      suite, so the skip and its reason land in the test output rather than in
#      this script's preamble, and a test that needs no key runs regardless.
#
# A proxy that cannot be reached is neither: the run fails, since a skip would
# stay green while nothing checked what an install gets.

set -euo pipefail

cd "$(dirname "$0")/.."

# Read from the requirement rather than written here, because a MAJOR bump
# changes the path: from v2 onwards Go requires it to end in /vN. Hardcoded, a
# v2 release would resolve the bare path, find only the v1 tags, and fail with
# "not a known dependency" - which reads like a proxy problem rather than like
# this file being out of date.
MODULE="$(awk '$1 == "require" && $2 ~ /^github\.com\// {print $2; exit}' go.mod)"
goModBackup=""

if [ -z "$MODULE" ] ; then
    echo "==> FAILED: no github.com requirement in integration/go.mod to test against" >&2
    exit 1
fi

function main() {
    local floor published latest
    floor="$(requiredVersion)"
    published="$(publishedVersions)"
    latest="${published##* }"

    if [ -z "$published" ] || [ "$(newerOf "$floor" "$latest")" != "$latest" ] ; then
        skip "no published ${MODULE} satisfies ${floor}, so there is no released artifact to test"
        return 0
    fi
    echo "==> ${MODULE} ${floor}+ matches published ${published// /, }"

    # go.mod is moved to the newest release for the run and put back afterwards,
    # so a daily run keeps testing whatever is newest instead of pinning the
    # version somebody happened to commit, and a local run leaves no diff behind.
    # The backup path is a global: an EXIT trap runs after main has returned, so
    # a local would be out of scope by the time it fires.
    goModBackup="$(mktemp)"
    cp go.mod "$goModBackup"
    trap restoreGoMod EXIT

    go get "${MODULE}@${latest}"
    go mod tidy
    assertFromTheProxy "$latest"

    go test -count=1 -v ./...
}

# Every tag the module proxy will serve, ascending. This is the resolver `go get`
# itself uses, so the answer is exactly what an install would see. A module with
# no release answers with an empty list. One that does not exist is an error,
# which reads as an empty list only where the proxy itself says there is no such
# module.
#
# Asked from a scratch module rather than this one: while the required version is
# still unpublished, every command that loads THIS module's graph fails, which is
# the state the question is being asked in.
function publishedVersions() {
    local probe versions status
    probe="$(mktemp -d)"
    if ! versions="$(cd "$probe" && go mod init sdkprobe >/dev/null 2>&1 &&
        go list -m -versions -f '{{range .Versions}}{{.}} {{end}}' "$MODULE" 2>"$probe/error")" ; then
        status="$(proxyStatus)"
        if [ "$status" != 404 ] && [ "$status" != 410 ] ; then
            cat "$probe/error" >&2
            echo "==> FAILED: could not ask which versions of ${MODULE} are published (HTTP ${status})" >&2
            rm -rf "$probe"
            return 1
        fi
        versions=""
    elif [ -z "${versions// /}" ] && ! proxyServesNothingToTest ; then
        echo "==> FAILED: go read no versions of ${MODULE}, and the module proxy's list does not bear that out" >&2
        rm -rf "$probe"
        return 1
    fi
    rm -rf "$probe"
    echo "$versions" | tr -s ' ' | sed 's/ $//'
}

# Whether the proxy has no release to test: no list of the module at all, as for a
# major nobody has tagged yet, or a list of versions all older than go.mod requires.
# A block or maintenance page answers 200 too, and `go list` reads one as no
# versions at all, so a list that does hold a newer one was not what `go` was given.
function proxyServesNothingToTest() {
    local answer newest
    answer="$(curl -sL -w '\n%{http_code}' --max-time 60 "$(listURL)")" || return 1
    case "${answer##*$'\n'}" in
        404 | 410) return 0 ;;
        200) answer="${answer%$'\n'*}" ;;
        *) return 1 ;;
    esac
    if grep -qvE '^(v[0-9]+\.[0-9]+\.[0-9]+.*)?$' <<< "$answer" ; then
        return 1
    fi
    newest="$(sort -V <<< "$answer" | tail -1)"
    [ -z "$newest" ] || [ "$(newerOf "$(requiredVersion)" "$newest")" != "$newest" ]
}

# What the first proxy GOPROXY names, or the public one where it names none,
# answers about the module: an HTTP status, or 000 where nothing answered.
function proxyStatus() {
    curl -sL -o /dev/null -w '%{http_code}' --max-time 60 "$(listURL)" || true
}

function listURL() {
    local proxy
    # On the go at hand: one that must first download the go.mod's own prints nothing where it cannot.
    proxy="$(GOTOOLCHAIN=local go env GOPROXY | tr ',|' '\n\n' | grep -m1 '^http' || true)"
    proxy="${proxy:-https://proxy.golang.org}"
    echo "${proxy%/}/${MODULE}/@v/list"
}

function requiredVersion() {
    local line
    line="$(grep -m1 -F "${MODULE} v" go.mod)"
    line="${line%%//*}"
    echo "${line##* }"
}

function newerOf() {
    printf '%s\n%s\n' "$1" "$2" | sort -V | tail -1
}

# The suite is worthless if the toolchain handed it the working tree, and that
# failure is silent: every test passes, against the wrong code. A pseudo-version
# is the same class of mistake, since `@latest` resolves to the tip of the
# default branch when a repository carries no tags at all.
function assertFromTheProxy() {
    local want="$1" version dir replaced
    version="$(go list -m -f '{{.Version}}' "$MODULE")"
    dir="$(go list -m -f '{{.Dir}}' "$MODULE")"
    replaced="$(go list -m -f '{{with .Replace}}{{.Path}}{{end}}' "$MODULE")"

    if [ -n "$replaced" ] ; then
        echo "==> FAILED: ${MODULE} is replaced by ${replaced}, so this would not test the release" >&2
        exit 1
    fi
    if [ "$version" != "$want" ] ; then
        echo "==> FAILED: resolved ${version}, want the published ${want}" >&2
        exit 1
    fi
    case "$dir" in
        "$(go env GOMODCACHE)"/*) ;;
        *)
            echo "==> FAILED: ${MODULE} was built from ${dir}, which is not the module cache" >&2
            exit 1
            ;;
    esac
    echo "==> testing ${MODULE}@${version} from ${dir}"
}

function restoreGoMod() {
    if [ -n "$goModBackup" ] ; then
        mv -f "$goModBackup" go.mod
    fi
}

function skip() {
    echo "==> SKIPPED: $1"
    notice "Integration suite skipped: $1"
}

# Surfaced on the workflow run itself, so a skip is visible without opening the
# log and reading to the end of it.
function notice() {
    if [ "${GITHUB_ACTIONS:-}" = "true" ] ; then
        echo "::notice title=Integration::$1"
    fi
}

main "$@"
