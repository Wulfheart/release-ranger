#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/coverage"
if [[ $(go env GOOS) == darwin ]]; then
  # Use Go 1.23 or newer on macOS to emit the required LC_UUID.
  export GOFLAGS="${GOFLAGS:-} -ldflags=-B=gobuildid"
fi

go test -count=1 -cover ./... -args -test.gocoverdir="$work/coverage"

# Execute exits on a Cobra error. Exercise that path outside the test process.
go build -cover -o "$work/rer" .
status=0
GOCOVERDIR="$work/coverage" "$work/rer" unknown-command >"$work/output" 2>&1 || status=$?
if [[ $status != 1 ]] || ! grep -Fq 'unknown command "unknown-command"' "$work/output"; then
  cat "$work/output" >&2
  exit 1
fi

echo "Coverage with the production dependencies"
go tool covdata percent -i="$work/coverage"

# The real parser always accepts v0.0.0. Only this test uses a failing
# wrapper around the pinned semver version, via a temporary module file.
version=$(go list -m -f '{{.Version}}' github.com/Masterminds/semver)
cp go.mod "$work/fault.mod"
cp go.sum "$work/fault.sum"
go mod edit -modfile="$work/fault.mod" \
  -replace=github.com/Masterminds/semver=./core/testdata/semver \
  -require=semver.test/original@v0.0.0 \
  -replace=semver.test/original=github.com/Masterminds/semver@"$version"
go test -count=1 -cover -modfile="$work/fault.mod" -tags=parserfailure \
  -run '^TestBaselineParserFailure$' ./core -args -test.gocoverdir="$work/coverage"

echo "Combined coverage including the parser failure"
go tool covdata percent -i="$work/coverage"
go tool covdata textfmt -i="$work/coverage" -o="$work/coverage.out"
awk 'NR > 1 && $2 > 0 && $3 == 0 { print "Uncovered:", $1; failed = 1 }
     END { exit failed || NR < 2 }' "$work/coverage.out"
