# 「その時、」を重ねたときの次の「そ」

[実験計画と結果](../2026-12-22-repetition-continuations.md)。新しい書き出しに句を強制したときと、訓練中に現れた原文の続きを分けて測る。全12モデル。元資料と重みは含めない。

## 再現

Mac、Go、Metal。数値から表を作り直すだけなら下記の関数定義と最後の `SO_SUMMARY=archive` だけでよい。リポジトリ直下から実行する。

最初からやり直す場合、[反復の学習](../2026-12-21-repetition-learning/README.md)の各モデル、[128字の測定](../2026-12-22-long-repetition/README.md)までの入力と元資料、[位置の検査](../2026-12-21-sentence-initial.md)のTargetの例が必要。`Target-*-contexts.csv` は数値を保存済み。同じ学習済みモデルを読み込み追加更新はしない。保存済みの採点は照合の上スキップされる。再実行は別の作業コピーで行う。

```sh
export CGO_ENABLED=1
continuation_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestRepContinue(${1})$"
}
continuation_test Rules
SO_DATA=1 continuation_test Data
shasum -a 256 -c experiments/2026-12-22-repetition-continuations/data.sha256
SO_EVAL=42,77,123 continuation_test Eval
SO_SUMMARY=all continuation_test Summary
SO_SUMMARY=archive continuation_test Summary
```

## 表の読み方

- [forced.csv](forced.csv) で zero は最初の句の前、one は1回後、two は同じ句を2回、control は「ある日、」に続けて指定した句を1回与えた直後。先頭に加えた句読点は stop が句点、comma が読点。odds は各入力での底2の対数オッズを平均した値。確率の平均を後から変換した値とは異なる。
- [teacher.csv](teacher.csv) は訓練の実例、[rare.csv](rare.csv) は本当に次が「そ」だった箇所。元の文は含まない。
- [overview.csv](overview.csv) と [paired.csv](paired.csv) は3回の平均と標本標準偏差。[change.csv](change.csv) と [decision.csv](decision.csv) は同じ入力・試行での差と判定。反復かどうかの主比較は「その時、」の Fixed 対 Plain のみ。
- [runs/](runs/) に個々の確率とラベルを保存。[sources.csv](sources.csv) は出典と開始位置の照合用。[code.sha256](code.sha256) と [models.sha256](models.sha256) は実行時のファイルの照合用。
