# 内部状態を表示する手順

[調査と計画、限界](../2026-12-21-state-space.md)の探索に使う。作業場所は pi-llm のルート。Mac の Go と、通常の生成にも使う C サンプラーを使う。モデルの学習や SD カードの変更は行わない。

## 既存の記録から集計する

```sh
export CGO_ENABLED=1
state_space_test() {
    go test -buildvcs=false -count=1 -timeout 20h -tags metal,pixelsampler -v ./internal/train -run "^TestRepSpace${1}$"
}

shasum -a 256 -c experiments/2026-12-21-state-space/code.sha256
state_space_test '(PCA|Alignment)'
SPACE_SUMMARY=archive state_space_test Summary
```

[各入力の記録](runs/)の開始位置と周期を[別の反復判定](../2026-12-21-repetition-onset/runs/)と照らし、3経路を対応させ、[再訪の集計](revisit.csv)が再現されるかを調べる。この手順では元の文、重み、学習を必要としない。96次元の値そのものを取り直す場合は次の手順を使う。

## 学習済みモデルから再生する

[固定幅3種の手順](../2026-12-21-repetition-onset/README.md)で試験の文章、語彙、保存済みの重み、各試行の `-progress.json`、`-cycles.csv` と `-local.csv`、Target-42 の `-contexts.csv` を用意する。原文を含むファイルも手元で必要となる。Go の逐次推論で再生し、各文字の入力直後を取り出す。タグは読み込みコードを共用するためのもの。再生自体に Metal の計算を使わない。

```sh
SPACE_EXTRACT=Target-42,Small-42,Medium-42 state_space_test Extract
SPACE_PAGE=Target-42,Small-42,Medium-42 state_space_test Page
SPACE_SUFFIX=1 state_space_test Suffix
SPACE_PLOT=1 state_space_test Illustrations

SPACE_EXTRACT=Small-77,Medium-77,Target-77,Small-123,Medium-123,Target-123 state_space_test Extract
SPACE_SUMMARY=all state_space_test Summary
```

- ローカルの `build/state-space/index.html` をブラウザで開く。ネットワーク接続は不要。画面に含む3規模は seed 42 のもの。初期表示（Wiki 77）の12字目と8字目を比較し、「反復を抜ける」を押して47字目を見る。「同じ句の直後」は学習中の全出現から次の1字がある位置と、毎回1位を選ぶ48字中に句と次の字が収まる位置を取る。絞り込みでは軸を保つ。「文字の配置」は4,096字の重みを共通の軸に置いた別の図。
- 例の軌跡と語彙のみなら `SPACE_QUICK=Target-42 state_space_test Quick`、`SPACE_PREVIEW=1 SPACE_PAGE=Target-42 state_space_test Page` でも簡易版が作れる。フル版と同じ出力先なので必要な場合だけ行う。
- 原文、プロンプト、生成の全文、学習済みの文字の重みが JSON や閲覧用のページに含まれる。これらはローカル用として Git の管理外の `build/` に置く。下の図の数値には原文や重みを含めない。

## 指標と図

- 生成位置は1始まり。表示上の文字 k はその文字を選ぶ**直前**の状態で、1字目ならプロンプトを読み終えた状態。実際の出力候補スコアには、共有重みの256番以降の行とこの状態との内積を使う。同じ出力を作れたことを毎回1位・抽選ともに再生時に照合する。履歴の違いは比較できるが、表示する量は KV キャッシュ全体の状態ではない。
- [集計](revisit.csv)の `first_second` と `second_third` は、最初の繰り返し区間に含まれる各文字を**読んだ直後**の状態どうしのコサイン類似度。図の時刻でいうと1つ先。最後の文字も測るため48字すべてを読み終えた状態まで計算する。連続した2周の同じ位相を比較して周期内で平均し、次に入力ごとに等重みで平均。原文と抽選にも最大確率の経路で検出した位置を使う。1文字周期は検出に6回を要するが、比較にはほかの周期と同じく最初の3周を使う。
- `match_*` は同じ入力で発生周期と同じ間隔の位置対を全48字から集め、最後の字が同じで直近の周期分の文字列は異なる場合だけ集計。入力ごとに平均した上で、1組以上を得た入力の平均を取る。対象が変わるので参考値。`greedy_above_both` は2→3周で最大確率が両対照を厳密に上回った入力数。行ごとに分母が同じ3経路に共通の列。
- [句を合わせた比較](suffix.csv)は別の学習窓、別の生成の初回ずつ、同じ生成の最初と直後の連続した出現を分離する。前二者は可能な全ての順序なしの対を取る。対を独立な実験反復としては扱わない。
- [軌跡](trajectory.csv)はWiki 77 の48位置×3経路の投影と4字前との類似度。[候補の比較](decisions.csv)は同じ最大確率の出力で「時」の次に来る「、」と「に」の確率とスコア差。差は重みから別途64ビット浮動小数点で求め、確率比の自然対数とのずれが0.0001以内であることを確かめる。[同じ句の直後](cloud.csv)の位置の元の文は含めない。これらの図が表示する分散の割合は[寄与率](projections.csv)にある。PCA は96次元を平均中心化して計算。各軸の向きは絶対値が最大の係数が正の側となるようそろえた。軸は各投影独自のもので、図を越えて解釈しない。
- [再生](../../internal/train/repspace_darwin_test.go)、[主成分分析](../../internal/train/repspace_pca_test.go)、[集計と照合](../../internal/train/repspace_revisit_darwin_test.go)、[閲覧用のひな型](../../internal/train/testdata/repspace.html)。
