#!/bin/bash
set -euo pipefail
study=experiments/2026-12-24-asm-comparison
dir=build/asm-comparison
export GOCACHE="${GOCACHE:-$PWD/build/gocache}"
export SDKROOT="${SDKROOT:-/Library/Developer/CommandLineTools/SDKs/MacOSX.sdk}"
mkdir -p "$dir"
dest=$(mktemp -d "$dir/trial.XXXXXXXX")
echo "dest=$dest"
work=$dest/src
mkdir -p "$work/cmd/mix"
git -C "${FMATRIX_DIR:-../fmatrix}" archive b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77 -- '*.go' '*.s' go.mod go.sum | tar -xf - -C "$work"
for f in experiments/2026-12-22-sarashina-fmatrix/src/*.go; do
  if [[ "${f##*/}" != main.go ]]; then cp "$f" "$work/cmd/mix/"; fi
done
cp experiments/2026-12-22-sarashina-mixed/src/*.go "$study/compare.go" "$study/qwen_tokenizer.go" "$work/cmd/mix/"
(cd "$work" && go build -buildvcs=false -tags=sarafm -o ../model ./cmd/mix)
if [ $# -eq 0 ]; then set -- sarashina-1b qwen-0.5b qwen-1.5b; fi
for name in "$@"; do
  case "$name" in
    sarashina-1b)
      echo 'c1bdf6f4b9098581fa8e15533c7cef929e83d1cf1144532c4a65870d21cd18e8  build/sarashina/1b/model-00001-of-00001.safetensors' | shasum -a 256 -c -
      echo '008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277  build/sarashina/1b/tokenizer.model' | shasum -a 256 -c - ;;
    qwen-0.5b|qwen-1.5b)
      if [[ "$name" == qwen-0.5b ]]; then
        sha=f9523886352217ded3aeeef552b381af79d568c6d49a4b9e423288cea56b0a44
      else
        sha=c1b9b30e907950516ba3c646bdf570d8084c25a6410a0cdca80cf04b11bc13a8
      fi
      echo "$sha  $dir/$name/model.safetensors" | shasum -a 256 -c -
      echo "c0382117ea329cdf097041132f6d735924b697924d6f6fc3945713e96ce87539  $dir/$name/tokenizer.json" | shasum -a 256 -c -
      echo "959e7f1d9a1b7641a6d6ce05ca97b75c7894fcb66cbe5a040406458fb1128ee4  $dir/$name/tokenizer_config.json" | shasum -a 256 -c -
      go test -tags=qwencheck -buildvcs=false -count=1 "./$study" -run "^TestQwenInputIDs$" ;;
    *) exit 2 ;;
  esac
  mkdir -p "$dest/$name"
  "$dest/model" compare-asm "$name" "$dest/$name" | tee "$dest/$name/run.log"
done
