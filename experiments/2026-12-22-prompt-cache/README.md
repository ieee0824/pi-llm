# 入力の文字をもう一度候補にする

[仮説、調査、事前に決めた基準、判定](../2026-12-22-prompt-cache.md)。日本語の小型モデルの出力を混ぜる。CPUのキャッシュ設定は触らない。数値の手元での確認には原文と重みは不要。

## 集計を再現する

MacのGo、CGO、Metalを使用。リポジトリ直下で実行する。動作を確認するテストと、保存した9試行から表を作り直して照合するテストは以下。

```sh
export CGO_ENABLED=1
prompt_cache_test() {
    go test -buildvcs=false -tags metal,pixelsampler -count=1 -v -timeout 20h ./internal/train -run "^TestPromptCache(${1})$"
}
prompt_cache_test 'Rules|Memory'
NC_SUMMARY=archive prompt_cache_test Summary
```

## 元の文字列とモデルから評価する

[地の文](../2026-12-22-more-prose/README.md)、[物語](../2026-12-22-return-story/README.md)の順で必要な原文・データ分割とBase（Target）・New・Calmの重みを用意する。以下は同じシェルで実行する。以前の窓の照合には、そこから参照する実験の入力も使う。作成済みの評価があると重みとローカルの生成文・記録を照合するので、評価をやり直す場合は別の作業コピーを使う。

```sh
folder=experiments/2026-12-22-prompt-cache
shasum -a 256 -c "$folder/code.sha256"
NC_DATA=1 prompt_cache_test Data
shasum -a 256 -c "$folder/data.sha256"
shasum -a 256 -c "$folder/models.sha256"
NC_VERIFY=1 prompt_cache_test Check
NC_EVAL=42,77,123 prompt_cache_test Eval
NC_SUMMARY=all prompt_cache_test Summary
```

`NC_BASE=Base`、`NC_BASE=New`、`NC_BASE=Calm` のいずれかを指定すると一部のモデルだけを採点できる。開発は128本、評価は192本。原文・生成文は `build/prompt-cache/` に置き、リポジトリには含めない。

## 表の読み方

- [sources.csv](sources.csv) に出典ID、先頭の文字位置、窓のSHA-256。過去に見た作家でも訓練には入れていない。開発窓は類似度の倍率と混合量の選択専用。
- [development.csv](development.csv) の `lambda` は記憶の混合率、`scale` はコサイン類似度への係数。選択したCountとKeyを `selected` で示す。
- [prediction.csv](prediction.csv) の `better` と `worse` は原文の正解文字の確率がRawから上がった位置と下がった位置。`gain_bits` は前者の合計改善ビット数、`cost_bits` は後者の合計悪化ビット数。先頭32字中の登場有無は1字目も含めて数える。記憶には手前の状態が取れる2〜32字目を置く。`Same` はKeyと同じ混合量で一様な頻度を使う。`Other` は隣の入力の記憶を借りる。後の二つは原文のみ。
- [generations.csv](generations.csv) は64字の生成での周期、重複4字、書き出しに存在する4字。1本の4字窓は61か所。[paired.csv](paired.csv) は同じ書き出しで反復が消えた本数と増えた本数。例の番号は0始まりの通し番号、該当なしの場合は−1。
- [overview.csv](overview.csv) は3試行の平均と標本標準偏差。[contrasts.csv](contrasts.csv) は同じ試行内での比較先から比較元を引いた差。[decisions.csv](decisions.csv) は事前基準の判定。実用候補とする条件は主比較のNewにだけ適用する。
