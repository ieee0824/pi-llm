# 日本語の反復とFFNの応答

[候補の発見・再確認・ゼロ化](../2026-12-21-repetition-neurons.md)と、[位置と文字数をそろえた検査](../2026-12-21-repetition-patching.md)の記録。候補は同じ条件で学習したモデルごとに選んだ。層とチャネルが同じ番号でも別の学習の結果とは対応しない。標準の推論や保存済みの重みを変更する処理はない。

## 追試

[学習時の手順](../2026-12-21-prune-grow/README.md)で `PruneGrow-42`、`PruneGrow-77`、`PruneGrow-123` を作る。Go・Cのビルド環境とMetalタグは学習時と同じ。以下の推論はGoのCPU処理。ローカルに当該教材、旧実験の `Wiki-test.jsonl`、`Book-test.jsonl`、`articles.jsonl`、青空文庫の保留作品が必要になる。教材のハッシュは切り出し後のJSONL全体に対するもの。

```sh
export CGO_ENABLED=1
repetition_neuron_test() {
    go test -buildvcs=false -count=1 -timeout 20h -tags metal,pixelsampler -v ./internal/train -run "^TestRepNeuron${1}$"
}

shasum -a 256 -c experiments/2026-12-21-repetition-neurons/code.sha256
NEURON_DATA=1 repetition_neuron_test Data
shasum -a 256 -c experiments/2026-12-21-repetition-neurons/data.sha256
NEURON_ALIGN=1 repetition_neuron_test Alignment
repetition_neuron_test Swap
NEURON_TRACE=42,77,123 repetition_neuron_test Trace
NEURON_EFFECT=42,77,123 repetition_neuron_test Effect
NEURON_PATCH=42,77,123 repetition_neuron_test Patch
NEURON_SUMMARY=all repetition_neuron_test Summary
```

出力は `build/repetition-neurons/`。個別の試行には一つの乱数だけを指定する。最初から実行する場合は以前の結果を含まない作業コピーを使う。中断して再開する場合だけ、同じコード・重み・教材であれば `Effect` が生成済みの条件を再利用できる。本文を含む `*-local.csv`、JSONL、内部用の中間ファイルはローカルにとどめる。

教材と重みを使わず、ここにある集計元から全表を再確認する場合は次のコマンドだけでよい。条件別に全行の本数、解消、新規の発生、正解数、損失、同じ履歴での介入の前後差を再集計し、表と照合する。

```sh
NEURON_SUMMARY=archive go test -buildvcs=false -count=1 -tags metal,pixelsampler -v ./internal/train -run '^TestRepNeuronSummary$'
```

## ファイルの読み方

- [入力の内訳](sources.csv)は候補探索 `find`、再確認 `confirm`、語順を変えて比較する `patch` の順。各256本。各分割の行0〜127がWikipedia、128〜255が青空文庫。資料別の `index` は0〜127。書き出し16文字と、その後の48文字だけを使った。
- [候補一覧](sites.csv)は探索で選んだ各8か所。列 `pass`、`layer`、`channel` はすべて0始まり。文中の周回と層は1始まり、チャネル番号はCSVと同じ0始まり。重みを共有する5層の各320本を2周するので、物理的には1,600本、周回を区別した観測位置は3,200か所。各層のSwiGLU直後からdownに渡す値を最後の有効な走査で記録する。応答の強さは絶対値、入れ替えには元の符号付きの値を使った。
- `*-events.csv` は最初の反復成立位置と周期。位置は生成の先頭を0とし、未発生は−1。 `*-pairs.csv` は成立側と対照の組、`*-features.csv` は各3,200か所の平均と標準化した差。`onset` は後から判定した2回目の入り口、`cycle` は反復と判定する最後の1字を出す直前。`*_d` は対応差の平均を標本標準偏差で割った値。`reproduced` は確認用での反応量の基準。事前に反復を検知できた割合ではない。
- [全9条件の自由生成](effects.csv)と[対応する集計](overview.csv)は候補8か所の同時ゼロ化、周回と層を合わせた無作為8か所のゼロ化を各3通り、無介入の比較。`*-masks.csv` に該当箇所、`*-scores.csv` に出力ごとの数値と生成部のSHA-256を保存。`any` は途中を含めて一度でも反復した本数、`terminal` は48文字目の末尾が反復になった本数。解消と新規は無介入時との同じ書き出しの比較。通常文は正しい直前の文字を与え、全4,352候補での正解率と1字当たりの損失を測った。
- `*-one.csv` は既存の履歴を保ち、該当する一手だけ0を入れた結果。 `*-patch.csv` は同じ文字を並べ替えた別の入力での値に入れ替えた結果。[並べ替えの集計](patching.csv)を参照。どちらも `-detail.csv` に1件ずつ記録。これらの確率計算は生成と同じ4,096候補に絞った。損失差は介入後から元の値を引くため、正なら反復を完成させる文字が出にくくなった。 `changed` は最も高い確率の文字が変わった回数。入力全体を変えたときの `control_minus_base_bits` と、一部のニューロンの値だけを変えたときの `patch_delta_bits` を区別する。
- 実装は[データ](../../internal/train/repneuron_data_darwin_test.go)、[観測](../../internal/train/repneuron_darwin_test.go)、[ゼロ化](../../internal/train/repneuron_effect_darwin_test.go)、[並べ替えと入れ替え](../../internal/train/repneuron_patch_darwin_test.go)、[再集計](../../internal/train/repneuron_summary_darwin_test.go)。通常の推論との一致は[照合記録](align.log)を参照。

- [候補一覧](sites.csv)の末尾には、該当するチャネルを追加した直前の学習ステップ `added_after_step`、当時の列番号 `channel_at_creation` とモデルのハッシュを記録した。ステップ0は最初の幅128に含まれたチャネル。これは[学習の削減・拡大の履歴](../2026-12-21-prune-grow/runs/)を逆順にたどった識別用の情報。学習時には重要度の低い列を削ったあとに生き残りを詰めるため、現在の列番号と最初の列番号は異なることがある。
