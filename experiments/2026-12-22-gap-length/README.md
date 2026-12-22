# 一字の挿入と参照位置を調べる

[実験記録](../2026-12-22-gap-length.md)。`probe/` は以前の人名ペアを使って疑問を切り分けた分、`tables/` が新しい人名ペアでの評価。予測は同じモデルごとに語彙からだけ出力したものと、本文から写す方法も使ったものを比較する。

## 集計を再現する

MacでGo、CGO、Metalを使用。リポジトリ直下で実行する。保存済みの集計を検算するだけなら以下のコマンドを使う。原文や重みのダウンロードは不要。

```sh
export CGO_ENABLED=1
gap_length_test() {
    go test -buildvcs=false -tags metal,pixelsampler -count=1 -v -timeout 20h ./internal/train -run "^TestGapLength(${1})$"
}
gap_length_test Rules
GD_SUMMARY=archive gap_length_test Summary
```

## 学習から再実行する

[参照位置の実験](../2026-12-22-answer-position/README.md)と[文型の組み替え](../2026-12-22-recombination/README.md)を先に実行し、両方の出力とコピーの係数を残す。追加2条件の訓練中は256更新ごとに保存。元と同じ入力と設定で、途中からは同じコマンドで再開できる。訓練し直すには古い出力のない作業コピーを使う。

```sh
folder=experiments/2026-12-22-gap-length
shasum -a 256 -c "$folder/code.sha256"
GD_DATA=1 gap_length_test Data
shasum -a 256 -c "$folder/data.sha256"
GD_PROBE=42,77,123 gap_length_test Probe
GD_CHECK=1 PG_TILE=1 gap_length_test Gradient
GD_TRAIN=42,77,123 PG_TILE=1 gap_length_test Train
GD_EVAL=42,77,123 gap_length_test Eval
GD_SUMMARY=all gap_length_test Summary
shasum -a 256 -c "$folder/models.sha256"
```

- [plan.csv](plan.csv) と [names.csv](names.csv) は質問群と組の対応。1場面は質問4個。表の `insert_chars` は同じ場面を1回として数える。`longest` は回答を含む。
- [probe/](probe/) のPointとCopyを比べるときは、前のU00と同じ人名で挿入文の部分だけを変える。14→15字には読点以外の変更もある。15→16字を読点だけで比べられるのは「記録」の系統。
- [tables/](tables/) はCross（コピーありはBoth）、Narrow・NarrowCopy、Wide・WideCopy。00と11の二系統の14→15字は読点一つのみ。22は14字、19〜20字は00のみの追試。自然文は前の試験と同じ入力。
- `by_gap.csv` は長さ・語句・分野、`scores.csv` は各長さと指定した範囲、`one_char.csv` は14→15字で回答が変わった問数と全問正解になった場面数・外れた場面数。`both_forms.csv` は00と11で8問そろった数。探索では両文型がないため後者の表には値がない。
- `paired.csv` の先頭例は0始まり。各挿入条件の先頭から96場面ずつ通し番号を振り、該当する例がなければ−1。`overview.csv` と `contrasts.csv` は試行の平均と標本標準偏差。`decision.csv` と `guard.csv` は事前に決めた基準を確認する。3試行がそろう前は支持や反証を判定しない。
- `GD_ONLY_PROBE=1 GD_SUMMARY=all` で探索だけを集計できる。訓練中は `GD_EVAL=42 GD_ARMS=Cross` などでできた分から採点する。モデルと語彙・係数を指紋で照合する。生の文章と重みの置き場は `build/gap-length/`。
