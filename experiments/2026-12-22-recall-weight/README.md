# 入力をどれだけ参照するかを学習する

実行時の照合値は [code-at-run.sha256](code-at-run.sha256) に保存した。公開前に、秘密情報の検査で誤検知された4字列の変数名を `token` から `fourGram` に変更した。[code.sha256](code.sha256) は変更後の照合用。該当する評価コードの変数名を元に戻すと実行時のファイルにバイト単位で一致することを確認した。

[仮説、論文、先に固定した基準、実行記録](../2026-12-22-recall-weight.md)・[入力を固定した記憶の実験](../2026-12-22-prompt-cache/README.md)

## 数値の検算

Mac で Go と CGO、Metal が利用できる状態で、リポジトリのルートから実行する。数値の照合だけならモデルの重みと文章は使わない。訓練した係数、試行ごとの記録を [runs/](runs/) に保存する。

```sh
export CGO_ENABLED=1
recall_weight_test() {
    go test -buildvcs=false -count=1 -tags metal,pixelsampler -v -timeout 20h ./internal/train -run "^TestRecallWeight($1)$"
}
recall_weight_test 'Rules|Gradient'
AW_SUMMARY=archive recall_weight_test Summary
```

## 採用した係数をMacで使う

上で定義した関数を同じシェルで使う。保存した数値から改めて採用条件を判定し、通過したモデルだけ `build/recall-weight/*-weights.json` に7個の係数とモデル・文字表の照合値を書き出す。この書き出しだけなら訓練と評価の文章は不要。

```sh
AW_EXPORT=all recall_weight_test Export
make cli
./build/pillm pixel --chars 64 --recall-weights build/recall-weight/New-42-weights.json build/more-prose/New-42 '小さな駅で二人は別れた。その翌朝、'
```

生成には該当するモデル本体と文字表が必要。`*-fit.json` は学習の記録なので上のコマンドには渡さない。入力の2トークン目以降、末尾の31トークンのうち文字で表せる候補が一つもなければ、本体の予測をそのまま使う。学習済みの混合率は `--gate`、`--recall`、`--dampen` とは併用できない。試験は入力32字と生成64字に限定した。

## 学習と生成をやり直す

[New](../2026-12-22-more-prose/README.md)、[Calm](../2026-12-22-return-story/README.md) と[距離の比較](../2026-12-22-reuse-distance/README.md)までの入力を使う。学習用の窓は New が既に読んだ文章から切り出す。評価用の窓はそれまでの試験の切り出し位置を避ける。モデルを動かす段階も Mac の CPU で計算する。

```sh
folder=experiments/2026-12-22-recall-weight
shasum -a 256 -c "$folder/code.sha256"
AW_DATA=1 recall_weight_test Data
shasum -a 256 -c "$folder/data.sha256"
shasum -a 256 -c "$folder/models.sha256"
AW_PARITY=1 recall_weight_test Parity
for base in New Calm
do
    AW_BASE="$base" AW_FIT=42,77,123 recall_weight_test Fit
    AW_BASE="$base" AW_EVAL=42,77,123 recall_weight_test Eval
done
AW_SUMMARY=all recall_weight_test Summary
# 上で係数の書き出しと make cli を済ませてから、保存した生成文とコマンドの出力を照合
AW_CHECK_CLI=all recall_weight_test Command
AW_READER=all go test -buildvcs=false -count=1 -v -tags metal,pixelsampler ./internal/train -run '^TestRepetitionWeightReader$'
```

学習の入力は書き出し32字とその続き32字で合計768本。Fit と Switch に同じ窓を使う。4方式の評価は試行ごとに256本、正解の続きは各32字、貪欲生成は各64字。記憶が持つ候補は書き出しの2字目から32字目まで。正解の本文を与えて確率を測る試験と、自分が出した文字を使いながら生成する試験は別に行う。生成結果を見比べるファイルは `build/repetition-learning/memory-weight.html`。本文、生成文、重みは作業用フォルダにのみ置く。
