# QW41 を Pi Zero W で測る

[実験ノート](../2026-12-25-qwen-10tps.md)に仮説、原典、判定条件、棄却した案、測定順を残した。以下はリポジトリのルートで実行する。モデルの準備と必要なツールは [Qwen の手順](../../ja/sarashina/QWEN.md) を参照。

## 版の対応

|ログの名前|ビルド|出力を選ぶ処理|比較の際の注意|
|---|---|---|---|
|base|`make qwen-zero`|全語彙、標準の qwen-fast|実験の基準は f9cf14e のイメージ|
|strict|`make qwen-strict`|全語彙、候補が一致したときだけ2位置目を採用|元と同じ積和順、ARMのAttention、先読みの幅256|
|full|`make qwen-full`|全語彙、同じ先読み|QPUの積和順とAttentionを変更。点数は変わり得る|
|speed|`make qwen-speed`|頻出語と履歴を採点。自信が低いと全語彙を計算|近似、1回目の主候補|
|search|`make qwen-search`|軽い索引で追加候補を探して再採点。特に不確かなとき全探索|近似、再調査後の主候補。先読み幅512、KVの読み出しを共有|
|trio|`make qwen-trio`|2位置のときの7ヘッドの割り振りを3・2・2にする|候補・演算順はsearchと同じ|
|recall|`make qwen-recall`|頻出語だけで即決せず、毎回追加の索引か全語彙を使う|searchの候補精度の比較用|
|trio-recall|`make qwen-trio-recall`|3・2・2の分担と即決を外す変更を両方使う|trioとrecallの効果を切り分ける|

すべて同じ QW41 C（309,012,032 バイト、CRC32 be34a60c）、BF16 KV、最大4,096位置。基準を含め、表示の `Y` はCPUとGPUの併用を指す。版の照合にはイメージのCRCまたはSHA-256を使う。元のQwen本体や辞書はこのフォルダに含まない。追加の小さな重みとID表は [assets](assets) に置いた。通常のビルドと分けており、他の版を試しても `build/qwen/boot/kernel.img` は切り替わらない。

## 測定を読む

```sh
d=experiments/2026-12-25-qwen-10tps
go run "$d/compare.go" -confirm "$d"/{base,strict,full,speed}-confirm.log
go run "$d/compare.go" -confirm "$d"/{base,speed,search}-confirm2.log
go run "$d/compare.go" -strict "$d"/{duocheck,turncheck,widecheck}-long.log
go run "$d/compare.go" -confirm "$d"/{base,search,trio,recall,trio-recall}-confirm3.log
go run "$d/compare.go" -confirm -strict "$d"/{search,trio}-confirm3.log
go run "$d/compare.go" -confirm -strict "$d"/{recall,trio-recall}-confirm3.log
go run "$d/compare.go" -strict "$d"/{turncheck,triocheck}-512.log
go run "$d/cost.go" "$d"/{speed,search}-confirm2.log "$d"/{turncheck,triocheck}-512.log
```

