#!/bin/bash
# From pi-llm. Export only tracked sources; do not touch the FMatrix checkout.
set -euo pipefail
rev=b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77
dest="$PWD/build/sarashina"
export GOCACHE="${GOCACHE:-$PWD/build/gocache}"
if [[ -z "${SDKROOT:-}" && -d /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk ]]; then
    export SDKROOT=/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk
fi
src="$(cd "$(dirname "$0")" && pwd)/src"
mkdir -p "$dest"
work="$(mktemp -d "$dest/fmatrix.XXXXXXXX")"
git -C "${1:-../fmatrix}" archive "$rev" -- '*.go' '*.s' go.mod go.sum | tar -xf - -C "$work"
mkdir -p "$work/cmd/sarafm"
cp "$src"/*.go "$work/cmd/sarafm/"
cd "$work"
go test -buildvcs=false -tags=sarafm ./cmd/sarafm
go build -buildvcs=false -tags=sarafm -o "$dest/sarafm" ./cmd/sarafm
