#!/bin/bash
# Run from pi-llm. Pin revisions and LFS digests to the original SB Intuitions uploads.
set -euo pipefail
fetch() {
    local size=$1 rev=$2 hash=$3 file dest dir url
    dir="build/sarashina/$size"
    mkdir -p "$dir"
    url="https://huggingface.co/sbintuitions/sarashina2.2-$size-instruct-v0.1/resolve/$rev"
    for file in model-00001-of-00001.safetensors config.json model.safetensors.index.json \
        LICENSE README.md generation_config.json special_tokens_map.json tokenizer.model tokenizer_config.json; do
        dest="$dir/$file"
        if [[ ! -f "$dest" ]]; then
            echo "Getting $dest"
            curl --proto '=https' --proto-redir '=https' -fsSL --retry 5 --connect-timeout 20 \
                --speed-limit 4096 --speed-time 60 -C - "$url/$file" -o "$dest.part"
            case "$file" in
                *.safetensors) echo "$hash  $dest.part" | shasum -a 256 -c - ;;
                tokenizer.model) echo "008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277  $dest.part" | shasum -a 256 -c - ;;
            esac
            mv "$dest.part" "$dest"
        fi
    done
    echo "$hash  $dir/model-00001-of-00001.safetensors" | shasum -a 256 -c -
    echo "008293028e1a9d9a1038d9b63d989a2319797dfeaa03f171093a57b33a3a8277  $dir/tokenizer.model" | shasum -a 256 -c -
}
fetch 0.5b e4b9aacc3f644893d0179847946ef6c58d868f29 3d886d5ba826134c408fee95666240ae2dc1372e944b7521c8448d4def08502f
fetch 1b 08cf5a8ae579be0fb5a9f802dda8a26acbc94951 c1bdf6f4b9098581fa8e15533c7cef929e83d1cf1144532c4a65870d21cd18e8
