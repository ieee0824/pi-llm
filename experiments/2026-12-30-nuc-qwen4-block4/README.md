# Q8 の同じ重みで一度に 4 位置を処理する

[実験の計画と結果](../2026-12-30-nuc-qwen4-block4.md) ・ [全条件の数値](tables.md) ・ [複数行列の準備をまとめた実験](../2026-12-30-nuc-qwen4-joint/README.md) ・ [ターミナル](../../nuc/QWEN4.md)

同じ入力で異なる行列を使う j に続き、k では同じ行列で異なる位置の入力を使う。前者は準備と同期、後者は重みの読み出しを節約する。1 系列で既知の入力だけを対象にする。生成中の未知の位置はまとめない。

| `--prefill` | 注意の入力側の 2,048 列 | 共有専門家の gate、up | 共有専門家の down |
|---|---|---|---|
| proj4 | 2 + 2 | 単位置 | 単位置 |
| share4 | 2 + 2 | 2 + 2 | 2 + 2 |
| quad4 | 4 | 単位置 | 単位置 |
| both4 | 4 | 4 | 2 + 2 |

4 位置がそろう場合の比較。2 位置の組は対のまま。4,096 列では 1 位置 8 行の重みが 34,816 バイトある。状態保存の間に 4 位置を処理すると 128 KiB の制限を超えるので 2 位置ずつ処理する。[共有専門家の中間値](../../nuc/src/qwen4/decoder/prefill/experts.rs)は、使い終わった注意の作業領域に保存する。gate と up から各位置の非線形出力を作り、down の入力は新たに変換する。各位置で選ぶ 8 専門家と順序は固定。重みの読出し量の比較では[内積](../../nuc/src/qwen4/quant/panel.rs)の命令が読むバイト数を数える。キャッシュ経由か DRAM からかは識別していない。

## 保存した数値の再計算

リポジトリのルートで実行する。Python 3.11 以上を使う。実機・モデル・LAN・秘密鍵は不要。h と j の選択から順に再生し、k の空の状態での合成検査、開発、境界、未使用 2 問、追加の長い生成を検査する。

```bash
set -eo pipefail
k=experiments/2026-12-30-nuc-qwen4-block4
for t in "$k"/test_*.py; do python3 -I -B "$t"; done
python3 -I -B "$k/summarize.py" --firmware-only
python3 -I -B "$k/summarize.py" | cmp - "$k/tables.md"
python3 -I -B "$k/long_output.py" "$k/results" by_length
```

各段階の `wire.log` は通信記録、`runs.jsonl` は時刻や出力・照合用の値、`summary.json` は範囲・中央値と判定。詳細検査では全予測全語彙の FP32 と経路・係数をダイジェストで照合する。毎回の上位 2 件の ID・得点ビット、停止、最初の全得点、作業数、状態復元も検査する。検査と共通 16 ID の作成を時間比較から外す。単位の定義は [Q8 比較](../2026-12-30-nuc-qwen4-q8/README.md)と同じ。過去に [Mac と差があった intervals](../2026-12-30-nuc-qwen4-serving.md) は NUC の回帰検査だけに使う。参照の再計算が失敗した場合はその段階で止まり、合格した参照ファイルを作らない。

## 新規の実機測定

[SMP の準備](../2026-12-29-nuc-qwen4-smp/README.md)の最初のコードブロックでモデル、数学の丸め表、署名鍵と仮想機を用意し、新しいディレクトリ `d` にビルドする。以下は、常駐中の j と同一の検証済み旧版を `old` に指定した場合。過去の測定に使ったハッシュはログの照合用。別ビルドではそのファイルのハッシュで検証する。

```bash
set -euo pipefail
k=experiments/2026-12-30-nuc-qwen4-block4
bash "$p/build-reference.sh"
ref="$w/reference"
python3 -I -B "$k/inspect_loops.py" "$efi" > "$d/image.json"
python3 -I -B -u "$k/bochs_block.py" build/nuc/25/bochs "$efi" "$d/bochs-k" | tee "$d/bochs-k.log"
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" --from-joint
grep -Fx "Q4_VM_OK $sha" "$d/boot.log"
grep -Fx "Q4_SWITCH_VM_OK $sha" "$d/switch.log"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --from-joint --check
```

NUC の専用ランチャー、直結 LAN、上の署名付き仮想機検査の合格、転送先を確認する。次の操作は常駐中の j を終了して RAM のモデルを解放し、k に切り替える。USB・BIOS・内蔵 SSD には書かない。新しいアプリで合成検査が通った後、Q4_K_M の 3 分割から全 491 区画を平文で直結先の RAM に送る。1 要求ずつ送信する。初回の `develop` が 415 行列の追加配置を作る。

```bash
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" --from-joint --log "$d/board.log"
python3 -I -B -u "$k/block_probe.py" "$d/micro" --run
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log" > "$d/receipt.json"
for phase in develop edge; do
  caffeinate -i python3 -I -B -u "$k/blocks.py" "$d" "$phase" --run --raw
done
caffeinate -i python3 -I -B -u "$k/blocks.py" "$d" confirm --run --raw --reference "$ref"
caffeinate -i python3 -I -B -u "$k/long_output.py" "$d" intervals --run --raw
caffeinate -i python3 -I -B -u "$k/long_output.py" "$d" by_length --run --raw --reference "$ref"
```

`--run` と `--reference` を外すと既存の測定を再生する。`--raw` は手元の初回全語彙のバイナリと tokenizer が必要。公開用のディレクトリに鍵、モデル、EFI、生のスコアは含めない。モデルの生成したコードは実行しない。
