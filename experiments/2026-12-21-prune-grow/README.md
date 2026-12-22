# 学習途中の削減と拡大を追試する

[研究記録](../2026-12-21-prune-grow.md)に仮説・判定基準・先行研究を記載。基準は `ef0546d` に加えた [変換](../../internal/train/prunegrow_test.go)、[学習](../../internal/train/prunegrow_train_darwin_test.go)、[教材の作成](../../internal/train/prunegrow_data_darwin_test.go)。MacのMetalで実施した。全トークンを通じてモデルの本体と2周目専用のLoRAを更新した。Pi上の速度を測る実験は含まない。

## 入力

リポジトリのルートから実行する。Go 1.27.5、macOS 26.5.1、Apple M2。MetalとCのコンパイラを有効にし、サンプラーのコンパイル時の追加の確率足切りを無効にする（既定値）。試験の実行以外では環境変数を設定する必要はない。

- 4,096字の文字表 `build/long-ja/final/alphabet.txt`。学習済み重みやAdamWの状態は読み込まない。
- [前の研究の資料作成手順](../2026-12-21-yamanote-names/README.md)で用意した `build/yamanote-names-wiki/articles.jsonl` と `Wiki-test.jsonl` を使う。後者からは以前使った試験記事のIDだけを読み、その記事を全て外す。出所は[Wikimedia 20231101.ja](https://huggingface.co/datasets/wikimedia/wikipedia/tree/main/20231101.ja)の第0シャード。[利用条件](https://huggingface.co/datasets/wikimedia/wikipedia#licensing-information)参照。
- [青空文庫](https://www.aozora.gr.jp/)の作品とメタデータを `build/prepare/hundred/` と `build/long-ja/library/` に置く。旧テストや保留作品は使わず、この実験内で学習に使わない作家を新たに分けた。資料の識別子と処理後のハッシュは [data.sha256](data.sha256) を参照。全文と切り出した本文はリポジトリに含めない。

## 生成、点検、学習

```sh
export CGO_ENABLED=1
prune_grow_test() {
    go test -buildvcs=false -count=1 -timeout 20h -tags metal,pixelsampler -v ./internal/train -run "$1"
}

prune_grow_test '^TestPruneGrow(Remap|Sensitivity|Decision|Cycles)$'
PG_PILOT=1 PG_FLOW=1 PG_SCORE_CHECK=1 prune_grow_test '^TestPruneGrow(Pilot|Flow|ScoreCheck)$'
PG_DATA=1 prune_grow_test '^TestPruneGrowData$'
PG_AUDIT=1 prune_grow_test '^TestPruneGrowAudit$'
shasum -a 256 -c experiments/2026-12-21-prune-grow/data.sha256
shasum -a 256 -c experiments/2026-12-21-prune-grow/train-code.sha256
PG_TILE_CHECK=1 prune_grow_test '^TestPruneGrowTile$'
PG_TILE=1 PG_TRAIN=42,77,123 prune_grow_test '^TestPruneGrowTrain$'
PG_FINAL=all prune_grow_test '^TestPruneGrowFinal$'
```

- 同じモデルを作り直すときは `build/prune-grow/` のない別の作業コピーを使う。途中で止めたときは同じ環境で `PG_TRAIN` をもう一度指定する。保存済みの1,024更新ごとの状態と対応するログがあればそこから再開する。同じコードと入力に限る。採点は `PG_FINAL=PruneGrow-42` のように個別にも実行できる。既存の最終集計があれば名前と重みのハッシュを確かめて再利用する。
- 試行42、77、123は初期値と断片の順番を変える。試行内の教材と順番は5条件で同じ。Small、Grow、PruneGrow、Randomは共通の2,048更新の状態から分岐する。Randomは同じ試行のPruneGrowが実際に削った数を受け取る。切り詰めた後の各層で残ったチャネルは元の順番のまま。新たに追加する重みは目標幅で初期化した行列の末尾を用いる。
- 実行中は `build/prune-grow/条件-試行/更新数.log.json` に累積の学習履歴が残る。最終的な `.safetensors` と `.json` の組はMacのPixel読み込み形式。途中状態は重みとAdamWをまとめた `.state`。書き出し直後に全テンソルを再読込して比較する。

## Metalの照合と再開

- [実行中の速度点検](../2026-12-21-prune-grow-metal.md)で追加した `PG_TILE=1` はテスト専用。上記の手順は照合後の処理で一貫して実行する例。実際には試行42の共有区間、PruneGrow、Grow、Targetの先頭4,096更新まで元の処理で学習した。以降は同じ学習状態から、加算順を保った4行4列の計算を有効にした。学習中の所要秒数は並行負荷と処理方式の影響を受けている。
- 厳密な再現性を点検するときは、別の作業コピーで `PG_TILE` を設定せずに `PG_TRAIN=42` を実行して、Target-42の1,024・2,048更新の状態を用意する。その後 `PG_TILE=1 PG_TILE_REPLAY=1 prune_grow_test '^TestPruneGrowTileReplay$'` で再計算する。[実際のSHA-256](tile-replay.log)と[人工データの結果](tile.csv)も記録した。元々4行4列の処理で作った状態を同じ方法で再現しても、元の計算との差の有無は確認できない。

## 削る単位をさらに小さくした追加試験

[追加計画](../2026-12-21-prune-grow-fine.md)は主実験の初回の見送りを確認してから設定した。主実験の条件に入れない。学習の分岐には主実験の途中状態も必要になる。学習終了後も `.state` と `.log.json` を残す。

```sh
PG_FINE_CHECK=1 prune_grow_test '^TestPruneGrowFineCheck$'
PG_TILE=1 PG_FINE=42,77,123 prune_grow_test '^TestPruneGrowFine$'
PG_RESERVE=all prune_grow_test '^TestPruneGrowReserve$'
PG_SUMMARY=all prune_grow_test '^TestPruneGrowSummary$'
```

`PG_FINE_CHECK` は試行42の2,048更新時点で8本が棄却されることを前提にしている。この判定が再現できない場合は点検を止め、特に0.03 BPCに近い境界での差を確認する。Fineは8本で見送りとなった直前の重みとAdamWの状態からだけ再計算する。主実験と分岐しない場合は同じ最終重みを再利用し、重みのハッシュまで一致させる。

## 記録の読み方

- [学習用と評価用の資料](data.csv)、[照合と文字数](audit.csv)。試験と予備は学習用の記事・著者を除外し、互いにも別の記事・著者を使った。1断片は65文字。先頭文字を与えて64文字すべてを予測させる。
- [学習中の損失](updates.csv)は訓練256更新ずつの平均。[開発用の推移](learning.csv)は固定の128断片での損失。更新番号が同じときの `trained` が操作前、`prune` と `grow` が操作直後。[削減候補](candidates.csv)の `selected` はその幅が採用されたことを示す。無作為削減の採否は影響の大小を再判定せず、対応する試行に合わせた。
- [回復](recovery.csv)は開発用データでの直前、直後、さらに1,024更新後を比較する。回復中にも新しい文章を学ぶ。通常の学習で得られる改善との差は、同じ更新数のGrowと比べて解釈する。削る位置を決めたときの指標と開発用の損失は違う文章を使う。
- [所要時間](timing.csv)は重みの更新にかかった実時間に[操作](events.csv)の時間を加えた。候補の選択と判定は含め、診断だけの評価、状態保存、最終採点は含めない。共有した区間を各行に含める。Macを独占した計測ではない。平均パラメータ数は各更新の教師文字数で重み付けし、計算量の目安として示す。1回の削減判定で勾配測定に8,192文字、選択前と各候補の計測にそれぞれ8,192文字を見る。これらによる重みの更新はない。
- [全試行の採点](scores.csv)、[平均と標本標準偏差](overview.csv)、[試行ごとの対応差](difference.csv)、[対応差の判定](paired.csv)。BPCは全語彙4,352個に対する1文字ごとの負の対数確率（底2）。正しい前文を与える。符号付きの差は左にある条件から参照条件を引いた値。BPCと反復率は負の値が改善。比較した試行ごとの方向と幅に対する基準であり、有意差検定は行っていない。
- [自由生成](generation.csv)は16文字の書き出しの後のみを数える。1試行で各資料128本ずつ。同じ書き出しを全モデルで共有した。原文も[48文字で別集計](original.csv)。`cycles` は末尾が周期2〜16で3回以上続いた場合と、1文字が6回以上続いた場合を合わせた本数。`single` はそのうち後者の本数。`dup2` と `dup4` は2文字または4文字の連続が2度目以降に出た窓の割合。128字は学習の長さを超えている。
- [CPUとMetalの照合](parity.csv)は同じ正解の予測で比較した。CPUが主値。予測した文字の正誤が変わった箇所と、正解の損失差が0.002 bitを越えた箇所は重複しうる。全語彙で次の正解を当てる試験と、4,096字に絞って文字を生成する試験は分けた。

[追加した時期](origin.csv)は、直前の拡大で増えたチャネルの数を母数に含めて、各層に一様な確率で削るときの期待本数と実際に削った本数を比較する。初回の削減と見送りには新旧の比較がないので表から外した。

## 次の文字がCPUとMetalで食い違った行

[検算コード](../../internal/train/repreadout_darwin_test.go)と[コードの照合値](readout-code.sha256)。上記の全比較と予備を保存した作業木で、以下を実行する。

```sh
PG_READOUT=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepReadoutParity$'
```

[検出行](readout-all.csv)と[実行結果](readout-all.log)。[大きさの比較](../2026-12-21-repetition-onset.md)のMediumを含め、主試験18組と予備24組の採点で延べ1,966,080文字。記録済みの正誤不一致2件だけを読み出し直した。いずれも片方で上位2字が同点だった。PruneGrowの試行77ではCPUが「で」を約0.00000381上に、Metalが「と」と同点で「と」を選択。Randomの試行123ではCPUが「た」と「て」を同点で「た」、Metalは「て」が約0.00000095高かった。いずれも主値のCPUでは正解。両方不正解で候補だけが異なる行は、この検査では検出しない。
