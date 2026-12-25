# 同じ4bitのQwenでFFNを組み直した記録

[仮説、調査、試した順番と判断](../2026-12-25-qwen-ffn-redesign.md)と、[Pi Zero W での起動手順](../../ja/sarashina/QWEN.md)を参照。今回の比較は Qwen2.5-Coder 0.5B Instruct、QW41 C、BF16 KV、4,096位置、greedy。学習し直していない。USBからRAMに起動ファイルとモデルを入れる。開発用SDは変更していない。

**確認用4問を各3回**、初回を除く564個で `base` 12.0169 → `best` 12.4926 tok/s。1個あたり83.216 → 80.048 ms。両候補のIDと点数は初回を含む576個全てで一致した。目標の15個/秒には届かなかった。

## どの実装を比較したか

|表での名前|実機の起動ファイル|違い|
|---|---|---|
|trio|`qwen-trio`、b6aa8a4d|以前の高速版。次を1個先読みして検証する。系列によって候補語彙も絞る|
|base|従来の `read2`、702fbcd6|今回の基準。`qwen-trio-stream` に相当。Attentionの投影と読み出しを変更済み|
|ffn|`qwen-trio-ffn`、cc44712a|768行のまま、2位置の計算で入力の一度目の読み込みと積を兼ね、別の出力にも同じ入力を使う|
|best|`qwen-trio-ffn-span`、5e665404|gateとupの主部を1,536行ずつ並べ、末尾の重みもGPUのL2を新しく埋めない経路で読む|

