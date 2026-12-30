# 単系列での応答時間の最終比較

[計画と判定](../2026-12-30-nuc-qwen4-combined.md)、[全試行の集計](tables.md)。固定部を再利用できる状態で、同じ EFI で高速化前と採用条件を比べる。実機の設定はこの実験によって選び直さない。回答の品質や一般的な能力の評価には使わない。

**platform は外部照合の失敗を保存した。** NUC の新旧 2 方式と従来の 1 スレッドでは全得点が一致したが、Mac 参照で 4 個目の得点が異なった。[停止した記録](results/platform/reference-failed.json)を維持し、通常の `reference.json` と `summary.json` は作成していない。2 問での判定は保留する。

## 保存記録の再生

リポジトリ直下。Python 3.11 以降。保存済みの計測値だけを使い、モデルのダウンロード、通信、秘密鍵の読み込みは行わない。

```bash
set -eo pipefail
z=experiments/2026-12-30-nuc-qwen4-combined
python3 -I -B "$z/replay.py"
python3 -I -B "$z/test_combined.py"
python3 -I -B experiments/2026-12-30-nuc-qwen4-matrix-cost/test_weight_cost.py
python3 -I -B "$z/test_platform.py"
python3 -I -B "$z/platform_control.py" "$z/results"
python3 -I -B "$z/platform_evidence.py" "$z/results"
python3 -I -B "$z/platform_evidence.py" "$z/results" --tables | cmp - "$z/tables.md"
```

[一連の実験の検証](replay.py)は、Q8 単位置から最終比較まで 8 件と、同じログを用いた [重みの共有量の解析](../2026-12-30-nuc-qwen4-matrix-cost.md)について、集計を再生成して保存表との完全一致とターミナルの既定を確認する。既知の intervals と Mac の差は [差の検証](../2026-12-30-nuc-qwen4-serving/drift.py)が再現したときだけ通り、別の差が発生すれば停止する。platform の不一致についても[照合した入力と得点の再現](platform_evidence.py)を検証し、合格に変更しない。元の [combined.py](combined.py) の厳密な照合は platform で停止する。件数は各記録の `results/*/runs.jsonl` のみ。固定部作成と HC の 69 条件の互換性検査を含み、合成入力の単体検査・不一致時の追加の 1 スレッド診断・経路のホスト再生・ターミナルの動作確認を含めない。同じ入力を繰り返したため総数は独立な質問数ではない。

## 実機での測定

[HC の実機測定](../2026-12-30-nuc-qwen4-hc-batch/README.md)を終えた m を使う。モデルの転送、追加配置と検査が済んだ同じ起動状態のまま、他の接続を止めて測る。`ref` は全語彙を出力する固定版の Mac 用参照実装、`d` は前の測定ディレクトリ。ほかの接続先は指定できない。`--raw` はトークン化と各質問の初回の全語彙も手元で検査する。

```bash
set -euo pipefail
z=experiments/2026-12-30-nuc-qwen4-combined
out="$d/combined"
mkdir "$out"
python3 -I -B -u "$z/combined.py" "$out" dedup --run --raw --reference "$ref"
caffeinate -i python3 -I -B -u "$z/combined.py" "$out" platform --run --raw --reference "$ref"
```

各段階は直前までの記録を再生してから開始する。初見 2 問は [入力を固定したコード](combined.py)を参照。外部照合が失敗した場合、ここで停止する。以下は今回と同じ不一致を調べるための独立した手順。全ての照合に成功した場合には `combined.py "$out" long2032 --run --raw` という本来の経路を使う。

## 特定の不一致を再調査する

[不一致の特定](platform_control.py)では、両方式の記録、固定版の全得点のハッシュ、異なる位置の上位 2 件の ID と得点を先に照合する。位置 136 以外や別の差は対象にしない。NUC は同じ m とモデルを保持する。固定部を解放して先頭から 1 本で計算し、終了時に pfast 4 に戻す。Mac は [位置 115 の検査と同じ手順](../2026-12-30-nuc-qwen4-serving/README.md)でビルド環境とモデルを用意する。下の共有スクリプトには `platform` を明示する。既定では元の intervals を扱う。

```bash
set -euo pipefail
test -f "$out/platform/reference-failed.json"
caffeinate -i python3 -I -B -u "$z/platform_control.py" "$out" --run --raw
s=experiments/2026-12-30-nuc-qwen4-serving
caffeinate -i bash "$s/diagnose-host.sh" "$out" "$ref" platform
python3 -I -B "$z/platform_evidence.py" "$out" --raw
```

独立した Mac の検査で生成した生の FP32 結果と中間値は一時的な検証用。保存記録は要約とダイジェストを含む。予測の序数・上位 2 件・全語彙・経路の照合、途中の同じ名前と形の配列の比較、最終混合の算術の再現を行う。記録が一致することは Mac 参照に完全一致したという意味ではない。

## 独立した上限の回帰検査

[事前に計画した](../2026-12-30-nuc-qwen4-combined.md) 2,032 入力と 17 予測。前の単位置版および同じ m の両方式で、全得点と経路、停止位置を照合する。新しい Mac 参照は使わない。長文の結果は保留した判定に含めない。起動ファイル、全入力の得点・中間配列のバイナリ、重み、秘密鍵はリポジトリの実験記録に含めない。

```bash
set -euo pipefail
caffeinate -i python3 -I -B -u "$z/platform_evidence.py" "$out" --run-long --raw
python3 -I -B "$z/platform_evidence.py" "$out" --tables --raw
```