- 各組は別の4問。各問3回、開始位置をずらす。1回につき48個またはEOSまで。入力再利用なし、greedy。3回は装置のばらつきを見るためで、独立な問題は4問。1回目と2回目の速度の比較には同じ組の基準または速度版を使う。
- `decode` は各回答の先頭1個を除いた数の合計を、その区間のPi時間の合計で割ったもの。EOSを含む。`host` は同じ区間をUSB受信側で測り直した値。`overall` は各回答の先頭も数え、入力処理を含めた値。いずれもRAM転送・起動検査は別。チャットを1回起動しただけの体感速度とは違う。
- `complete_equal` は長さ、EOS、全選択IDが基準と同じ回答の数。分岐が出た場合は最初の違いまでを同じ文脈として数える。`second` と `both_bits` は次点IDと上位2スコアのビットの一致件数。`confirm_ok` は全回答一致かつ合算10 tok/s以上。必要なら `-strict` で全件の次点と点数も照合する。短いコードが動くかどうかをこの指標だけでは判断できない。
- `verified/proposed` は提案のうち照合が通り、実際に2個目を利用した数。`search_n` は索引呼び出し数。2位置をまとめることもある。破棄した投機分も処理時間に含む。ログの `search_build_us` は起動時の値を各回答に再掲するので合計しない。
- 個別の調整では `*-pair.log` がCとGo、`*-prior.log` が前回の3問、`*-long.log` がLRUの256個、`*-512.log` が512個。設定の選択に使ったため確認試験と区別する。1回目の確認に使ったのは [holdout.txt](holdout.txt)、2回目は [holdout2.txt](holdout2.txt)。3回目は [holdout3.txt](holdout3.txt)。前回の3問はさらに別にある。
- [cost.go](cost.go) は比較済みの `qwen-clock` 付きログで `p` を1入力あたり、`d` を先頭を除く1出力あたりのミリ秒に換算する。`ff` はゲートと上向き投影、`down` は復元側、`head` は語彙の採点。計時外には先読み器、通信、進捗通知等も含む。区間の内側にあるGPU単体の時計は重ねて足さない。2個分の計算で前後の待ちが偏るため64個ごとの速度も併記する。

## 実機で再測定する

[固定した第1組](frozen.sha256) と [第2組](frozen2.sha256)、[第3組](frozen3.sha256) には測定当時のイメージ等の指紋が入っている。ソース位置・ビルド環境が違うと同じ設定でもバイナリは変わり得る。測り直す際は新しいログと指紋を保存すること。USBを1プロセスで使い、開発用のブートローダーから動作中のPiを接続する。SDには書き込まない。

```sh
make qwen-zero
make qwen-strict qwen-full qwen-speed qwen-search qwen-trio qwen-recall qwen-trio-recall
./build/pillm dev run --if-changed --qwen
d=experiments/2026-12-25-qwen-10tps
out=$(mktemp -d)
bash "$d/verify.sh" "$out" first
bash "$d/verify.sh" "$out" search
bash "$d/verify3.sh" "$out"
```

初回にQW41 CをRAMへ入れた後、検証スクリプト自体は起動イメージだけを更新する。各組の最後には順にspeed、search、trio-recallが動作中になる。標準に戻すには `./build/pillm dev run --if-changed --qwen` を使う。USB切断時は完了したログを退避し、新しい出力先で取り直す。

## Mac の教師、索引と先読み器

ビルドだけなら再学習は不要。研究を再現する場合は Go と Mac の Accelerate を使用。Git履歴中の 5612de581b372482b19626b2ba95f7c140ef33a3 と前回の [実測ログ](../2026-12-25-qwen-5tps/) も必要。Goの研究コードは通常ビルドから除外した。`study.sh` は `cmd/qwenpack` の参照実装と研究コードを `build/qwen-10tps/_study` に揃える。`build` 内には大きな中間ファイルが作られる。乱数種は各処理で固定。演算ライブラリの違いで末尾のビットが変わる場合がある。

```sh
d=experiments/2026-12-25-qwen-10tps
u=build/qwen-10tps
bash "$d/study.sh" extract
for op in calibrate teacher extended broad routedata; do "$u/study" "$op"; done
"$u/study" risk 6 6144
"$u/study" tail
"$u/study" classify cost
"$u/study" draft 12 8 256 hard
"$u/study" draftpack more-8-256
"$u/study" rank
"$u/study" rescue
"$u/study" basis
"$u/study" tune 64
"$u/study" draft 12 8 512 top2 6
"$u/study" draftpack broad6-top2-more-8-512
"$u/study" route broad6-top2-more-8-512
"$u/study" audit tune32
```

|生成物（build/qwen-10tps）|収録したファイル（assets）|
|---|---|
|more-8-256.bin|draft.bin|
|risk-6-6144.bin|gate-6144.bin|
|risk-30000.bin|risk.bin|
|basis128.bin|basis128.bin|
|tune32-x.bin|query128.bin|
|broad6-top2-more-8-512.bin|search-draft.bin|
|route-broad6-top2-more-8-512-3.bin|route.bin|

