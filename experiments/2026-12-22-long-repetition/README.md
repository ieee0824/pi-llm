# 128文字生成の反復を区間ごとに測る

[計画と結果](../2026-12-22-long-repetition.md)。訓練を増やさず、[短い生成を使った学習](../2026-12-21-repetition-learning/README.md)の全4条件を共通の新しい書き出しで試す。

## 再現

Mac、Go、Cの文字選択。既存のモデルとテスト関数を共用するためにMetalのタグを付ける。自由生成はCPU。リポジトリ直下から実行する。保存した数値だけの再集計は末尾のコマンドで可能。新しい入力の再現には、[地の文の追加](../2026-12-22-more-prose/README.md)の元資料と[人物と位置の実験](../2026-12-22-answer-position/README.md)までの各分割が必要。通常の文字列を含むファイルは保存場所を手元の `build/long-repetition/` に限定した。

```sh
export CGO_ENABLED=1
long_repetition_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestLongRepetition(${1})$"
}
long_repetition_test 'Intervals|Rules'
LONG_REP_DATA=1 long_repetition_test Data
shasum -a 256 -c experiments/2026-12-22-long-repetition/code.sha256
shasum -a 256 -c experiments/2026-12-22-long-repetition/data.sha256
LONG_REP_EVAL=42,77,123 long_repetition_test Eval
LONG_REP_SUMMARY=all long_repetition_test Summary
LONG_REP_SUMMARY=archive long_repetition_test Summary
```

- [入力と生成](../../internal/train/long_repetition_darwin_test.go)、[入力の識別子](sources.csv)、[重み](models.sha256)。各出力は16字の後に128字を生成。別に48字の生成を行い、長い呼び出しの初めと一致することを検査した。各試行で同じ書き出しを使い、学習時と同じ注意機構を128字を越える位置でも使い続ける。
- [区間別](windows.csv)では1〜48、41〜88、81〜128、全128字を個別に採点。各区間は重なり、単純に足せない。重複4字は、各区間内で前にあった4文字列の窓の割合。訓練で見た3文字列は、剪定研究の訓練用65字の断片のどこかにあった3文字列の割合。別の断片の境をまたがない。
- [発生と持続](events.csv)のby48、by49to80、by81to128は、最初の周期の検出がその文字数の範囲で確定した本数。noneは最後まで未検出。capped_meanは確定した文字数の平均で、未検出を128と置く。最初の2回目が始まる位置を使った[サイズ比較](../2026-12-21-repetition-onset.md)の数値とは異なる。
- persistedは最初の周期が途切れず続いたもの。returnedは一度途切れてから末尾で再び同じ周期になったもの。differentは別の周期で終わったもの。endedは周期が出た後、末尾に周期がないもの。terminalは上の4種類のうちendedを除く3種類の和。期間中に複数回変わっても最初と末尾だけを比べる。
- [集計](../../internal/train/long_repetition_summary_darwin_test.go)、[平均と標本標準偏差](overview.csv)、[Plainとの差](diff.csv)、[両方向の変化](paired.csv)、[事前基準](decision.csv)。pairedの最初の例は0始まり。0〜127がWikipedia、128〜255が青空文庫、−1は該当なし。反復が減ったことだけで内容の一貫性を判定できない。
