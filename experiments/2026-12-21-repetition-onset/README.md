# 反復までの文字数を規模別に測る

[仮説と計画](../2026-12-21-repetition-onset.md)で決めた3サイズを使う。試験用・予備の書き出し、生成・抽選方法は[段階的な拡大の実験](../2026-12-21-prune-grow/README.md)と同じ。MacでGoの学習とMetal、評価でGoと既存のCサンプラーを使った。

## 学習と生成を行うとき

1. [主実験の再現手順](../2026-12-21-prune-grow/README.md)で教材とSmall・Targetの重みを用意する。 `PG_FINAL`（試験）と `PG_RESERVE`（予備）の両方の出力を、原文を含む `*-local.csv` も含めてローカルに残す。この2条件だけ先に生成するときは両変数の値に `Small-42,Target-42,Small-77,Target-77,Small-123,Target-123` を指定できる。
2. 次を実行する。 `ONSET_TRAIN` と `ONSET_EVAL` は固定幅224を追加するためのもの。学習の各1,024更新後の状態から同じ入力・コードで再開できる。通常の比較では3試行の揃った出力を集計する。

```sh
export CGO_ENABLED=1
repetition_size_test() {
    go test -buildvcs=false -count=1 -timeout 20h -tags metal,pixelsampler -v ./internal/train -run "^TestRepSize${1}$"
}

shasum -a 256 -c experiments/2026-12-21-prune-grow/experiment-code.sha256
shasum -a 256 -c experiments/2026-12-21-repetition-onset/code.sha256
repetition_size_test '(First|Direction)'
PG_TILE=1 ONSET_TRAIN=42,77,123 repetition_size_test Train
ONSET_EVAL=42,77,123 repetition_size_test Eval
ONSET_VERIFY=all repetition_size_test Verify
ONSET_SUMMARY=all repetition_size_test Summary
```

`ONSET_SUMMARY=42` などは単一試行の途中点検用。このときの標準偏差の欄は0となるため、試行間のばらつきは分からない。当該試行の全3サイズ・両分割の生成が必要。既存の3サイズ×2分割の全件から同じ生成を照合し、各1本の判定を `build/repetition-onset/` に、集計をその下の `tables/` に出力する。

## 集計だけ再現するとき

```sh
ONSET_SUMMARY=archive go test -buildvcs=false -count=1 -tags metal,pixelsampler -v ./internal/train -run '^TestRepSizeSummary$'
```

[試行別の判定](runs/)と、両端のモデルの[主実験の記録](../2026-12-21-prune-grow/runs/)から集計を再現する。各重みで学習の断片の順序、全48区間の学習率・幅・パラメータ数・教師文字数、予測の分母、書き出しの一致、各長さの生成出力のハッシュを点検した。原文・重み・自由生成の全テキストはリポジトリに置かない。テキストを使って周期そのものを再検出するには上の生成手順が必要。

## 表の読み方

