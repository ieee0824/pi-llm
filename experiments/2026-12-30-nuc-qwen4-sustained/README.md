# 元の4スレッド方式からの改善

[研究記録と判定条件](../2026-12-30-nuc-qwen4-sustained.md)・[固定した2問](questions.json)・[結果](tables.md)

## 保存記録の再生

リポジトリ直下で実行する。事前に登録した入力の分離、対応する機能、実際の通信記録、IDと得点ビット、専門家の経路、CPU状態、計測順、集計を検査する。NUCも重みも不要。

```bash
set -euo pipefail
k=experiments/2026-12-30-nuc-qwen4-sustained
python3 -I -B "$k/test_sustained.py"
python3 -I -B "$k/sustained_report.py" | cmp - "$k/tables.md"
```

## 実機測定を再現する場合

[直前の比較](../2026-12-30-nuc-qwen4-steady/README.md)の版 p とRAM配置を維持し、同じ条件で以前の計算方式に戻せることを利用する。固定した過去の質問とは入力ID列が異なる。測定には同じ質問を全方式で用い、同じ問いでの再現は新たな確認には含めない。

```bash
set -euo pipefail
mkdir "$d/sustained"
python3 -I -B -u "$k/sustained.py" "$d/sustained" dedup --run --raw
```

`dedup` の選抜が `wu16` の場合だけ同じコマンドで `dedup` を順に `edge` と `long2032` に替えて実行する。次に同じRAMで以下を実行する。

```bash
for key in buckets cycling; do
    python3 -I -B -u "$k/sustained.py" "$d/sustained" "$key" --run --raw --defer-reference
done
python3 -I -B "$k/sustained_report.py" "$d/sustained" --raw
```

外付けSSDを取り外した場合の例。接続時には保留フラグを `--reference "$w/smp/reference-all"` に替える。[後から行う外部照合](../2026-12-30-nuc-qwen4-stream/README.md)では元の記録に対して `--run` を外し、測定値を取り直さない。

## 補足の1スレッド検査

4スレッドの計測が完了した後、選抜には使わない追加照合を同じ入力で1回ずつ行う。以下の `d` は `sustained` の親の作業ディレクトリ。

```bash
h=experiments/2026-12-30-nuc-qwen4-steady
python3 -I -B -u "$h/base_control.py" --local "$d" --run buckets cycling
python3 -I -B "$k/sustained_report.py" "$d/sustained" --raw
```

測定を繰り返さずに保存済みデータから再生するには、最初のコマンドから `--run` を除く。先頭の得点配列を保存していない公開用の記録では、冒頭の保存記録の再生を使う。生の配列については保存されたダイジェストを照合する。
