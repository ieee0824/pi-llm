#!/bin/bash
# ELYZA-tasks-100 by ELYZA, Inc. CC BY-SA 4.0. Local evaluation only.
set -euo pipefail
rev=240fc800c4695d86ce0f32a713e199cd2ba66ab6
dir=build/sarashina/mixed/elyza
mkdir -p "$dir"
for f in test.csv LICENSE README.md; do
    case "$f" in
        test.csv) id=ad695f09f17a4a6654b3856c3209d7dc737882bb ;;
        LICENSE) id=7d4f96c54aa155a17387e64501c50b6a0469932c ;;
        README.md) id=2a08a9b20866235223517417d1637139f7fee773 ;;
    esac
    if [[ ! -e "$dir/$f" ]]; then
        curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 --connect-timeout 20 \
          "https://huggingface.co/datasets/elyza/ELYZA-tasks-100/resolve/$rev/$f" -o "$dir/$f.part"
        test "$(git hash-object --no-filters "$dir/$f.part")" = "$id"
        mv "$dir/$f.part" "$dir/$f"
    fi
    test "$(git hash-object --no-filters "$dir/$f")" = "$id"
done
(cd "$dir"; shasum -a 256 test.csv LICENSE README.md)
