#!/bin/bash
# Build the Mac-only experiment in a fresh copy of the pinned FMatrix sources.
set -euo pipefail
rev=b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77
dest="$PWD/build/sarashina/mixed"
if [[ "${2:-}" == "zero" ]]; then dest="$PWD/build/sarashina/zero"; fi
if [[ "${2:-}" == "ttd" ]]; then dest="$PWD/build/sarashina/ttd"; fi
if [[ "${2:-}" == "kv2048" ]]; then dest="$PWD/build/sarashina/kv2048"; fi
export GOCACHE="${GOCACHE:-$PWD/build/gocache}"
if [[ -z "${SDKROOT:-}" && -d /Library/Developer/CommandLineTools/SDKs/MacOSX.sdk ]]; then
    export SDKROOT=/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk
fi
src="$PWD/experiments/2026-12-22-sarashina-fmatrix/src"
extra="$(cd "$(dirname "$0")" && pwd)/src"
mkdir -p "$dest"
work="$(mktemp -d "$dest/fmatrix.XXXXXXXX")"
git -C "${1:-../fmatrix}" archive "$rev" -- '*.go' '*.s' go.mod go.sum | tar -xf - -C "$work"
mkdir -p "$work/cmd/mix"
for f in "$src"/*.go; do
  if [[ "${f##*/}" != main.go ]]; then cp "$f" "$work/cmd/mix/"; fi
done
cp "$extra"/*.go "$work/cmd/mix/"
if [[ "${2:-}" == "zero" ]]; then
  cp "$PWD"/ja/sarashina/host/*.go "$work/cmd/mix/"
elif [[ "${2:-}" == "ttd" ]]; then
  cp "$PWD"/experiments/2026-12-22-sarashina-ttd/src/*.go "$work/cmd/mix/"
elif [[ "${2:-}" == "kv2048" ]]; then
  cp "$PWD"/ja/sarashina/host/*.go "$PWD"/experiments/2026-12-23-sarashina-kv2048/src/*.go "$work/cmd/mix/"
fi
cd "$work"
go test -buildvcs=false -tags=sarafm ./cmd/mix
go build -buildvcs=false -tags=sarafm -o "$dest/mix" ./cmd/mix