- [個別のイベント](runs/)は `*-events.csv`。生成文字の位置は1始まり。 `first` は最初の組の先頭、`second` が繰り返しに入った先頭、`detected` が条件を確認できた文字。これらが0なら観察中に成立しなかった。 `period` は最短周期、`continued` は確認した後も同じ周期を保った追加文字数。途中で途切れて別の反復を始めた場合も、最初の反復だけを数える。
- [全試行の平均](overview.csv)と[試行別の測定](runs.csv)。 `before_second` は反復に入るまでの文字数で、発生した場合は `second - 1`、未発生は観察上限の48または128。長いほど遅く、未発生が多い場合も長くなる。 `before_second_128_lookahead` では128文字を見てから、同じ文字数で打ち切る。 `conditional` で始まる列は発生したものだけ。 `continued8_pct` は検出後に8文字以上の観察期間が残ったもののうち8文字にわたり同じ周期が続いた割合。分母0は空欄。試行ごとの率や平均のばらつきは標本標準偏差。
- [規模による方向](direction.csv)と[試行内の対応差](paired.csv)はTargetからSmallを引いた文字数。正なら小型の方が早かった。 `both_events` は同じ書き出しで両方のモデルが反復した場合。 `both_same_period` ではさらに周期の長さが一致した場合に絞った。出した語が同じとは限らない。主判定は試験の `both,greedy,48`。別の資料・選択法・長さでの方向は補足。
- 探索的な再抽出は記事または著者を単位とする。青空文庫は[データ生成](../../internal/train/prunegrow_data_darwin_test.go)で著者が順番に割り当てられている。記事128件と試験の16著者（予備は8著者）をそれぞれ復元抽出し、同じ組を全サイズ・全試行に適用した上で、初期値3つも対応を保って復元抽出する。2,000回の2.5・97.5百分位を示した。試行が3つだけなので不確実性の目安。
- [累積検出率](curve.csv)はその文字までに一度でも反復が確定した本数と率。これは2回目に入った位置より後になる。[正しい文章の予測](prediction.csv)では全4,352出力上のBPCと正解率を計算。生成時は4,096字に絞る。
- [追加の学習と評価](../../internal/train/repsize_darwin_test.go)、[判定と集計](../../internal/train/repsize_onset_darwin_test.go)、[最初の反復の特定](../../internal/train/repneuron_darwin_test.go)、[周期の検出](../../internal/train/prunegrow_repeat_test.go)。

[最終幅320の履歴別の集計](history.csv)は探索用。最終サイズをそろえた主実験の4条件を比較し、ここだけ `minus_target` は各条件からTargetを引く。この表の再生成は `ONSET_SUMMARY=all` でのみ行うため、先に主実験で5条件とも試験・予備の生成を終えておく。

## 反復した実際の句とその次の文字

[句ごとの頻度と生成例](../2026-12-21-repetition-phrases.md)と[文頭と続きの検査](../2026-12-21-sentence-initial.md)は、試行42を見てからの問い。 `ONSET_POSITION` と `ONSET_PHRASES` の教材は学習に使った65文字×98,304本のみ。位置と続く文字の件数、反復の表記は[集計結果](position.csv)、[続きの文字](following.csv)、[パターン](patterns.csv)に残した。 `patterns.csv` で同一周期の区切り位置は区別しない。例の文字列は出力の先頭48字に実在することを照合した。 各生成で最初に繰り返した句の件数と、各句の最初の一致直後を数えた [first_occurrence.csv](first_occurrence.csv) の数は異なる。後者は同じ出力に複数の句が出た場合、それぞれを1回まで数える。

```sh
ONSET_RANKS=1 repetition_size_test Ranks
ONSET_PHRASES=all ONSET_PATTERNS=all repetition_size_test '(Count|Phrases|Patterns)'
ONSET_POSITION=all go test -buildvcs=false -count=1 -tags metal,pixelsampler ./internal/train -run '^TestRepPositionCorpus$'
ONSET_PROBE=42,77,123 go test -buildvcs=false -count=1 -timeout 3h -tags metal,pixelsampler ./internal/train -run '^TestRepPositionProbe$'
ONSET_CONTEXTS=all go test -buildvcs=false -count=1 -tags metal,pixelsampler ./internal/train -run '^TestRepPositionSummary$'
```

`ONSET_CONTEXTS=archive` なら、保存した `*-marks.csv` と `*-contexts.csv` の行から[句読点](punctuation.csv)、[句を強制した後の1字](forced.csv)、[教材の文脈を与えたときの1字](teacher.csv)を再集計できる。強制入力の `forced_occurrences` は句点または読点を加えた後で対象の句を追加した回数。0のときは句をまだ与えていないので「そ」に関する値は両方の句で等しい。 `p_so` は4,096候補での「そ」の予測確率、`top_so` は「そ」が最上位だった件数。 `teacher.csv` は訓練済みの文章に対して調べた診断結果で、未知の文章の予測精度とは別に解釈する。
