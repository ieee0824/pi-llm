# 「その時、」から二文を生成する実験

[問い、調査、成績](../2026-12-22-return-story.md)。用意した規則に沿う二文を書けるかを、初見の人名、初見の品物、言い換え、間隔の長さに分けて検査する。自然な日本語の続きを一意に定める試験ではない。

## 再現

Mac上のGoとMetal。リポジトリ直下から実行する。表だけを作り直す場合は関数定義と最後の `ST_SUMMARY=archive` でよい。再訓練には[追加の原文](../2026-12-22-more-prose/README.md)のNewと最終のAdamW状態、[前の人名実験](../2026-12-22-recombination/README.md)までに作った入力と元資料が必要。重みや通常文とその出力はリポジトリには含めない。途中からは同じコマンドで256更新ごとの保存から再開する。新しく訓練する場合は実行済み結果のない作業コピーを使う。

```sh
export CGO_ENABLED=1
return_story_test() {
    go test -buildvcs=false -tags metal,pixelsampler -v -count=1 -timeout 20h ./internal/train -run "^TestReturnStory(${1})$"
}
return_story_test 'Plan|Grade|Rules|Schedule'
ST_DATA=1 return_story_test Data
shasum -a 256 -c experiments/2026-12-22-return-story/data.sha256
ST_TRACE=1 return_story_test Trace
ST_CHECK=1 PG_TILE=1 return_story_test Loss
ST_TRAIN=42,77,123 PG_TILE=1 return_story_test Train
ST_GATE=42,77,123 return_story_test Gate
ST_EVAL=42,77,123 return_story_test Eval
ST_SUMMARY=all return_story_test Summary
ST_SUMMARY=archive return_story_test Summary
```

`ST_TRAIN`、`ST_GATE`、`ST_EVAL` は試行を1つずつ選べる。`ST_ARMS=New,Calm` のように指定すればEvalでその条件だけを採点する。採点後に `ST_SUMMARY=42` で1試行分を確認できる。正式な判定には3試行が必要。採点済みの条件は保存した値を照合する。

## どの値を集計するか

- [教材](../../internal/train/return_story_data_darwin_test.go)で、貸し手が先に登場する貸す文と、借り手が先に登場する借りる文を両方使う。各場面で元の順と逆順、時期を変えた4本。KとUは同じ四つの漢字。O、S、T、LはUを基準にそれぞれ一つを変更する。[名前の組](names.csv)と[長さ・照合値](orders.csv)で確認できる。
- [訓練](../../internal/train/return_story_train_darwin_test.go)は最初のNewから負例を採って同じ順で使う。Calmは物語を加えない。Scriptは物語を学び、Locateではさらに[参照位置の勾配](../../internal/train/return_story_loss_darwin_test.go)を加える。RelayはLocateと同じ重みを使い、[97個の係数](../../internal/train/return_story_gate_darwin_test.go)だけを学ぶ。係数を使うには[手元の読み方](../2026-12-22-repetition-comparison.md)を参照。
- [自由生成](../../internal/train/return_story_eval_darwin_test.go)で二つ目の句点が出るか32文字になるまで自分の出力を読む。原文の正解も長さも与えない。[stories.csv](stories.csv) は先頭からどこまで合ったかを累積で判定する。actorは一人目、targetは二人目、objectは品物、sentence1は一文目、second_actorは二文目の主語、exactは二文全体。all4は役割・時期を入れ替えた4本が全て二文一致。最初の成功や失敗は0始まり、−1は該当なし。[forms.csv](forms.csv) は貸した、借りた、期限当日、期限後の四つの切り口。前の二つと後ろの二つは同じ本の別の集計。
- [通常文](natural.csv)は原文64文字の予測と、先頭16文字から128文字の自由生成、さらに先頭16文字に「。その時、」を加えた後の32文字の生成。重複4字の分母は128文字なら125、最後の48文字なら45。leak は強制した句に続いて教材に似た言い回しが出た本数。forced_loop は再び「その時、」と書き始めた本数。[出典](sources.csv)に元資料と位置だけを保存した。
- [姉妹の例](siblings.csv)は0〜3が姉から妹への貸し出しとその逆の時期2種類ずつ。4〜7では時期の合図を取り除き、姉が妹に貸した、妹が姉に貸した、妹が姉から借りた、姉が妹から借りた、の順。「姉」「妹」「そ」を次の1字にする確率は全4,096文字で正規化し、3文字だけでは正規化し直さない。
- [訓練](training.csv)、[係数の学習](fit.csv)、[試行間のばらつき](overview.csv)、[対応差](contrasts.csv)、[正誤の入れ替わり](paired.csv)、[主判定と副判定](decision.csv)、[水準](targets.csv)、[普通の文章での副作用](prose_check.csv)。[再集計](../../internal/train/return_story_summary_darwin_test.go)は[runs/](runs/)からこれらの表を復元して一致を検査する。
- [入力の照合値](data.sha256)・[実装](code.sha256)・[モデル](models.sha256)・[分割と数え方](rules.log)・[勾配の照合](loss.log)・[予測の照合](trace.log)。

## 結果を見た後に追加した対の検算

[入れ替えの表](swaps.csv)では、人物だけ、または日だけを変えても出力が同じだった件数を数えた。入力を変えた両方の正解数と、0〜4本合った場面数も記録。保存済みの出力ダイジェストと新たに組み立てた正解文を照合するため、重みと自然文は不要。

```sh
REP_SWAPS=archive go test -buildvcs=false -count=1 -v -tags metal,pixelsampler ./internal/train -run '^TestRepetitionStoryPairs$'
```
