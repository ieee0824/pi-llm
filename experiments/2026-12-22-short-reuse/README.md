# 短い語句の再使用を一度だけ許す

実行時の照合値は [code-at-run.sha256](code-at-run.sha256) に保存した。公開前に、秘密情報の検査で誤検知された4字列の変数名を `token` から `fourGram` に変更した。[code.sha256](code.sha256) は変更後の照合用。該当する評価コードの変数名を元に戻すと実行時のファイルにバイト単位で一致することを確認した。

[仮説・参照した研究と検証](../2026-12-22-short-reuse.md)。[元の入力・出力の試験](../2026-12-22-input-output-repeat/README.md)で発見した、必要な4字を繰り返すときの悪化を別の192本で確かめる。過去の書き出しと正解の合わせ方は同じだが、原文は違う。

## 数値の検算

MacのGo、CGO、Metal。リポジトリ直下で実行する。下の範囲は学習済みモデルと元資料がなくても実行可能。1つ目は出力の末尾一致回数・減点と判定の境界を検査する。2つ目は [各試行・各位置の集計記録](runs/) から表を作り直して保存値と照合する。

```sh
export CGO_ENABLED=1
short_reuse_test() {
    go test -buildvcs=false -count=1 -tags metal,pixelsampler -v -timeout 20h ./internal/train -run "^TestShortReuse($1)$"
}
short_reuse_test Rules
RP_SUMMARY=archive short_reuse_test Summary
```

## 元資料から測り直す

[前の試験](../2026-12-22-input-output-repeat/README.md)で使ったデータと、[Calm](../2026-12-22-return-story/README.md)の3試行の重みを用意する。結果が保存済みの場合、同じコマンドで入力・出力・重みの整合性を確認する。別の作業コピーで未実施の試験を実行すると、最初から生成する。

```sh
shasum -a 256 -c experiments/2026-12-22-short-reuse/code.sha256
RP_DATA=1 RP_PARITY=1 short_reuse_test 'Data|Parity|Rules'
RP_EVAL=42,77,123 short_reuse_test Eval
RP_SUMMARY=all short_reuse_test Summary
```

入力の選択順はWikipediaが0〜95、青空が96〜191。各試行と方式で同じ原文を使う。本文や自力生成した全文は手元でのみ保持する。

- [入力位置](sources.csv)・[原文の照合値](data.sha256)・[実装](code.sha256)・[重み](models.sha256)・[検算ログ](rules.log)。先行試験で同じ記事または著者が出た場合は `prior_eval` を真にする。前の正解や入力と連続16字を共有しない窓を選んだ。
- [正しい前文を使う次字予測](prediction.csv) では、原文の続きを1字ずつ教えて次の文字の正解率と、辞書4,096字で正規化したBPCを測る。reuseは4字の再使用全体、secondはそのうち2度目、thirdは3度目以降。novelはreuse以外で、4字をまだ完成できない最初の3字も含む。kanji2は入力にあった漢字の連続2字を使うときの後ろの1字。重なる窓も数える。
- [自由生成](generation.csv) では128字の出力で短い周期、最後の48字での周期、同じ12字の再登場、1字置換まで認めた12字の再登場の本数を数える。dup4とthird4は、1本あたり125か所のうち同じ4字がそれぞれ2回目以降、3回目以降となる箇所の数。Goldは原文そのもの。
- [例の場所](examples.csv) は0始まりで、該当しない場合は−1。correctedとlostは正解を与えた条件で、同じ4字を完成する位置でのMixからOnceへの変化を調べた。番号を128で割った商が入力番号、余りが生成部分の文字位置。decreasedとincreasedは自由生成でLateからOnceにすると3回目以降が減った入力・増えた入力を指す。`build/short-reuse/Calm-42-local.csv` などに同じ順序で例を保存している。
- [試行平均と標準偏差](overview.csv)・[対応差](contrasts.csv)・[事前基準での判定](decision.csv)。副作用の基準はMixを比較元としたもの。3試行の符号と大きさが事前の目安を超えたかを調べる。統計的な有意差は検定しない。

[比較する画面](../2026-12-22-repetition-comparison.md)は `RP_READER=all go test -buildvcs=false -count=1 -v -tags metal,pixelsampler ./internal/train -run '^TestRepetitionReuseReader$'` で作る。
