# どちらの人の名前を写すか

[仮説・先行研究・判定](../2026-12-22-recombination.md)。[コマンドと読み方](../2026-12-22-repetition-comparison.md)。本文や重みを使わずに、保存してある各問の値から表を再計算できる。

## 再現

Mac、Go、Metal。集計だけならリポジトリ直下で下の関数を定義し、最後の `CX_SUMMARY=archive` を実行する。実際に訓練するには[参照位置](../2026-12-22-answer-position/README.md)で作ったPointとTarget、学習時点のAdamW状態、前段までの教材と[続きの「そ」](../2026-12-22-repetition-continuations/README.md)の文を使う。入力と既存の重みは変更しない。途中まで進んだ訓練は256更新単位の保存から再開する。最初から作り直すときは以前の結果のない作業コピーで実行する。

```sh
export CGO_ENABLED=1
recombination_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestRecombination(${1})$"
}
go test -buildvcs=false -count=1 ./internal/train -run '^TestPixel(Copy|Mix)'
recombination_test 'Plan|Gradient|Counts'
CX_DATA=1 recombination_test Data
shasum -a 256 -c experiments/2026-12-22-recombination/data.sha256
CX_TRACE=1 recombination_test Trace
PG_TILE=1 CX_TRAIN=42,77,123 recombination_test Train
CX_GATE=42,77,123 recombination_test Gate
CX_EVAL=42,77,123 recombination_test Eval
CX_SUMMARY=all recombination_test Summary
CX_SUMMARY=archive recombination_test Summary
```

訓練では同じ初期重み、負例の抽出結果と順番、通常文の順番をPointと照合する。実行順による違いを避けるため、採点とコピー係数の学習はCPUで順番を固定している。`CX_SOURCE=Point` を付けるとGateとEvalはPointとCopyの組のみ対象にする。`CX_SOURCE=Cross` ならCrossとBoth。設定しなければ両方。個別の試行の動作確認には `CX_SUMMARY=point-42` と `CX_SUMMARY=42` も使える。全試行を使うときに主仮説の判定を行う。

## データと検査

- [人名](names.csv) のKとUは同じ2人の末字を入れ替えたもの。人名は合成。初見かどうかは人物問題の訓練内に限る。Wikipediaと青空に偶然名前がある可能性は排除していない。問題順はK、Uの順。各群で00、01、10、11、22の5種、それぞれ所有、移動、時間、因果の各24場面。[作成コード](../../internal/train/recombination_data_darwin_test.go)、[問題の照合値](orders.csv)、[通常文の出典と開始位置](sources.csv)。
- [訓練履歴](training.csv) で各256更新の通常文と答えの損失を記録。[fit.csv](fit.csv) は写すかを決める学習の**訓練内**の値。active は門の値が0.5以上だった位置。門の入力はモデルの96次元の最終状態だけ。コピーに振る実際の確率はそこから境界などの割り当てを除いた量。通常文と回答で同じ計算を使う。計算の詳細は[推論](../../internal/train/pixel_copy.go)と[係数の学習](../../internal/train/recombination_gate_darwin_test.go)にある。
- [answers.csv](answers.csv) の exact は2字と句点、name は2字が一致、listed は本文中のどちらかの名前に一致、first は正解の先頭1字。first_all4 と first_failure は最初の成功と失敗の場面番号。0起点、見つからないときは−1。pos は正しい文字位置が参照先の1位だった件数、prob はその位置に与えた平均確率。copy は過去の位置から直接出力に回した平均確率。2字目や句点までの診断には正しい前文を用いる。自由生成の際は正解も選択肢も渡さない。
- [natural.csv](natural.csv) は原文の次字を当てる課題と、16字の続き48字を生成する課題。前者は全4,352候補、後者は4,096字のうち毎回1位を使う。teacher_copy と free_copy は各文字でコピーに回した確率の平均。重みの指紋が違うコピー係数はエラーにする。
- [試行の平均](overview.csv)、[組単位の変化](paired.csv)、[各差の平均と標本標準偏差](contrasts.csv)、[主判定](decision.csv)、[正答率の目安と通常文の維持](targets.csv)。[集計実装](../../internal/train/recombination_summary_darwin_test.go)は[runs/](runs/)の数値と[問題の作成手順](../../internal/train/recombination_data_darwin_test.go)から各表を復元する。各試行で試験問題は共通。同じ名前を役割違い、設問違いで再使用する。
- [テスト](rules.log)、[係数を0にした推論などの検査](copy.log)、[位置の確率と学習のラベル](trace.log)、[実行時のコード](code.sha256)、[モデルと係数の照合値](models.sha256)。学習やテストに用いた本文と出力、モデル本体、コピー係数はGitに含めない。
