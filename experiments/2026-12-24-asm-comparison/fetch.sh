#!/bin/bash
# Fetch public data only. Do not download or evaluate model code.
set -euo pipefail
for size in 0.5B 1.5B; do
  case "$size" in
    0.5B) rev=ea3f2471cf1b1f0db85067f1ef93848e38e88c25; digest=f9523886352217ded3aeeef552b381af79d568c6d49a4b9e423288cea56b0a44 ;;
    1.5B) rev=2e1fd397ee46e1388853d2af2c993145b0f1098a; digest=c1b9b30e907950516ba3c646bdf570d8084c25a6410a0cdca80cf04b11bc13a8 ;;
  esac
  base="https://huggingface.co/Qwen/Qwen2.5-Coder-$size-Instruct/resolve/$rev"
  dir=build/asm-comparison/qwen-${size%B}b
  mkdir -p "$dir"
  if [[ "${1:-all}" != weights ]]; then
    for file in config.json generation_config.json tokenizer_config.json tokenizer.json vocab.json merges.txt LICENSE README.md; do
      [ -s "$dir/$file" ] && continue
      curl -fLsS --connect-timeout 20 --max-time 120 --retry 3 "$base/$file" -o "$dir/$file.part"
      mv "$dir/$file.part" "$dir/$file"
      echo "$dir/$file"
    done
  fi
  if [[ "${1:-all}" != config ]]; then
    file="$dir/model.safetensors"
    if [[ ! -s "$file" ]]; then
      curl -fLsS -C - --connect-timeout 20 --max-time 1500 --retry 3 "$base/model.safetensors" -o "$file.part"
      echo "$digest  $file.part" | shasum -a 256 -c -
      mv "$file.part" "$file"
    else
      echo "$digest  $file" | shasum -a 256 -c -
    fi
  fi
done
