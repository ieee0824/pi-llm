#!/bin/bash
# Run from pi-llm on Apple Silicon. Run stages in order. Large files remain
# under build, including teachers and all the intermediate weight archives.
set -euo pipefail
b=build/sarashina/mixed
model=build/sarashina/0.5b
dir=experiments/2026-12-22-sarashina-mixed
prev=experiments/2026-12-22-sarashina-fmatrix
export GOMAXPROCS=4 GOMEMLIMIT=5200MiB
mkdir -p "$b"/{dev,memory,samples}
bin="$b/mix"
uniform=(bf16 g512 g448 g256)
first=(control weight block local block-vocab local-vocab)
second=(direct smoothed direct-vocab smoothed-vocab)
last=(exact blend exact-vocab blend-vocab context-exact-vocab)
eligible=(block local block-vocab local-vocab "${second[@]}" context-direct-vocab "${last[@]}")
screen=("${uniform[@]}" "${first[@]}" "${second[@]}" context-direct-vocab "${last[@]}")

check_sources() {
    local sums="$PWD/$prev/0.5b/SHA256SUMS"
    (cd "$model"; shasum -a 256 -c "$sums")
    bash "$dir/fetch.sh"
}
make_plans() {
    local label="$1"
    shift
    "$bin" allocate "$@" | tee "$b/allocate-$label.log"
    "$bin" write "$@" | tee "$b/write-$label.log"
}
measure_models() {
    local split="$1" name
    shift
    mkdir -p "$b/$split"
    for name in "$@"; do
        "$bin" eval "$split" "$name" | tee "$b/$split/$name.log"
    done
}
read_selection() {
    winner="$(sed -n 's/^winner=//p' "$b/selection.txt")"
    matrix="$(sed -n 's/^matrix=//p' "$b/selection.txt")"
    diagnostic="$(sed -n 's/^diagnostic=//p' "$b/selection.txt")"
    [[ -n "$winner" && -n "$matrix" && -n "$diagnostic" ]]
    final=(bf16 g512 g448 g256 control weight block "$matrix" block-vocab)
    case " ${final[*]} " in
        *" $winner "*) ;;
        *) final+=("$winner") ;;
    esac
    case " ${final[*]} " in
        *" $diagnostic "*) ;;
        *) final+=("$diagnostic") ;;
    esac
    final+=("iso-$winner" "small-$winner")
}
measure_memory() {
    local name="$1" n
    for n in plain strip; do
        "$bin" mem "$name" "$n" 0 | tee "$b/memory/$name-$n.log"
    done
    for n in 512 1024; do
        "$bin" mem "$name" kv "$n" | tee "$b/memory/$name-$n.log"
    done
    "$bin" mem "$name" stream 1024 | tee "$b/memory/$name-stream1024.log"
}

