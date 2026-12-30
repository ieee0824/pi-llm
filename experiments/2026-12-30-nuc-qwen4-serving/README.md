# 長い出力で見つかった丸め差と、上限までの速度

[計画と結果](../2026-12-30-nuc-qwen4-serving.md)・[Q8 の比較](../2026-12-30-nuc-qwen4-q8/README.md)・[行列の同時処理](../2026-12-30-nuc-qwen4-joint/README.md)

## 実験の状態

**最初の外部照合は不一致で中断した。** 実機での速度試行は 2 方式とも完了し、旧単位置版とも全語彙が一致した。固定 Mac CPU 参照とは 128 予測のうち 1 予測だけで得点が異なった。厳密な成功を示す `intervals/reference.json` は存在しない。代わりに中断時の実機記録、追加した [base 1 の記録](results/diagnose/base.json)、[Mac 参照の摘要](results/diagnose/mac-discrepancy.json)、[中間値の差](results/diagnose/trace.json)、[出力層の再計算](results/diagnose/head.json)を保存した。後続の長文は既存の NUC の挙動に対する別の回帰検査。

## モデルや実機なしで再計算

リポジトリのルートから Python 3.11 以上で実行する。先の研究の選択を再生し、順序・実機との全通信記録・ジョブ数・CPU 状態・出力ダイジェストを照合する。`REFERENCE_MISMATCH` は発見した不一致を再確認できたという意味。Mac 照合を成功扱いにはしない。生の全語彙や中間値は配布していない。集計された差と記録の対応を検査し、全要素の再計算には下の手順を使う。

```bash
set -euo pipefail
v=experiments/2026-12-30-nuc-qwen4-serving
python3 -I -B "$v/test_serving.py"
python3 -I -B "$v/test_drift.py"
python3 -I -B "$v/drift.py" "$v/results" --long
```

各方式 4 周の範囲と中央値は [128 予測の観測値](results/diagnose/measured.json)と [2,048 位置の回帰検査](results/long2032/summary.json)に分けた。継続表示 `tps`、後続予測 `predictions_per_s`、入力時間を含む全表示数/秒 `full_tps` は別。各要求の連続受信間隔は終了予測までを含み、p95 は小さい順に個数の 95% を切り上げた順位。

## 同じ実機で最初の照合まで進める

署名付き起動で j を検証し、同じ重みを RAM に送り、415 行列を配置済みとする。4 スレッドで各要求の先頭 16 ID を復元する。下の計時は実機を専有する。`--run` なしでは新しい要求を送らない。生成されたコードは実行しない。

```bash
set -euo pipefail
v=experiments/2026-12-30-nuc-qwen4-serving
w=build/nuc/qwen-moe
out=$(mktemp -d "$w/serving.XXXXXXXX")
caffeinate -i python3 -I -B -u "$v/serving.py" "$out" intervals --run --raw --reference "$w/reference"
```

今回の固定版では最後に `prediction discrepancy in tokens` で停止する。ログの上位 2 件には ID と得点ビットが入っている。原因が同じと確認できた場合の追加検査を以下に示す。異なる失敗のときはこの続きに進まない。

## 独立した診断

同じシェルで実行する。[事前準備](../2026-12-29-nuc-qwen4-smp/README.md)の環境変数に加えて、`Q4_CACHE` は検証済みの 3 分割 GGUF があるディレクトリを指す。コールバックは位置 115 だけ。検査用のバイナリが最初の 40 予測を変えていないことも調べる。別々の演算と明示的な FMA でそれぞれ 2,048 入力を作り、同じ GGML の量子化と内積で全得点を再現する。0 番から数えて変わるのはブロック 21 の要素 8、つまり 680 番だけ。ブロックのバイト番号はスケール 2 バイトを含むので 10。

```bash
set -euo pipefail
caffeinate -i python3 -I -B -u "$v/diagnose.py" "$out" --run --raw
caffeinate -i bash "$v/diagnose-host.sh" "$out" "$w/reference"
python3 -I -B "$v/drift.py" "$out" --raw
```

`--run-long` だけが追加の長文測定を実行する。元の実験を通過した場合は通常の [serving.py](serving.py) の `long2032` 経路を使う。ここでの回帰検査は案件固有の不一致が再現した場合に限定する。

```bash
set -euo pipefail
caffeinate -i python3 -I -B -u "$v/drift.py" "$out" --raw --run-long
python3 -I -B "$v/drift.py" "$out" --raw --long
```

実機のジョブ数は g の実測から、793 × 実評価位置数 + 36 × 予測数を基準とする。2 位置で 1 回、4 位置で 3 回を領域ごとに差し引く。GDN の QKVZ で 60、通常注意の Q/K/V までで 100、両方の出力射影までで 140。複数行列の指示をまとめる場合は [行列別の計数](../2026-12-30-nuc-qwen4-joint/joint.py)で求めた削減分も差し引く。
