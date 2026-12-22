# 必要な名前と機械的な反復を分ける実験

[仮説・先行例・判定](../2026-12-22-context-reuse.md)。起点は [PruneGrow の Target](../2026-12-21-prune-grow/README.md) の3試行で、1回目の[反復の追加学習](../2026-12-21-repetition-learning/README.md)と同じ通常文・同じ更新数を使う。前段を再現し、Target の学習状態を含めて残す。実験のソースに変更がある場合は別の作業コピーで実行する。終了済み条件は入力と重み等を照合して再利用する。

## 手順

macOS のリポジトリのルートで実行する。重みや原文を生成しない集計だけの確認は、下の関数を定義して最後の `archive` を使う。Go、Metal、C の文字選択器が必要。

```sh
export CGO_ENABLED=1
context_reuse_test() {
    GOMAXPROCS=3 go test -buildvcs=false -tags metal,pixelsampler -count=1 -timeout 20h -v ./internal/train -run "^TestContextReuse${1}$"
}
shasum -a 256 -c experiments/2026-12-22-context-reuse/code.sha256
REUSE_DATA=1 context_reuse_test Data
shasum -a 256 -c experiments/2026-12-22-context-reuse/data.sha256
cmp build/context-reuse/input.txt experiments/2026-12-22-context-reuse/input.txt
PG_TILE=1 REUSE_CHECK=1 context_reuse_test Loss
context_reuse_test Scoring
PG_TILE=1 REUSE_TRAIN=42,77,123 context_reuse_test Train
REUSE_EVAL=42,77,123 context_reuse_test Eval
REUSE_SUMMARY=all context_reuse_test Summary
REUSE_SUMMARY=archive context_reuse_test Summary
```

- [データの作り方](../../internal/train/context_reuse_data_darwin_test.go)は、[旧実験の人名の分割](../../internal/train/railnames_test.go)を使用。Xが第1の役割、Yが第2。人物を替えた2つの前提でそれぞれ2問を出し、正解はXY・YXの計4問。A〜Dは1分野16組×4分野、E・Fも各分野16組。試験では同じ組の繰り返しを含むので、場面数と別人の数は違う。EとFは同じ組に対して問いと事実の言い方を替える。[入力の照合](input.txt)。
- [学習](../../internal/train/context_reuse_train_darwin_test.go)では6本の本文のうち正解384文字と、4問の答え8文字か12文字を合わせた交差エントロピーを384で割る。Jointだけ[前段の負例の損失](../../internal/train/replearn_loss_darwin_test.go)を加える。長さ64でそろえた余白、問題文、負例以外の自己生成文は採点しない。[構成別の勾配の検算](loss.log)、[各区間の学習](training.csv)。
- [採点](../../internal/train/context_reuse_eval_darwin_test.go)は、自然文に前段の未使用の `reserve` 256本を使用。前段の `test` 256本は合算しない。関係の問題は今回の `test` 384場面を使用。自然文のみを追加確認するFixedは合成問題の新規比較から除外。生の答えと通常文はローカルの `build/context-reuse/` と `build/repetition-learning/` に残す。集計のために数値・ハッシュだけを保存した。
- [集計](../../internal/train/context_reuse_summary_darwin_test.go)の[試行別の回答](answers.csv)で `exact` は名前と句点、`name_prefix` は末尾の成否を問わず先頭が正解の名前、`listed_prefix` は登場したどちらかの名前で始まる回答、`first_char` は正解の初字で始まる回答。Cの初字は両方の人物に共通。二択では人物ごとにその名前を入力したときの対数確率を比較する。同点は正解に含めない。`pick_x` と `pick_y` は二択で4問とも同じ役割の方を選ぶ場面の数。主指標は4問全てで生成が句点まで一致した場面の割合。
- [条件ごとの平均・標本標準偏差](overview.csv)、[4問正解の差](contrasts.csv)、[方向と判定](decision.csv)、[自然文の評価](scores.csv)、[通常文で解消した反復と新たな反復](paired.csv)、[自然文の判定](verdict.csv)、[両立の判定](together.csv)。主指標と補助指標の差の符号は左の条件から比較先を引いたもの。自然文の `any` は48字の途中を含む反復であり、48字の最後だけの割合は `terminal`。自然文関連の表の定義は[前段と同じ](../2026-12-21-repetition-learning/README.md)。
