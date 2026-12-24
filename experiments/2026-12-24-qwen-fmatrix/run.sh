#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
s=experiments/2026-12-24-qwen-fmatrix
o=build/qwen-fmatrix
fm=${FMATRIX:-../fmatrix}
base=5612de581b372482b19626b2ba95f7c140ef33a3
rev=204f13197674bab4e382cbfb241d44036344907d
export GOWORK=off
export GOCACHE=${GOCACHE:-"$PWD/build/gocache"}
if [ "$(uname -s)" = Darwin ] && [ -d /Library/Developer/CommandLineTools ]; then
    export DEVELOPER_DIR=${DEVELOPER_DIR:-/Library/Developer/CommandLineTools}
    export SDKROOT=${SDKROOT:-"$DEVELOPER_DIR/SDKs/MacOSX.sdk"}
fi
mkdir -p "$o"
compile() {
    work=$(mktemp -d "${TMPDIR:-/tmp}/qwf.XXXXXX")
    trap 'rm -rf -- "$work"' EXIT
    git archive "$base" -- go.mod go.sum internal/qwen cmd/qwenpack | tar xf - -C "$work"
    mkdir "$work/fmatrix"
    git -C "$fm" archive "$rev" -- go.mod go.sum '*.go' '*.s' '*.h' | tar xf - -C "$work/fmatrix"
    cp "$s"/*.go "$work/cmd/qwenpack/"
    cp "$s/adapter/bridge.go" "$work/fmatrix/lowbit/"
    cp "$s/adapter/literal.go" "$work/fmatrix/"
    (
        cd "$work"
        sed -i.bak 's/^func main() {/func originalMain() {/' cmd/qwenpack/main.go
        go mod edit -go=1.27.5 -require=fmatrix@v0.0.0 -replace=fmatrix=./fmatrix -require=golang.org/x/sys@v0.42.0
        cat fmatrix/go.sum >>go.sum
        go test -tags qwf -mod=mod ./cmd/qwenpack ./internal/qwen
        go build -buildvcs=false -tags qwf -mod=mod -o "$OLDPWD/$o/study" ./cmd/qwenpack
    )
}
case "${1:-build}" in
    build) compile ;;
    outputs)
        compile
        "$o/study" pack compact literal
        "$o/study" control
        ;;
    *) "$o/study" "$@" ;;
esac