case "${1:-}" in
    inputs)
        check_sources
        bash "$prev/build.sh"
        build/sarashina/sarafm pack "$model"
        build/sarashina/sarafm verify "$model"
        build/sarashina/sarafm sweep "$model"
        ;;
    prepare)
        check_sources
        bash "$dir/build.sh"
        "$bin" data | tee "$b/data.log"
        "$bin" extra | tee "$b/extra.log"
        "$bin" near | tee "$b/near.log"
        ;;
    calibrate)
        for job in probe vocab projection scan; do
            "$bin" "$job" | tee "$b/$job.log"
        done
        ;;
    screen)
        make_plans a "${first[@]}"
        make_plans b "${second[@]}"
        make_plans ctx-a context-direct-vocab
        measure_models dev "${uniform[@]}" "${first[@]}" "${second[@]}" context-direct-vocab
        ;;
    extended)
        make_plans c "${last[@]}"
        measure_models dev "${last[@]}"
        ;;
    freeze)
        "$bin" select "${eligible[@]}"
        read_selection
        for size in iso small; do
            "$bin" "$size" "$winner" | tee "$b/allocate-$size.log"
            "$bin" write "$size-$winner" | tee "$b/write-$size.log"
        done
        "$bin" bundle "small-$winner" | tee "$b/bundle.log"
        measure_models dev "iso-$winner" "small-$winner"
        "$bin" report dev "${screen[@]}" "iso-$winner" "small-$winner" | tee "$b/dev/summary.log"
        "$bin" manifest "${screen[@]}" "iso-$winner" "small-$winner"
        printf '%s\n' "${final[@]}" > "$b/frozen.txt"
        shasum -a 256 "$b/manifest.csv" "$b/frozen.txt" "$b/selection.txt" > "$b/freeze.sha256"
        ;;
    confirm)
        read_selection
        shasum -a 256 -c "$b/freeze.sha256"
        "$bin" verify-manifest
        test "$(printf '%s\n' "${final[@]}")" = "$(cat "$b/frozen.txt")"
        measure_models test "${final[@]}"
        ;;
    results)
        read_selection
        "$bin" report test "${final[@]}" | tee "$b/test/summary.log"
        "$bin" robustness "${final[@]}"
        "$bin" figures "$winner" "$matrix" "$diagnostic"
        ;;
    memory)
        read_selection
        measure_memory block
        if [[ "$winner" != block ]]; then measure_memory "$winner"; fi
        (cd "$b/package"
         for mode in ask ask-compact; do
             ../mix "$mode" "$PWD" 6 '日本の首都はどこですか。' | tee "../memory/bundle-$mode.log"
         done)
        ;;
    audit)
        read_selection
        mkdir -p "$b/audit"
        for name in "$winner" "small-$winner"; do
            "$bin" audit-kv "$name" | tee "$b/audit/$name.log"
        done
        ;;
    samples)
        read_selection
        for name in bf16 g512 block "$winner"; do
            "$bin" examples "$name" | tee "$b/samples/$name.log"
        done
        ;;
    extend)
        read_selection
        mkdir -p "$b/samples64"
        for name in "$winner" bf16 g512 block; do
            "$bin" extend "$name" | tee "$b/samples64/$name.log"
        done
        ;;
    export)
        read_selection
        out="$dir/results"
        mkdir -p "$out"/{dev,test,plans,memory,samples,samples64,audit}
        cp "$b"/{probe,projection,vocab,scan,manifest}.csv "$out/"
        cp "$model"/{extra,near}.csv "$out/"
        cp "$b"/{selection.txt,frozen.txt,freeze.sha256,bundle.log,data.log,accuracy.svg,allocation.svg} "$out/"
        cp "$b"/allocate-*.log "$out/"
        cp "$b/dev/summary.csv" "$out/dev/"
        cp "$b/test/"{summary,intervals,macro,terms}.csv "$out/test/"
        for name in "${screen[@]}" "iso-$winner" "small-$winner"; do
            cp "$b/dev/$name.csv" "$out/dev/"
            if [[ -f "$b/plans/$name.json" ]]; then
                cp "$b/plans/$name.json" "$out/plans/"
            fi
        done
        for name in "${final[@]}"; do
            cp "$b/test/$name.csv" "$out/test/"
            if [[ -f "$b/plans/$name.csv" ]]; then cp "$b/plans/$name.csv" "$out/plans/"; fi
        done
        for name in block "$winner"; do
            cp "$b/memory/$name-"{plain,strip,512,1024,stream1024}.log "$out/memory/"
        done
        cp "$b/memory/"bundle-ask*.log "$out/memory/"
        for name in "$winner" "small-$winner"; do
            cp "$b/audit/$name."{csv,log} "$out/audit/"
        done
        for name in bf16 g512 block "$winner"; do
            cp "$b/samples/$name.csv" "$out/samples/"
            cp "$b/samples64/$name."{csv,log} "$out/samples64/"
        done
        (cd "$out"; find . -type f ! -name SHA256SUMS -print | LC_ALL=C sort | xargs shasum -a 256 > SHA256SUMS)
        ;;
    *) echo 'inputs prepare calibrate screen extended freeze confirm results memory audit samples extend export' >&2; exit 2 ;;
esac
