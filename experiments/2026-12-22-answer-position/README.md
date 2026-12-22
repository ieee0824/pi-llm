# 名前を書けるか、正しい場所を見たか

[実験計画と結果](../2026-12-22-answer-position.md)。前の実験で使わなかった人物問題384場面と自然文256件で評価した数値。自然文の本文、生成文、人名の出力そのものと重みは手元にだけ残す。

## 再現

Mac、Go、Metal。リポジトリ直下で実行する。数値の再集計だけなら末尾の `POINT_SUMMARY=archive` だけでよい。学習には[剪定研究](../2026-12-21-prune-grow/README.md)のTargetの重み・AdamWの状態と元資料、[反復の訓練](../2026-12-21-repetition-learning/README.md)のFixed、[人物の訓練](../2026-12-22-context-reuse/README.md)のJoint、[重複4字の比較](../2026-12-22-repeated-spans/README.md)と[地の文の追加](../2026-12-22-more-prose/README.md)で用意した入力も必要。再学習時は結果の残っていない作業コピーを使う。途中で中断した場合は同じコマンドで直近の256更新から再開する。

```sh
export CGO_ENABLED=1
answer_position_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestAnswerPosition(${1})$"
}
answer_position_test 'Plan|Rules'
POINT_CHECK=1 answer_position_test Loss
POINT_DATA=1 answer_position_test Data
POINT_TRACE=1 answer_position_test Trace
shasum -a 256 -c experiments/2026-12-22-answer-position/code.sha256
shasum -a 256 -c experiments/2026-12-22-answer-position/data.sha256
PG_TILE=1 POINT_TRAIN=42,77,123 answer_position_test Train
POINT_EVAL=42,77,123 answer_position_test Eval
POINT_SUMMARY=all answer_position_test Summary
POINT_SUMMARY=archive answer_position_test Summary
```

- [訓練用の順序と照合値](orders.csv)と[出典の識別子](sources.csv)。[データ準備](../../internal/train/answer_position_data_darwin_test.go)で以前の入力との部分一致を点検する。評価の人物問題は [reserve](../../internal/train/context_reuse_data_darwin_test.go)。Aは1字、Bは2字、Cは同じ初字、Dは同じ末字の組。EとFはともに訓練用の名前のリストにない同一の組で、Fは表現も替える。自然文の学習に名前の文字列が一度も現れないという意味ではない。
- [学習](../../internal/train/answer_position_train_darwin_test.go)は正解の文字、位置、反復の3種類の損失を計算。位置の重みをWriteでは0、Pointでは4とする。[損失の実装](../../internal/train/answer_position_loss_darwin_test.go)と[Metal](../../internal/train/testdata/answer_position.metal)。位置ラベルを入力埋め込みに含めない。境界が先頭にあるため、本文中の位置には1を足して照合する。[勾配の照合](loss.log)と[学習曲線の数値](training.csv)。後者のanswer_bpcは名前と句点、top1_pctは句点を除く。時間は負例を両条件で共有するため、比較用ではない。
- [採点](../../internal/train/answer_position_eval_darwin_test.go)では通常のデコーダで回答を生成した後、分岐したキャッシュで正しい前文に対する参照位置を別に測る。2字目の確率は正しい初字を与えた場合で、実際の回答で初字を違えた場合でも測る。[全系列との照合](trace.log)。[回答](answers.csv)の exact は句点を含む名前の完全一致、all4 は同じ人物の組に対して人名と質問を替えた4問全てでの一致。choice は正しい名前と相手の名前だけの尤度の比較。pick_x と pick_y は二択で同じ役割の答えを4回選んだ場面数。[参照位置](focus.csv)は指定したヘッド1個だけの1位の一致と正解位置に割り当てた確率、自然対数損失を文字別に示す。
- [自然文](scores.csv)は16文字の書き出しへの48文字の貪欲生成と、正しい前文からの次の1文字の予測。シャッフル等の列は[反復の訓練](../2026-12-21-repetition-learning/README.md)と同じ。[集計コード](../../internal/train/answer_position_summary_darwin_test.go)は、同一の初期状態・学習順・負例と評価時の重みを照合し、[平均と標本標準偏差](overview.csv)、[対応差](contrasts.csv)、[4問正解の変化](paired.csv)、[事前基準](decision.csv)、[普通の文章との両立](combined.csv)を出す。pairedの番号は0から始まり、該当なしを−1とする。各試行の同じ問題や同じ名前の組は独立した抽選とみなせない。
