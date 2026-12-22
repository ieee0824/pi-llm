# 100万パラメータの2周目の読書

[事前の計画と結果](../2026-12-22-more-prose.md)。ここでいう「2周目」は資料を再び読むこと。ネットワーク内部でも、全ての条件で同じ5層を2回通る。

## 準備と再現

[剪定と拡大の比較](../2026-12-21-prune-grow/README.md)で保存したTargetの重みと12,288更新のAdamWの状態、Wikipedia・青空文庫の母集団、[反復の発見](../2026-12-21-repetition-neurons/README.md)・[最初の負例](../2026-12-21-repetition-learning/README.md)・[重複4字](../2026-12-22-repeated-spans/README.md)で使用した入力ファイルを用意する。入力の再利用を避けるため、過去の分割が要る。日本語本文と生成文の逐語の続き、重みはこのフォルダに含めていない。

Mac、Go、Cの文字選択とMetal。リポジトリのルートで実行。試行と条件を全てやり直す場合、前の出力を含まない作業コピーを使う。

```sh
export CGO_ENABLED=1
more_prose_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestMoreProse(${1})$"
}

shasum -a 256 -c experiments/2026-12-22-more-prose/code.sha256
PROSE_DATA=1 more_prose_test Data
shasum -a 256 -c experiments/2026-12-22-more-prose/data.sha256
PROSE_AUDIT=1 more_prose_test 'Index|Ranges|Audit|Schedule|Year|Verdict'
PG_TILE=1 PROSE_TRAIN=42,77,123 more_prose_test Train
PROSE_EVAL=42,77,123 more_prose_test Eval
PROSE_SUMMARY=all more_prose_test Summary
```

[学習](../../internal/train/more_prose_train_darwin_test.go)は最終モデルのハッシュを照合して再利用する。中断した場合、2,048更新ごとの重みとモーメントを検査してから再開する。評価だけを分けるときは `PROSE_ARMS=Base,Again,New` の一部または `PROSE_PART=test`、`PROSE_PART=reserve` を設定できる。値を選び直すために途中の成績を使わない。

```sh
PROSE_SUMMARY=archive more_prose_test Summary
```

保存済みの数値だけで全CSVを再生成・照合する。元の書籍や重みを必要としない。上のシェル関数を定義してから実行する。

## 読み方

- [件数と同じ資料の内訳](sources.csv)、[照合ログ](audit.log)、[分割](../../internal/train/more_prose_data_darwin_test.go)、[別方式による検査](../../internal/train/more_prose_audit_darwin_test.go)。`Again` は以前の訓練用の窓をそれぞれ一度再利用。新しい窓を選ぶときは同じ位置が少しでも重なるものと、16字以上を共有するものを飛ばした。
- [採点](../../internal/train/more_prose_eval_darwin_test.go)と[集計](../../internal/train/more_prose_summary_darwin_test.go)。[主試験](test/scores.csv)と[予備](reserve/scores.csv)には同じ重みを使った。1位予測は原文64字の各時点、反復は16字の書き出しに続く自由生成48字で集計。`seen3_pct` はBase用の元の訓練データにあった3文字列の割合。年号の[補助集計](test/years.csv)は、対応する原文と比較しただけで、年号が誤りかどうかは分からない。
- [学習経過](test/training.csv)は256更新で表示。開発用成績は2,048更新ごとに記載。試験が異なっても同じ学習を使うため、表は両方に同じものを収録。2回分には数えない。
- [主試験の差](test/changes.csv)、[予備の差](reserve/changes.csv)は一行目の条件名から比較相手を引いた値の3試行平均と標本標準偏差。入力別の改善例・悪化例の番号はWiki 0〜127、青空128〜255。−1は該当例がない場合。[主](test/decisions.csv)・[予備](reserve/decisions.csv)ともに追加学習2群とBaseを全て比較。New対Againの `greedy_threshold` は参考値。
