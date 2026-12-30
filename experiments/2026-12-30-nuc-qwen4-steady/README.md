# 継続負荷での照合と測定

[研究記録](../2026-12-30-nuc-qwen4-steady.md)と[固定した確認用2問](questions.json)。同じEFI p の比較と、送信確認を次の計算と重ねる別EFI r の仮想機検査を分ける。

## 版 p の再生

```bash
set -euo pipefail
h=experiments/2026-12-30-nuc-qwen4-steady
python3 -I -B "$h/test_steady.py"
python3 -I -B experiments/2026-12-30-nuc-qwen4-decode10/check_images.py
python3 -I -B "$h/steady_report.py" | cmp - "$h/tables.md"
```

記録の再生にNUCや外部モデルは不要。比較相手は[前の8条件](../2026-12-30-nuc-qwen4-contiguous/README.md)の独立確認から決める。同じNUCの起動を維持したまま、先に確保した全配置を保持する。 `dedup` は初回後に長く生成する2条件の直接比較で、32予測の探索を使い回さない。

### 新たに実機で計測する場合

前段の作業ディレクトリを `d` とし、先に8条件の確認まで実施する。実機への再送やEFI更新は行わない。比較用に作る `paired` 配下の各段階のフォルダは新規に限定する。

```bash
mkdir -p "$d/paired"
for stage in dedup edge long2032 bykey park; do
    flags=()
    case "$stage" in
        bykey|park) flags=(--defer-reference) ;;
    esac
    python3 -I -B -u "$h/steady_study.py" "$d/paired" "$stage" --run --raw "${flags[@]}"
done
python3 -I -B -u "$h/base_control.py" --local "$d" --run runs library moving tour bykey park
python3 -I -B "$h/steady_report.py" "$d/paired" --raw
```

この例は外付けSSDを取り外した場合。接続中は `--defer-reference` を `--reference "$w/smp/reference-all"` に置き換える。保留した外部参照の後日の照合は[前段の手順](../2026-12-30-nuc-qwen4-stream/README.md)と同じ。1スレッドの対照は共通部分の復元を使わず全入力を処理する。最初の248,320個の生の得点と全語彙得点ダイジェスト、全経路ダイジェスト、上位2件と終了を確認する。

## 版 r の検査

[版 q の仮想機での検査](../2026-12-30-nuc-qwen4-stride/README.md)の `bochs_stride.py` をこのフォルダの `bochs_steady.py` に替え、`vm_switch.py` に `--from-line --expect-emit` を指定する。対象を空の仮想機に限定した検査で、旧イメージは p。実モデルの再接続試験には別途 `verify_boot.py` と元の重みが必要。

`Q4 EMIT 1` に対応する版では、`fc-du16-tvfast` と `bc-du16-tvfast` に対する送信方式の比較に `tx-` を最初に付ける。`Q4 EMIT LAST` の4個の値は順番に、予測行数、確認を繰り越した回数、予測行の送信処理中の経過TSC、うち前の行の確認を待った経過TSCである。後者は送信処理中の時間に含め、足し合わせない。通常の行の送信、先頭得点の診断送信は従来と同じ。

版 r の実機での比較は [Q8の計画](../2026-12-30-nuc-qwen4-stride.md#モデル全体での判定を固定)に従う。先頭断片がない状態で p のアプリを終了しない。`r` は新たな作業用ディレクトリで、署名付き起動と再開の仮想機検査に合格し、実機で空の状態での検査と全重みの再転送が済んでから、次を実行する。比較用のQ8別配置を作らない。

```bash
set -euo pipefail
f=experiments/2026-12-30-nuc-qwen4-stream
python3 -I -B -u "$f/prepare.py" "$r" --run
python3 -I -B -u "$h/emit_trials.py" "$r" --run --raw
for key in dedup edge long2032; do
    python3 -I -B -u "$h/stride_model.py" "$r" "$key" --run --raw
done
for key in spans museum; do
    python3 -I -B -u "$h/stride_model.py" "$r" "$key" --run --raw --reference "$w/smp/reference-all"
done
```

`--run` の省略時は記録を再生する。このとき通常は `--reference` とその引数も外す。送信比較で選んだ計算・送信の組合せを固定した上で、Q8の5条件を比較する。確認2問での対照は同じ版 r で動く [p の選抜方式](../2026-12-30-nuc-qwen4-sustained.md)を使い、版の異なる数値から改善率を計算しない。
