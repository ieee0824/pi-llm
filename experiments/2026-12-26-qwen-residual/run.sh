#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
d=experiments/2026-12-26-qwen-residual
old=experiments/2026-12-24-qwen-fmatrix
o=build/qwen-residual
# Same archived paths as 8f7c3b3, at the public main revision.
base=1a87e72e3b56f46ce9a905fbb32d295fdf82e3a3
rev=146538b6e63db4ad1a26b4e37c10755fe4ebdee4
fm=${FMATRIX:-../fmatrix}
export GOWORK=off
export GOCACHE=${GOCACHE:-"$PWD/build/gocache"}
if [[ $(uname) = Darwin && -d /Library/Developer/CommandLineTools ]]; then
    export DEVELOPER_DIR=${DEVELOPER_DIR:-/Library/Developer/CommandLineTools}
    export SDKROOT=${SDKROOT:-"$DEVELOPER_DIR/SDKs/MacOSX.sdk"}
fi
mkdir -p "$o"
compile() {
    work=$(mktemp -d "${TMPDIR:-/tmp}/qres.XXXXXXXX")
    trap 'rm -rf -- "$work"' EXIT
    git archive "$base" -- go.mod go.sum internal/qwen cmd/qwenpack "$old" | tar xf - -C "$work"
    mkdir "$work/fmatrix"
    git -C "$fm" archive "$rev" -- go.mod go.sum '*.go' '*.s' '*.h' | tar xf - -C "$work/fmatrix"
    cp "$work/$old"/*.go "$work/cmd/qwenpack/"
    cp "$work/$old/adapter/bridge.go" "$work/fmatrix/lowbit/"
    cp "$work/$old/adapter/literal.go" "$work/fmatrix/"
    cp "$d"/*.go "$work/cmd/qwenpack/"
    cp "$d/adapter/matched.go" "$work/fmatrix/internal/indexpanel/"
    cp "$d/adapter/panel.go" "$work/fmatrix/"
    (
        cd "$work"
        sed -i.bak 's/^func main() {/func originalMain() {/' cmd/qwenpack/main.go
        sed -i.bak 's/^func main() {/func studyMain() {/' cmd/qwenpack/study.go
        go mod edit -go=1.27.5 -require=fmatrix@v0.0.0 -replace=fmatrix=./fmatrix -require=golang.org/x/sys@v0.42.0
        cat fmatrix/go.sum >>go.sum
        go test -count=1 -tags qwf -mod=mod ./cmd/qwenpack ./internal/qwen
        go vet -tags qwf -mod=mod ./cmd/qwenpack ./internal/qwen
        go build -buildvcs=false -tags qwf -mod=mod -o "$OLDPWD/$o/study" ./cmd/qwenpack
    )
}
record_result() {
    local name=$1
    shift
    "$o/study" "$@" | tee "$o/$name.log"
}
case "${1:-build}" in
    build) compile ;;
    reproduce)
        compile
        record_result reference verify-old
        record_result survey survey
        record_result fixed pack flat2 flat3 match2 match3
        record_result ans pack wrap2 wrap3 clip2 clip3 peak2 peak3
        record_result probe probe
        record_result extra pack flag2 flag3 direct2 direct3 ends2 ends3
        record_result tune pack tune2 tune3
        record_result mix mix
        record_result dot dot
        record_result controlled controlled
        record_result audit audit
        record_result report report
        record_result replay replay best bestMix
        for table in sizes pages dots sparsity probe best bestMix same4 tune4 audit; do
            cmp "$o/$table.csv" "$d/$table.csv"
        done
        ;;
    winners)
        compile
        record_result reference verify-old
        record_result winners winners best bestMix
        ;;
    *) "$o/study" "$@" ;;
esac
