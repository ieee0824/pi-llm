# 同じ4文字が再登場するまでの距離

実行時の照合値は [code-at-run.sha256](code-at-run.sha256) に保存した。公開前に、秘密情報の検査で誤検知された4字列の変数名を `token` から `fourGram` に変更した。[code.sha256](code.sha256) は変更後の照合用。該当する評価コードの変数名を元に戻すと実行時のファイルにバイト単位で一致することを確認した。

[仮説・参照した研究と検証](../2026-12-22-reuse-distance.md)。[直前の短い再使用の試験](../2026-12-22-short-reuse/README.md)の続き。距離に応じて2回目を許す規則と、近くと遠くを逆にした比較を新たな256本で測る。

## 数値の検算

MacのGo、CGO、Metal。リポジトリ直下で実行する。下の範囲は学習済みモデルと元資料がなくても実行可能。減点に使う4字の頻度と距離、採用の境界を検査してから、 [各試行・各位置の集計記録](runs/) から表を作り直して保存値と照合する。

```sh
export CGO_ENABLED=1
reuse_distance_test() {
    go test -buildvcs=false -count=1 -tags metal,pixelsampler -v -timeout 20h ./internal/train -run "^TestReuseDistance($1)$"
}
go test -buildvcs=false -count=1 -v ./internal/train -run '^TestDistance(Discount|FirstRepeat)$'
reuse_distance_test Rules
RD_SUMMARY=archive reuse_distance_test Summary
```

## 元資料から測り直す

[前の試験](../2026-12-22-short-reuse/README.md)で使ったデータと、[Calm](../2026-12-22-return-story/README.md)の3試行の重みを用意する。結果が保存済みの場合、同じコマンドで入力・出力・重みの整合性を確認する。別の作業コピーで未実施の試験を実行すると、最初から生成する。

```sh
shasum -a 256 -c experiments/2026-12-22-reuse-distance/code.sha256
RD_DATA=1 RD_PARITY=1 reuse_distance_test 'Data|Parity|Rules'
RD_EVAL=42,77,123 reuse_distance_test Eval
RD_SUMMARY=all reuse_distance_test Summary
RD_READER=all go test -buildvcs=false -count=1 -v -tags metal,pixelsampler ./internal/train -run '^TestRepetitionDistanceReader$'
```

入力の選択順はWikipediaが0〜127、青空が128〜255。青空の前半64本は直前の試験と同じ作家、後半64本は別の作家。Bookは両方の合算、BookSameとBookOtherは内訳。各試行と方式で同じ原文を使う。本文や自力生成した全文は手元でのみ保持する。

- [入力位置](sources.csv)・[原文の照合値](data.sha256)・[実装](code.sha256)・[重み](models.sha256)・[検算ログ](rules.log)。先行試験で同じ記事または著者が出た場合は `prior_eval` を真にする。前の正解や入力と連続16字を共有しない窓を選んだ。
- [正しい前文を使う次字予測](prediction.csv) では、原文の続きを1字ずつ教えて次の文字の正解率と、辞書4,096字で正規化したBPCを測る。reuseは4字の再使用全体、secondはそのうち2度目、thirdは3度目以降。second_nearとsecond_farは2度目を末尾どうしが16字以内と17字以上に分けたもの。novelはreuse以外で、4字をまだ完成できない最初の3字も含む。kanji2は入力にあった漢字の連続2字を使うときの後ろの1字。重なる窓も数える。
- [自由生成](generation.csv) では128字の出力で短い周期、最後の48字での周期、同じ12字の再登場、1字置換まで認めた12字の再登場の本数を数える。dup4とthird4は、1本あたり125か所のうち同じ4字がそれぞれ2回目以降、3回目以降となる箇所の数。Goldは原文そのもの。
- [例の場所](examples.csv) は0始まりで、該当しない場合は−1。correctedとlostは正解を与えた条件で、同じ4字を完成する位置でのMixからFarへの変化を調べた。番号を128で割った商が入力番号、余りが生成部分の文字位置。resolvedとinducedは自由生成でOnceからFarにすると短い周期が消えた入力・出現した入力を指す。`build/reuse-distance/Calm-42-local.csv` などに同じ順序で例を保存している。
- [書き出しと出力に共通する4字](opening.csv)・[短い周期が同じ入力で出たか](paired.csv)。Goldは自力で続きを書かせず原文から計算した。
- [試行平均と標準偏差](overview.csv)・[対応差](contrasts.csv)・[事前基準での判定](decision.csv)。副作用の基準はMixを比較元としたもの。3試行の符号と大きさが事前の目安を超えたかを調べる。統計的な有意差は検定しない。
