# 少し離れた繰り返しと過去の失敗を扱う

[計画・結果](../2026-12-22-repeated-spans.md)。前段の主試験で見つけた「3回続かなければ検出されない」という問題に対する追加の検証。主試験と予備をいずれも使わず、新しい256本を切り出す。

## 実行

[1回目の反復対策](../2026-12-21-repetition-learning/README.md)のデータ・モデルを用意する。基礎モデルは同じ学習済みのTargetとAdamWの状態。元のデータや重みがあるMacでリポジトリのルートから次を実行する。別の条件で結果を取り直す場合は作業コピーを分ける。検査済みの完了した重み・評価は再利用する。

```sh
export CGO_ENABLED=1
repeated_span_test() {
    GOMAXPROCS=3 go test -buildvcs=false -tags metal,pixelsampler -count=1 -timeout 20h -v ./internal/train -run "^TestRepSpan${1}$"
}
shasum -a 256 -c experiments/2026-12-22-repeated-spans/code.sha256
SPAN_DATA=1 repeated_span_test Data
shasum -a 256 -c experiments/2026-12-22-repeated-spans/data.sha256
repeated_span_test '(Sites|Replay|Counts|Decision)'
PG_TILE=1 SPAN_TRAIN=42,77,123 repeated_span_test Train
SPAN_EVAL=42,77,123 repeated_span_test Eval
SPAN_SUMMARY=all repeated_span_test Summary
```

単に保存値から表を作り直して照合する場合は、関数を定義し `SPAN_SUMMARY=archive repeated_span_test Summary` を実行する。文章や重みを使って再生成・再学習する手順とは分けた。

## コードと記録

- [分割](../../internal/train/rep_span_data_darwin_test.go)、[評価用文章の内訳](sources.csv)。前段のテストと予備・今回の試験で16字連続の完全一致がないことを点検する。青空文庫は前段と2著者が共通。自然文の採点に使うのはWikipediaと青空文庫が各128本×64正解文字。生成では同じ資料の先頭16字だけを与え、原文との同数比較には続く48字を使う。
- [負例の選択](../../internal/train/rep_span_mine_darwin_test.go)、[学習](../../internal/train/rep_span_train_darwin_test.go)、[境界例](checks.log)。主な変更箇所は生成した文字から教師を選ぶ部分。全条件で通常の交差エントロピーを学習し、追加の損失・係数・ラベル数は前段と同じ。ReplayはRefresh、SpanReplayはSpanとの間で最初の256更新の学習状態・負例・損失の一致を検査する。[学習記録](training.csv)の `fresh` は失敗した入力の数、`from` は各区間の失敗を提示した回数、`penalties` は実際に損失を与えた文字数。再利用では直前までに生成した未混合の負例を取り出す。
- [採点](../../internal/train/rep_span_eval_darwin_test.go)と[集計](../../internal/train/rep_span_summary_darwin_test.go)。[同じ長さの原文](reference.csv)、[試行別](scores.csv)、[条件別](overview.csv)。`dup4_pct` は1本45か所のうち2回目以降に現れた4字の割合。既出4字を1か所でも含む文章の割合とは異なる。`seen3_pct` は3文字列が基礎モデルの重み更新に使った窓の中に一度でも現れた割合。語義や流暢さを直接測る指標ではない。
- [入力ごとの増減](paired.csv)で最も改善・悪化した行はWikiを0〜127、青空文庫を128〜255とする0始まりの通し番号。主比較の結果、[対応差](changes.csv)と[判定](decisions.csv)の符号は左の条件から右の条件を引いた値。[試行別の要因差](factors.csv)、[試行をまたぐ要因差](effects.csv)。交互作用は再利用した場合の範囲差から、再利用しなかった場合の範囲差を引いた値。
- 全文、重み、途中の学習状態はローカルの `build/repeated-spans/` にだけ置く。数値とハッシュを `runs/` に保存する。