`audit tune32` は開発データで比較する。固定したエクスポートの独立評価は `"$u/study" final`（extended 8）と `"$u/study" audit confirm`（broad 7）。後者は [audit-confirm.log](audit-confirm.log) に保存した。共通の文脈でMac版の全語彙の1位・次点が候補に含まれるかを調べる。Pi上の浮動小数点の丸め、投機ペアの破棄、出力が分岐した後の誤差は反映しない。出力された文章の正しさやモデル自体の正答率とは区別する。

3回目の入力は `"$u/study" recall data` で生成する。新規64問が他の教師・確認データの質問と完全一致しないことを検査する。 `"$u/study" recall dev` は開発7組、`"$u/study" recall confirm` は追加の独立64問。出力では `mode=guard_search_recheck` の行のうち `search_both` が即決あり、`recall_both` が即決なし。1位が候補から落ちた数は `top1_excluded`、次点が落ちた数は `runner_excluded`。

## 実装の検査

```sh
go test -buildvcs=false ./...
QWEN_VERIFY_MODEL="$PWD/build/qwen/boot/model.sfm" go test -buildvcs=false -count=1 ./cmd/qwenpack ./experiments/2026-12-23-sarashina-q4-gpu/qpu
f=$(sed -n 's/^QW_SEARCH := //p' ja/sarashina/qwen.mk)
QWEN_VERIFY_MODEL="$PWD/build/qwen/boot/model.sfm" SARA_ASSETS="$PWD/build/qwen-trio/assets" cargo test --locked --release --manifest-path ja/sarashina/Cargo.toml --features "$f" --target-dir build/qwen-trio/target
```

QEMUで実験版を確認するには、標準イメージを置き換えずに一時作業用のディレクトリから実行する。QEMUはARM経路の起動、USBプロトコル、再利用の確認用。実機のQPU時間は検証できない。

```sh
root=$PWD
sim=$(mktemp -d)
mkdir -p "$sim/build/qwen/boot"
ln -s "$root/build/qwen-trio/boot/kernel.img" "$sim/build/qwen/boot/kernel.img"
ln -s "$root/build/qwen/boot/model.sfm" "$sim/build/qwen/boot/model.sfm"
(cd "$sim" && printf '%s\n' '1+1は？ 数字だけで答えて。' '/length 8' 'Write a C function that squares an int. Code only.' 'Write a C function that squares an int. Code only.' /quit | "$root/build/pillm" dev sim --qwen --trace --reuse --length 4)
```

## 実機を使わない一括検算と、最後の動作検査

```sh
d=experiments/2026-12-25-qwen-10tps
bash "$d/check.sh"
```

上の検算は保存済みログだけを使う。下は実機にQW41 Cが既にあるときの再実行。 `trio` のファームウェアをRAMへ入れ、各時点の4問を1回ずつ計12問と、LRUの512個、固定シードとgreedyで入力再利用を確認する。 `check.sh` はリポジトリ内の記録が対象。新しいログは `go run "$d/compare.go" 参照.log 新規.log` で比較する。

```sh
out=$(mktemp -d)
bash "$d/smoke.sh" "$out" trio
go run "$d/compare.go" -strict "$d/triocheck-512.log" "$out/trio-512.log"
```

GPUの命令列は [vc4asmを用意した前回の記録](../2026-12-25-qwen-5tps.md) と同じ方法で検査できる。実機用のビルドでは収録済みの `.inc` を使う。

```sh
a=build/qwen-5tps/vc4asm
j=ja/sarashina
out=$(mktemp -d)
for inc in "$j"/*qwen*.inc; do
    b=$(basename "$inc" .inc)
    "$a/vc4asm" -V -C "$out/$b.inc" "$a/share/vc4inc/vc4.qinc" "$j/$b.qasm" || exit 1
    cmp "$out/$b.inc" "$inc" || exit 1
done
```