考え方の出発点は[FMatrixの共有則](https://github.com/ieee0824/fmatrix/blob/faf6f6d508df71cb1a874a5a6e89da921af740d8/docs/SHARE_SEARCH.md)。この重みでは、和を再利用するために添字を置くと表が大きくなる。そこで共有するのは、**同じ入力と零点の補正**。重みとFP32の倍率を再量子化せず、RAMへの展開時に並びだけを変える。RAMを入れ替える前には逆変換する。

- [並べ替えと逆変換](../../ja/sarashina/src/qwen/stripe.rs)と[ARM側の準備](../../ja/sarashina/src/qwen/center.rs)。gateとupは入力896個を共有し、出力はそれぞれ4,864行。最初の4,608行をまとめて扱い、残り256行ずつは両方を1回で処理する。downは4,864入力、768行と128行の合計896行。
- [演算の順序と同期](../../ja/sarashina/src/qwen/accel.rs)、[GPUへの割り当て](../../ja/sarashina/qpu.h)、[VC4命令の本体](../../ja/sarashina/gemv4qwenplane.qasm)。1,536行は12基×16レーン×8組。2位置で最初の組の乗算と入力の保存を重ねる。1位置、2位置、入力処理用の配置が食い違わないようにする。
- 旧trioとbaseの間では和の順序が一部変わる。今回の厳密な照合対象はbase。1位・2位のIDと点数のビットを照合する。全語彙を採点するモデルとの等価性や生成したコードの正しさまでを保証する検査ではない。

## 数字の読み方

- [開発用5問](development.tsv)と[設問別](per-question.tsv)はCとGo各64個まで、既出のPython、Rust、文章各48個まで。合計268個、最初の5個を除く263個。`ffn-rebuild` と `ffn-span-release` が再ビルド後の値。`price-` は追加の時計付き。[幅別カウンタ](widths.tsv)は先頭2問での別試行で、要した時間には重なる部分がある。
- [確認用4問の合算](heldout.tsv)、[3巡の速度](rotations.tsv)、[設問別](heldout-questions.tsv)、[長文LRU](long.tsv)、[長文を約64個ずつに分けた値](windows.tsv)。初回の転送、GPU照合、起動時の検索表構築は除外。4問は各48個またはEOS。再利用なしで順序を1個ずつ回転し3回。設問別の番号は実行順で、1巡目の1→2→3→4が2巡目は2→3→4→1、3巡目は3→4→1→2。LRUは既出の1問を最大256個。試行数が異なるので混ぜない。
- `decode_tok_s` は初回を除いたトークンの総数を機器で測った継続時間の合計で割る。`host_decode_tok_s` はMacの受信時間、`mean_first_s` は最初の1個までの平均、`overall_tok_s` は入力処理と最初の1個も含める。`gate_up_ms`、`down_ms`、`rest_ms` は継続1個あたり。`proposed` は先読み検証回数、`verified` はうち2個とも使えた回数。
- [1個、棄却、2個の単価](prices.tsv)の実測は先頭行のみ。[正答を知ったときの最大ペア数](oracle.tsv)、[読み出し時間と発行時間の仮定](span-ceiling.tsv)、[もし幅で方式を無償で選べたら](choice.tsv)は条件付きの計算。これらから実測の生成速度を主張しない。

## ログだけで集計を再現する

リポジトリのルートで実行する。GoがあればMac上の元の重み、USB機器、QEMUは不要。生成した表は `build/qwen-ffn-redesign/verify` に置き、保存値と1バイトずつ比較する。

```sh
p=experiments/2026-12-25-qwen-ffn-redesign
bash "$p/verify.sh"
```

[再集計](verify-hardware.sh)はイメージとモデルのCRC、実行・待機クロック、温度、異常フラグ、回答長、EOS、トークン時刻、各巡での再現性を確認する。目標未達なら `confirm_ok=false` と表示する。テストが通ることと15個/秒を超えることは別々に扱う。

[実機ログ](device/)には、ファイルごとに切り替え前後と測定後の状態、イメージの識別値、全トークンの記録を収めた。重複する連結ログは保存せず、集計時にその都度連結する。末尾の入力待ち記号の空白は除いた。上限でUTF-8が途中で切れた `TEXT` 行と空白で終わる `TEXT` 行だけは `TEXT_QUOTED` としてGo文字列で可逆に保存した。`TOKEN`、`PIECE`、`STATS`、`RESULT` はそのまま。元の装置の失敗は [1回目の起動検査](device/failed-span2-count/short.log)、[2回目の検査停止](device/failed-span2-check/short.log)、[最初のドライバ停止](device/read2/driver-error.log)に残した。通常の比較集計に失敗した未完の試行は含めない。

## MacとQEMUで試す

[変換とビルド](../../ja/sarashina/QWEN.md#変換とビルド)で `build/pillm`、`build/qwen/boot/model.sfm`、トークナイザを用意する。重みは309,012,032バイト、SHA-256 `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`。既存の[候補選択用資産](../2026-12-25-qwen-10tps/assets/SHA256SUMS)はビルドごとに照合する。以下はUSBを使わない。

```sh
p=experiments/2026-12-25-qwen-ffn-redesign
out=build/qwen-ffn-redesign
make qwen-trio-ffn qwen-trio-ffn-span
bash "$p/build.sh" read2
bash "$p/build.sh" suf3-edge-vfp-span2
bash "$p/dispatch.sh"
bash "$p/sim.sh" read2 --confirm
bash "$p/sim.sh" qwen-trio-ffn --confirm
bash "$p/sim.sh" qwen-trio-ffn-span --confirm
FFN_CANDIDATE=qwen-trio-ffn-span bash "$p/confirm.sh" --from-reference
SARA_ASSETS="$PWD/$out/work/assets" QWEN_VERIFY_MODEL="$PWD/build/qwen/boot/model.sfm" \
  cargo test --locked --release --manifest-path ja/sarashina/Cargo.toml \
  --target-dir "$out/tests" --features "$(cat "$out/suf3-edge-vfp-span2/features.txt")"
```

- [QEMU](sim.sh)はARM側のCPU経路だけを実行する。3問の入力と接頭辞、各4トークンの両順位・点数を照合。[ARM制御試験](dispatch.sh)はGPUの起動と完了の境界を置き換えて、範囲、配置、取り消し、異常を検査する。[記録](dispatch-final.log)。
- [命令再生](confirm.sh)は別に、3問からそれぞれ連続する2位置の入力を作り、同一の実モデルの4bit係数と倍率を用いてGoでVideoCore IVの命令を追う。VC4の切り捨て丸めを使う。主部の24層、入力の幅3〜16の例、端数の全出力を検査する。実機の待ち時間は再現しない。[配置と末尾のテスト](layout_test.go)の `AUDIT` 末尾4行は参考用に主部式と端数式を比べた値。旧端数と新端数を直接照合したものは `EDGE` 行。
- [アセンブル照合](../2026-12-25-qwen-15tps/verify-asm.sh)にはvc4asmが必要。[前回の準備](../2026-12-25-qwen-15tps/README.md#macでのビルドとqemu)を参照。[照合結果](verify-asm-final.log)、[Rustテスト](rust-tests.log)、[Goテスト](go-all.log)。
- `build.sh` は実験用の作業ディレクトリを共有する。複数の組み合わせをビルドする際は直列で行う。QEMUで同時に生成する場合は `sim.sh` がファイルを分離する。

## FFNの別方式を再現する

Macの参照実装は元の回答履歴を与えて次の予測を比較する。回答の途中で1位が変わったあとも基準の正解系列に戻す。1位が合っている割合は全履歴を自分で生成させたときのコード正答率ではない。`alternatives.sh` などは既存の参照実装のコピーを `build/` 内で検査用に加工する。元のファイルは書き換えない。

```sh
p=experiments/2026-12-25-qwen-ffn-redesign
go run -buildvcs=false "./$p/share"
go run -buildvcs=false "./$p/bitslice"
go run -buildvcs=false "./$p/bitslice" -signed
go run -buildvcs=false "./$p/stream"
bash "$p/gate.sh"
bash "$p/gate.sh" --shift
bash "$p/alternatives.sh"
FFN_REUSE=yes bash "$p/alternatives.sh"
bash "$p/tiers.sh"
bash "$p/subspace.sh"
bash "$p/splitdraft.sh"
```

|方式|全条件の記録|何を調べたか|
|---|---|---|
|部分和、符号の共有|[share](share.tsv)、[bitslice](bitslice.tsv)、[signed](signed.tsv)|積や加算を減らしたとき、位置の表を入れても小さいか|
|貢献の小さい中間値を省く|[gate](gate.tsv)、[shift](shift.tsv)|2位置の和集合で本当に重みを読まずに済むか|
|層の省略、回帰、重要度の概算|[alternatives](alternatives.tsv)|[FFN-SkipLLM](https://arxiv.org/abs/2404.03865)や[Prox](https://arxiv.org/abs/2607.27591)を参考にした簡略版。層を外す方法と層内の一部を外す方法を分ける|
|過去の結果を使う|[reuse](reuse.tsv)|直近1、8、32個のFFN入力と比較する|
|細かい桁を省く|[tiers](tiers.tsv)|[SpAx](https://arxiv.org/abs/2610.02598)を参考にした近似で次点まで維持できるか|
|狭い部分空間で近似|[subspace](subspace.tsv)|射影後の誤差と、分岐に必要な追加の読み出しを比べる|
|圧縮しながら積和|[stream](stream.tsv)|[MINE](https://arxiv.org/abs/2611.09424)を参考に、rANSから4bitを直接復元して小計を作る。16レーンを揃え、辞書、状態、倍率も数える|
|提案する部分だけを分離|[splitdraft](splitdraft.tsv)|[STeP](https://arxiv.org/abs/2612.27245)を参考に、追加で読む重みと省ける本体の呼び出しを比較する|

## 実機のログをとり直す場合

[board.sh](board.sh) はUSB接続した実機のRAMを使う。対話中には実行しない。`build/qwen-ffn-redesign/image` と `verify-rotation` を作ってから、同じQW41 CをRAMで起動しておく。

```sh
p=experiments/2026-12-25-qwen-ffn-redesign
out=build/qwen-ffn-redesign
go build -buildvcs=false -o "$out/image" "./$p/image"
go build -buildvcs=false -o "$out/verify-rotation" experiments/2026-12-25-qwen-10tps/compare.go
./build/pillm dev run --if-changed build/qwen-trio-ffn-span/boot/kernel.img build/qwen/boot/model.sfm
bash "$p/board.sh" qwen-trio-ffn-span "$out/local-five" dev
```

`dev` は開発5問。`short` は起動検査と8個の生成、`long` はLRU。出力は毎回別の新規ディレクトリを指定する。[4方式の測定順](run-board.sh)は保存時と同じ4個のイメージが揃う場合の手順。古いイメージのCRCは、同じ計算を行う再ビルドでもソース行番号等の差で変わる。古いバイナリはリポジトリに含めていない。異なるイメージに今回のCRCを付けない。

`suf3` は末尾2種類の読み出しを選ぶビットマスク。全キャッシュを迂回する設定ではない。`spill2` と `spillwide2` はCPUへ途中の積を送る別実験で通常の2ビルドには含まない。機器の異常が出た場合は次の起動を強制せず、記録と接続状態を確認する。
