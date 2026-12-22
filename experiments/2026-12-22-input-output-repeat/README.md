# 入力と出力を分けて反復を扱う

[計画と結果](../2026-12-22-input-output-repeat.md)。出力の末尾を過去の出力と照合し、同じ並びを延ばす文字の確率を下げる。入力の記憶と独立に有効化できる。モデルの変更や再学習は不要。

## 手元で試す

MacのGoを使用。リポジトリ直下で実行する。拡張子を省いた学習済みモデルのパス、書き出し、続きの文字数を指定する。すでにある `pixel --chars` の引数を省略した場合の動作は変わらない。

```sh
make cli
model=build/more-prose/New-42
prompt='小さな駅で二人は別れた。その翌朝、'
./build/pillm pixel --chars 128 "$model" "$prompt"
./build/pillm pixel --chars 128 --recall 0.06,12 "$model" "$prompt"
./build/pillm pixel --chars 128 --dampen "$model" "$prompt"
./build/pillm pixel --chars 128 --recall 0.06,12 --dampen "$model" "$prompt"
```

上からRaw、Key、Soft、Mix。実験の書き出しは32字で、実際の入力はそれより短くても長くてもよい。参照するのは書き出しの最大31か所で、その文字を読む直前の状態があり、辞書で表現できる場合に限る。出力は直近256字が対象。出力履歴は呼び出しごとに空にする。既存の位置学習用 `--gate` は別の方式で、同時には指定できない。比較用Oldは [Cの系列罰則](../../pixel_sample.h) を通して温度0で生成する。Goldはモデルを使わずに元資料から抜いた続きを指す。

## 記録した数値の検算

次の処理は学習済み重みや原文なしで実行できる。Mac、CGOとMetalに対応したGo環境が必要。保存済みの数値から各表を作り直し、バイト単位で照合する。

```sh
export CGO_ENABLED=1
output_repeat_test() {
    go test -buildvcs=false -tags metal,pixelsampler -count=1 -v -timeout 20h ./internal/train -run "^TestOutputRepeat($1)$"
}
go test -buildvcs=false -count=1 ./internal/train ./cmd/pillm -run 'PixelRecall|OutputDiscount|Dampen'
output_repeat_test 'Near|Rules'
FR_SUMMARY=archive output_repeat_test Summary
```

## 原文と重みから作り直す

[新しい文章で学習したNew](../2026-12-22-more-prose/README.md)、[反復を抑える学習を加えたCalm](../2026-12-22-return-story/README.md)の全試行と、[入力を記憶する試験](../2026-12-22-prompt-cache/README.md)の原文、教材、Base-42を用意する。データ作成は同一の乱数から入力を選び直す。学習時の語彙・元資料・除外表が変わると照合に失敗する。結果のある実行を再度呼ぶと保存済み記録と出力を照合する。再生成する場合は前の結果がない別の作業コピーを使う。

```sh
shasum -a 256 -c experiments/2026-12-22-input-output-repeat/code.sha256
FR_DATA=1 output_repeat_test Data
FR_PARITY=1 output_repeat_test Parity
FR_EVAL=42,77,123 output_repeat_test Eval
FR_SUMMARY=all output_repeat_test Summary
FR_READER=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionOutputReader$'
```

- [試験部分の位置](sources.csv) と [入力の照合値](data.sha256)。`prior_eval` は以前の検査と記事または作家が共通かを表す。窓自体は独立に選ぶ。訓練と評価で連続16字を共有しない範囲を確認した。全ての著作物やインターネット中の重複を調べたわけではない。
- [実装の照合値](code.sha256)、[モデルの照合値](models.sha256)、[別経路での照合](parity.log)、[境界の検査](rules.log)。重み、通常文、生成文は手元に残す。保存した [各入力の数値](runs/) には文章と対応するSHA-256だけを入れ、原文や生成した文字列は入れない。
- [生成](generation.csv) の `repeat12` は同じ12字が重ならない2か所に現れた本数。`near12` は1字の置き換えまで認めた本数で完全一致も含む。`cycles` は短い周期を1回でも検出した本数。`tails` は最後の48字だけで判定した本数。`dup4` は出力中で2回目以降の4字の位置数。`prompt4` は入力と共通の4字の位置数。4字の窓は1本125か所。
- [原文の次字](prediction.csv) は128字全体、先頭32字、入力で出た2字、うち漢字2字、出力内ですでに出た4字を再度書く最後の字。各部分は重複する。入力と出力の境界をまたぐ最初の2字は含める。`self4` は出力内だけ。確率は4,096字の辞書内で正規化する。
- [同じ入力ごとの変化](paired.csv) の0始まりの番号はWikipediaが0〜63、青空が64〜127、該当なしは−1。[平均と標準偏差](overview.csv)、[対応差](contrasts.csv)、[判定](decision.csv) は両資料を合わせた値。差は左の条件から比較条件を引く。割合の差はポイント。原文は同じなので3試行を独立した384本とは扱わない。

手元の比較画面は `build/repetition-learning/output.html`。先頭の方式を切り替えると、同じ資料と同じ試行の文章を左右で読める。
