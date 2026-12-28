# pi-llm

初代 Raspberry Pi Zero W (BCM2835 / ARM1176JZF-S) 用のベアメタル物語生成デモ。
[Pi の起動ファームウェア](https://www.raspberrypi.com/documentation/computers/config_txt.html#kernel)
が kernel.img を 0x8000 にロードし、start.S がスタック、VFP、BSS を初期化する。
infer.c は日本語の通常版と WhiteMatter 版、英語の [stories260K](https://huggingface.co/karpathy/tinyllamas/tree/main/stories260K) に対応。Linux、libc、ネット接続は起動時に不要。

## Mac から使う

リポジトリ直下で `make cli` を実行すると、Go 1.25 以上で `build/pillm` を作成する。初回は Go の依存モジュールを取得する。教材生成・学習・変換・評価・USB操作にPythonやMLXは不要。[移行記録](MIGRATION.md)に過去の実験を再現できる範囲を記載した。

```sh
make cli
build/pillm --help
build/pillm phrase '澪の姉は葵。凛の姉は結。夜は家、夕は浜、昼は山、朝は庭。凛の姉の予定（昼の前）：'
build/pillm phrase --check
```

[4専門モデルの短文生成](ja/phrase/README.md)は Mac 上で実行する。上の例では「朝、結は庭で花を植える。」と表示する。

### Macで同じ書き出しから生成を比較する

[反復を学習したモデル](experiments/2026-12-21-repetition-learning/README.md)を作成した作業コピーで、書き出しの続きを指定文字数だけ表示する。各行に必要な重みは `.json` と `.safetensors` の組で、コマンドには拡張子を付けない。

```sh
build/pillm pixel --chars 128 build/repetition-learning/Plain-42 '小さな駅で二人は別れた。その翌朝、'
build/pillm pixel --chars 128 build/repetition-learning/Fixed-42 '小さな駅で二人は別れた。その翌朝、'
```

`--chars` はPixel A用。辞書から毎回最も確率の高い文字を選び、入力を除く続きを表示する。従来の `pixel` コマンドは出力の長さをバイト数で扱う。[モデルの一覧と個々の出力の比べ方](experiments/2026-12-22-repetition-comparison.md)。

[登場人物の名前を本文から写す実験](experiments/2026-12-22-recombination.md)では、`--chars 3 --gate build/recombination/Copy-42-gate.json build/answer-position/Point-42` の後に書き出しを渡す。重みはローカルで作成する。係数ファイルは学習元のモデルと文字表に対応する。

[書き出しを参照する実験](experiments/2026-12-22-prompt-cache.md)では、`pixel --chars 64 --recall 0.06,12` の後にモデルと書き出しを渡す。これはTarget-42の開発例で選んだ設定。入力の最後の31か所までを使い、モデルの出力確率に6%だけ混ぜる。生成した字は参照先に加えない。ほかの設定は[比較の手引き](experiments/2026-12-22-repetition-comparison.md)に記載。

[長い並びの反復を抑える実験](experiments/2026-12-22-input-output-repeat.md)では、`pixel --chars 128 --recall 0.06,12 --dampen` のように指定できる。`--dampen` 単独でも使える。書き出しは抑制の対象外で、生成済みの直近256字だけを照合する。

[参照率の実験](experiments/2026-12-22-recall-weight.md)では、同じ本体に7個の係数を加え、1字ごとに書き出しを参照する割合を変えた。[係数の書き出しと使い方](experiments/2026-12-22-recall-weight/README.md)に沿って `--recall-weights` を指定する。Newでは原文の次の1字の正解が増えた一方、自由生成では入力の語句をそのまま書き写す例が増えた。いずれもMac用で、指定を省けば従来どおりに動く。

[同じ100万パラメータの行列の形状と演算数](experiments/2026-12-22-repetition-comparison.md#このモデルの行列はどれくらい大きいか)と、[FMatrix の Pi Zero 実測の検算](experiments/2026-12-22-fmatrix-review.md)を記録した。後者は開発用 New-42 の出力と実機ログを照合し、学習済みの重みを差分で表したときに省ける積の数も数えた。

### Piをつながずに関係モデルを試す

同梱の重みを使う。上から、家族と位置の推論、専門モデルの混合4条件、複数人の箱の交換。既定のシードは41で、末尾に `--seed 42` または `--seed 43` を指定できる。

```sh
build/pillm demo kin 本:持ち主:太郎 太郎:親:結衣 結衣:場所:玄関 --ask 本:持ち主:親:場所
build/pillm demo mix4 鍵:持ち主:太郎 太郎:親:花子 花子:場所:台所 --ask 鍵:持ち主:親:場所
build/pillm demo swaps さくら=緑 葵=黒 翔=赤 --swap 翔,葵 翔,さくら --ask さくら
```

## Goで教材とPi用の重みを作る

`make prepare` で合成物語、語彙、関係・交換・短文生成の教材を `build/prepare/` に出力する。青空文庫の教材は `make prepare-books` で別途生成する。学習済みFP32モデルがある場合は、例えば `build/pillm prepare quantize wm` でPi用のINT8重みを作れる。[入力ファイルと照合方法](MIGRATION.md)を参照。

## Goで4K関係モデルを学習する

MacのCPUで初期化から学習し、再帰処理の順序と強さを調整する。Python・MLXは不要。出力は `build/train/kin42/` に保存する。新規学習ごとに異なる `--run` 名を使う。

MacのGPUを使う場合は[Metal版の学習手順](TRAINING.md#macのgpuで学習する)を参照。Apple M2での[WhiteMatter最適化後の比較](experiments/2026-12-20-metal-parity.md)では、4Kの関係モデルと約1Mの日本語モデルの両方でMetalが速かった。

```sh
make cli
build/pillm prepare exercises
build/pillm train kin --seed 42 --batch 64 --steps 2025 --save-every 405 --run kin42
build/pillm train fit-kin --seed 42 kin42
build/pillm score-kin build/train/kin42/fit-kin.safetensors
make test-kin KIN_WEIGHTS=build/train/kin42/fit-kin.safetensors
```

最後の行はLLVMとQEMUを使い、`build/kinpi/kernel.img` を更新して検査する。SDには書き込まない。通常の `make kin` は引き続き公開済みの重みを使う。[学習の再開、他モデル、精度の確認範囲](TRAINING.md)も参照。

## 過去の実験をGoで再評価する

```sh
make report
open build/reports/index.html
```

[評価の対象とデータの出所](ja/replay/README.md)に沿って10系統を集計する。重みからの再実行、予測からの再採点、保存済みの記録値を区別して表示する。HTML、CSV、JSON、Markdown を生成する。以前の学習環境や Pi 実機は不要。

## Pi Zero W の4K関係モデル

`make kin` で `build/kinpi/kernel.img` を作る。`make test-kin` で QEMU の起動と全1,728問を検査する。すでに kin-v1 が入った Pi なら再書き込みなしで次の操作ができる。

```sh
build/pillm usb --ping
build/pillm usb 本:持ち主:太郎 太郎:親:結衣 結衣:場所:玄関 --ask 本:持ち主:親:場所
build/pillm usb --kin-bench
```

質問の答えは「玄関」。[入力形式と語彙](ja/kin/README.md)を参照。計測結果は `build/kinpi/usb-*/` に保存される。以降の例はモデルごとに該当するイメージを使用する。

## 実験の進め方

[研究方針](AGENTS.md)に沿って、仮説、先行研究の調査、実験、まとめの順に[実験記録](experiments/TEMPLATE.md)を作成する。

## Intel NUCの実機とMacのVMで x64 UEFI を試す

実機で[署名付きLAN起動](nuc/lanboot/README.md)を設定済みなら、USBをNUCに挿したまま、Macの [NUC-LAN.command](nuc/NUC-LAN.command) から3Bを起動・再接続できる。通常の推論から `/quit` で次のEFIの受信待ちに戻る。[2種類のEFIを同じ起動中に実行した記録](experiments/2026-12-28-nuc-efi-lan.md)。

[手順と検証範囲](nuc/README.md)。QEMUでUEFIアプリを起動し、仮想LANを通してMacから質問を送る。ゲストがQwen2.5-Coder-Instructのトークン化・推論・復号を行う。起動ディスクでは0.5B、LAN経由では0.5B、1.5B、[3B（研究・評価用）](nuc/README.md#3bをlanから読み込む)を使える。実機のディスクは使わない。

```sh
make qwen-fetch
make nuc-kit
./build/pillm nuc sim --info
./build/pillm nuc sim --length 4 '1+1は？ 数字だけで答えて。'
```

実機でUSBを挿したままモデルを交換するには、[LAN起動の手順](nuc/README.md#lan経由でモデルを交換する)を参照。初回に `make nuc-lan` で作った起動ファイルと設定を置く。その後はMacの `/load` で転送し、`/swap` で直前のモデルに戻せる。

コード生成には[1.5B](nuc/README.md#15bでコードを生成する)と[3B](nuc/README.md#3bをlanから読み込む)の手順を参照。`--code` は短いコードだけを要求し、指定がなければ予測上限を128にする。`--reuse` を併用すると同じ書き出しの入力を再利用できる。[モデル選定](experiments/2026-12-27-nuc-model-selection.md)と[コード生成の比較](experiments/2026-12-27-nuc-coder-15.md)に採点方法と失敗例を記録した。同じ規則を使い続けるときは [共通指示](nuc/README.md#共通の指示を付けて続けて質問する)を `--instructions` で渡せる。

[NUC11PAHi3で1.5Bと3Bを比較](experiments/2026-12-27-nuc-coder-3b.md)した。新規のPython関数12問を正順・逆順で測ると、先読みを使う1.5Bは5問正解・継続30.32予測/秒、3Bは7問正解・15.32予測/秒。3Bでは通常版の12.21予測/秒から25.5%速くなり、計972予測で上位2件のIDと得点ビット、出力が一致した。

[NUCで同じ関数を生成した比較](experiments/2026-12-27-nuc-coder-balance.md)では、`pi-avx2-mp --code --reuse` で1.5Bは22.25予測/秒、0.5Bは48.50予測/秒だった。正解は開発12問で6対5、別の8問では1対0にとどまった。1.5Bでも誤りは多い。倍率をBF16にした1.5Bは約10%小さくなり、生成は21.92予測/秒だった。

[1.5Bの高速版の使い方](nuc/README.md#15bの出力を保って先読みする)。NUC11PAHi3で[別のコード生成12問を正逆2回ずつ測定](experiments/2026-12-27-nuc-15-exact.md)すると、同じQW41で継続生成が22.35から**28.90予測/秒**に向上した。1,570予測の上位2候補、得点ビット、出力が全て一致し、入力処理を含む合計時間は19.0%短縮した。

NUC11PAHi3の実機で**0.5B**について、[Piの手法を移したSSE2版](experiments/2026-12-27-nuc-trio.md)と[AVX2版](experiments/2026-12-27-nuc-avx2.md)を同じEFIで比較した。QW41、同じ12問、最大256予測、入力再利用なし。全2,783予測の上位2候補と点数が両方式で一致した。CPUのみを使い、BIOSの設定は変更していない。

| 計算方法 | 継続予測/秒 | 入力込み予測/秒 | 最初の予測までの中央値 |
|---|---:|---:|---:|
| `pi-trio-wide-mp`（SSE2） | 49.14 | 44.31 | 0.534秒 |
| `pi-trio-avx2-mp`（AVX2） | **56.69** | **52.70** | **0.326秒** |

以下はMacから元モデルを送り、AVX2の使用を指定する例。モデルがRAMにあれば `--model build/qwen/boot/model.sfm` を外して再接続できる。起動後は `/stats` と `/avx` で直近の質問の実行状況を確認できる。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --model build/qwen/boot/model.sfm \
  --kernel pi-trio-avx2-mp --reuse --timing --length 256
```

継続速度は最初の予測以降を計時し、EOSも1予測に含める。[LAN初版](experiments/2026-12-27-nuc-lan.md)と[Pi由来の積和への変更](experiments/2026-12-27-nuc-pi-speed.md)では丸め方によって出力が変わった。倍率をBF16に丸めたQW4Bは原版より9.99%小さく、AVX2では57.49予測/秒。圧縮により12問中4問で生成が変わった。

## Qwen2.5-Coder 0.5B Instruct を4bitで使う

複数の調査でPiを共有する場合は[Macの実機計測キュー](MEASUREMENT_QUEUE.md)を使える。Macで `./build/pillm queue worker` を1つ起動し、各調査は `./build/pillm queue run JOB.json` で順番を待つ。RAM更新、質問、冷却、終了確認までを1件として扱う。[実機での確認記録](experiments/2026-12-27-measurement-queue.md)。

[ビルドと使い方](ja/sarashina/QWEN.md)・[量子化と移植の記録](experiments/2026-12-24-qwen-coder-zero.md)。開発用SDのある初代Zero W向け。USBでRAMに転送し、Pi側でトークン分割、24層の推論、出力の復号を行う。電源を切るとSD版に戻る。

```sh
make qwen-fetch
make qwen-zero
./build/pillm dev chat --qwen --ram --keep-open --reuse --length 128
```

標準の高速版は[実機での3問×3回の比較](experiments/2026-12-25-qwen-5tps.md)で、最初のトークンが出た後の生成が2.56から6.40トークン/秒になった。入力を含む応答全体は4.05トークン/秒。長い文脈では速度が落ちる。

Macに変換済みの重みと実行ファイルがある場合は、最後の1行だけで使える。標準はgreedy。`--sample` で毎回異なるシードを使い、`--sample=42` のようにシードを固定することもできる。

[10トークン/秒を試した実験版](ja/sarashina/QWEN.md#10トークン秒を目指した実験版) では、入力に合わせて出力候補を探し、先読みを本体で検査する。別の未使用4問を各3回測ると、同じQW41で標準版6.38、`qwen-trio` は11.01トークン/秒。入力込みでは3.93、5.36トークン/秒だった。候補を絞るため常に全語彙と一致する保証はない。標準版と別のビルドで、SDには書き込まない。[条件別の実測と限界](experiments/2026-12-25-qwen-10tps.md)。

[FMatrixを参考にした次の実験](experiments/2026-12-25-qwen-15tps.md) では、開発用の同じ5問で `qwen-trio` が11.11、[重みの読み出しを変えた版](ja/sarashina/QWEN.md#ffnと重みの読み出しを変えた実験版) が12.03トークン/秒。生成した268個のIDは一致した。入力込みは6.08→6.34。この時点では未使用4問の確認を保留した。

[同じQwenでFFNを組み直した実験](experiments/2026-12-25-qwen-ffn-redesign.md)では、未使用の4問を順序を変えて各3回測定。継続生成は従来の `read2` が12.017、[`qwen-trio-ffn-span`](ja/sarashina/QWEN.md#ffnを1536行ずつ処理する版) が12.493トークン/秒（+3.96%）。入力込みは5.44→5.53。生成した576個の1位・2位のIDと両点数が一致した。目標の15には届いていない。[比較表と再現手順](experiments/2026-12-25-qwen-ffn-redesign/README.md)。

[先読みを残した反復ペナルティ](ja/sarashina/QWEN.md#先読み付きの反復ペナルティ)を試すには、`make qwen-trio-penalty` の後に `./build/pillm dev chat --qwen --ram --keep-open --length 256 --repeat-penalty=1.20 --repeat-ngram=4`。出力済みの4個の並びがもう一度完成するときに減点する。起動後は `--ram` を外し、補正のオプションを省くと元の動作に戻る。[実機での比較](experiments/2026-12-25-qwen-trio-penalty.md)と[ログの再集計](experiments/2026-12-25-qwen-trio-penalty/README.md)。

[Qwenの4bit重みを分けた実験](experiments/2026-12-26-qwen-residual.md)では、Macで全169行列を調べて26通りの可逆圧縮を比較した。3bitの基本値に収まる係数は75.01%あったが、128個中16個以下の補正で済んだ区間は1.40%だった。保存量が最も小さかったのは、−8と＋7の位置を先に記録し、残りの14値をまとめた方式で、309.01 MBから276.45 MBになった。Piで使うときは元の4bit版に展開する。[層別の表と再現手順](experiments/2026-12-26-qwen-residual/README.md)。

[同じ4bitの重みでQwenの生成を速くした版](ja/sarashina/QWEN.md#計算結果を保って生成を速くする実験版)では、Pi Zero Wの継続生成が反復補正ありで **11.86→12.91トークン/秒**、なしで **12.55→13.66トークン/秒** になった。未使用の12問を4巡し、同じ補正設定で旧版と出力・上位2候補の点数が一致した。目標の平均15には届いていない。[実測と再集計の手順](experiments/2026-12-26-qwen-15tps-plan/README.md)。

USB開発版を起動したPiのRAMに読み込む例。電源を切るとSDの内容に戻る。

```sh
make build/pillm qwen-trio-tuned
./build/pillm dev chat --qwen-tuned --ram --keep-open --length 256 --repeat-penalty=1.20 --repeat-ngram=4
```

## Sarashina2.2 0.5B を Pi Zero W と QEMU で試す

[290 MB版の準備と使い方](ja/sarashina/README.md)・[USB版の記録](experiments/2026-12-22-sarashina-usb.md)・[QEMUでの照合記録](experiments/2026-12-22-sarashina-zero.md)。ARMv6向けのベアメタルRustで日本語の入力から生成までを行う。USB版の `make sarashina-usb` ではPiがSDから重みを読む。質問はMacから `build/pillm usb --length 6 '日本の首都はどこですか。'` で送る。3問の計測は `build/pillm usb --sara-bench`。初期のQEMU版は `make sarashina-zero-check` でMacとの出力を比較できる。

同じ重みで[復号とGPU積和の時間を個別に測る実験](experiments/2026-12-22-sarashina-qpu.md)には `make cli sarashina-qpu` を使う。比較版で起動後、`./build/pillm usb --sara-compare` が復号・GPU検査と日本語3問×6条件を順に実行する。USBが認識されない場合の単体測定には専用の `make sarashina-qpu-sd` と事前に用意した結果ファイルが必要。どちらもモデルをUSB経由で転送しない。

[SDを挿したまま開発する手順](ja/sarashina/DEVELOPMENT.md)。開発用のSDから起動して、Pi Zero WのUSBデータ端子をMacにつなぐ。Macでは以下を実行する。

```sh
make sarashina-dev-chat
```

Macだけで試すときは `make sarashina-dev-sim` でビルドしてQEMUの対話を始める。ビルドだけなら `make cli sarashina-dev`。ビルド済みなら、次のように操作できる。

| やりたいこと | コマンド |
|---|---|
| MacのQEMUで質問を繰り返す | `./build/pillm dev sim --prepack --reuse --length 6` |
| QEMUでARMによる重みの変換から試す | `./build/pillm dev sim --length 6 '日本の首都はどこですか。'` |
| PiのRAMを更新し、接続を保って質問を繰り返す | `./build/pillm dev chat --keep-open --ram --reuse --length 24` |
| 2,048トークン版を別にビルドする | `make cli sarashina-dev-kv2048` |
| MacのQEMUで[K8V7のAttention高速化版](experiments/2026-12-24-sarashina-attention-next.md)を試す | `make cli sarashina-dev-kv-fast` の後に `./build/pillm dev sim --kv-fast --prepack --reuse --length 6` |
| Pi Zero W向け短ベクトル版をRAMに入れて使う | `make cli sarashina-dev-kv-fast` の後に `./build/pillm dev chat --kv-fast --ram --keep-open --reuse --length 64` |
| 同じ290 MBの重みで通常の2,048トークン版をPiのRAMに入れて使う | `./build/pillm dev chat --kv2048 --ram --keep-open --length 256` |
| 更新して1問だけ送る | `./build/pillm dev ask --ram --length 6 '日本の首都はどこですか。'` |
| 送信量だけを確認する | `make sarashina-dev-plan` |
| ビルドしてRAMに反映する | `make sarashina-dev-run` |

`--kv-fast` は、PiではARM1176の短ベクトル命令とQPUを使う版、MacのQEMUではスカラー版を選ぶ。どちらもK8V7で入力と生成を合わせて最大2,048トークン。CPU経路Fでは[配置済みの4ビット重みを直接積和する](experiments/2026-12-24-sarashina-q4-cpu.md)。USBに送るのは変更のあった起動イメージのデータだけで、290 MBのモデルはPi上のものを使う。

`あなた >` が出たら質問を1行入力する。各行は独立した質問で、`--reuse` は直前の入力と共通する冒頭の計算を再利用する。対話中に別のターミナルで `make sarashina-dev`（2,048トークン版は `make sarashina-dev-kv2048`、高速化版は `make sarashina-dev-kv-fast`）を実行し、対話に戻って `/plan` で内容を確認してから `/reload` で切り替える。`/status` で状態確認、`/quit` で終了できる。

[2,048トークン版の手順](ja/sarashina/DEVELOPMENT.md#2048トークン版)と[実機の測定記録](experiments/2026-12-24-sarashina-kv2048-ram.md)。上限には質問、制御用3トークン、指定した生成上限を含む。

Piは同じ重みを再送せず、対応する別のSFM2は[差分転送](experiments/2026-12-23-usb-delta.md)も選べる。実行中の版でそのまま質問するなら `--ram` を外す。K8V7の通常版と高速化版には、どちらも `--kv2048` だけで接続できる。完全に電源を切ると次回はSDの原本から起動する。QEMUはCPU推論用で、`--prepack` は[起動時の重みの配置をMacで行う](experiments/2026-12-23-sarashina-sim-boot.md)。GPUや物理USBの動作は実機で確認する。

MacでXcodeのライセンス確認により `make` が起動しない場合は、インストール済みのCommand Line Toolsを `DEVELOPER_DIR=/Library/Developer/CommandLineTools make sarashina-dev-chat` のように指定できる。

## 日本語 WhiteMatter 45M 版

[チャネル統合版の使い方、精度と速度の比較](ja/merged/README.md)。`make test-merged` で `build/merged/kernel.img` を作成し、起動後は `build/pillm usb --ping` で `ja-wm45 stats-v1` を確認できる。

## 日本語 WhiteMatter 100M 版

[青空文庫版の使い方、教材と再学習手順](ja/hundred/README.md)。`make test-hundred` で `build/hundred/kernel.img` を作成して検証する。起動後は `build/pillm usb --ping` で `ja-wm100 stats-v1` を確認し、`build/pillm usb "吾輩は猫である。"` で続きを生成できる。

### 4ビットの重みを展開せずに計算する

100MのINT8から量子化し、似た行の積を共有する。`Q4-row` は4ビット化した後の値を保持する。モデル単体は20,661,196バイト。`W50-fm` はFFNの半分をゼロにした別の比較条件。変換・照合・Mac上での生成にはGoとclangを使い、Pi用の起動テストにはLLVMとQEMUも必要。

```sh
make wm4-tools
tool=build/hundred-compression/wmcompress
"$tool" pack Q4-row
"$tool" sample Q4-row 'ある日、黒猫は'
make test-wm4
"$tool" check-boot Q4-row
```

単体版は `build/hundred-compression/Q4-row/hundred/kernel.img`。USBの入力方法は従来の100Mと共通。次のコマンドでは比較用に4方式をまとめる。どのビルドコマンドも実物のSDには書き込まない。

```sh
"$tool" pack W50-fm
make test-wm4-compare
```

比較版 `build/hundred-compression/compare/hundred/kernel.img` は通常入力にQ4-rowを使う。`build/pillm usb --ping` に `wm4-v1` が含まれるときだけ `build/pillm usb --wm4-bench` で4入力×4方式の計測を行える。USBを使わない一度限りの計測には別の `make test-wm4-offline` を使う。手順とファイルの扱いは[実機の記録](experiments/2026-12-22-hundred-pi.md)を参照。

[量子化と枝刈りの20条件](experiments/2026-12-22-hundred-compression.md)・[FMatrixと群単位の差分](experiments/2026-12-22-hundred-fmatrix.md)・[行単位の差分](experiments/2026-12-22-hundred-rowpatch.md)

## 日本語 WhiteMatter 10M 版

```sh
build/pillm usb --ping
build/pillm usb "北海道に住むプログラマーは"
build/pillm usb "ある日、黒猫は"
build/pillm usb --replay
```

応答末尾が `ja-wm10 stats-v1` なら約1,000万パラメータの版。使える文字は791種類で、書き出しは最大80トークン。
[学習・計測・使い方](ja/ten/README.md)を参照。起動ファイルは `build/ten/kernel.img`。

## 従来の日本語版を使う

日本語版の SD で起動し、Pi Zero W の USB データ端子を Mac に接続する。
このディレクトリで実行する。

```sh
build/pillm usb --ping
build/pillm usb "ある日、小さなロボットは"
build/pillm usb "むかしむかし、あるところに、"
build/pillm usb --replay
```

`--ping` の末尾で起動中のモデルを確認できる。

| 応答末尾 | 使える文字 | KVキャッシュ | イメージ |
|---|---:|---:|---|
| `ja-wm` | [565文字](ja/wm/vocab.txt) | 112 KiB | `build/wm/kernel.img` |
| `ja-1M` | [244文字](ja/vocab.txt) | 280 KiB | `build/ja/kernel.img` |

WhiteMatter 版では、例えば次の書き出しが使える。

```sh
build/pillm usb "ある日、黒猫は"
build/pillm usb "宇宙飛行士は"
build/pillm usb "東京に住む猫は"
```

書き出しは最大80文字。
引数なしで昔話を生成する。プロンプトを含めて最大112ステップ。会話履歴は持たない。
同じ文章を再表示するには --replay を使う。Mac では文字から ID への変換のみを行う。

`make test-wm` で [WhiteMatter 版](ja/wm/README.md)、`make test-ja` で従来の日本語版を再ビルドし、起動、入力、生成をテストする。
英語版は `build/boot/kernel.img`。共通の起動ファイルは同じ。
空のカードを用意する場合は下記の英語版の手順で準備し、カード上の kernel.img を日本語版で置き換える。
[学習・実機結果・WhiteMatter の比較](ja/README.md)も参照。

## 英語版を実機で試す

1. 空の FAT32 (MBR) microSD のルートに build/boot/ の**中身**をすべてコピーする。
   既存の起動カードは上書きしない。kernel.img はディスク全体のイメージではない。
2. Pi にカードを挿し、基板の USB 端子（PWR IN の隣）と Mac をデータ通信対応のケーブルで接続する。
3. macOS に Pi-LLM (USB CDC ACM) が現れたら、このディレクトリで以下を実行する。

```sh
build/pillm usb --ping
build/pillm usb "A little robot lived in Tokyo"
build/pillm usb --replay
build/pillm usb
```

英語の書き出しを引用符で囲むと、Pi がその続きを生成する。書き出しを変えるたびに再ビルドする必要はない。
入力は表示可能な ASCII 文字で最大 127 トークン。ハイフンで始まる場合は `build/pillm usb -- "- Hello!"` とする。
Mac 側で build/tok512.bin を使って入力をトークンに変換する。推論はすべて Pi 側で行う。
各リクエストは独立しており、会話履歴は引き継がない。

--ping は通信確認用でプロンプト対応版は Pi-LLM ready prompt-v1 が返る。--replay は直近の生成結果を再表示し、引数なしでは新しい生成を開始する。
自動検出できなければ `ls /dev/cu.usbmodem*` で接続前後の差分を調べ、
`build/pillm usb --port /dev/cu.usbmodemXXXX` と指定する。
シリアル端末からは半角の ? で再表示、r で再生成。改行は不要。
試作用の VID/PID (CAFE/4011) と固定シリアル番号 PILLM1 を使用する。複数台の同時接続は想定していない。
従来版は初代 Zero W の実機で SD 起動と Mac からの USB 通信を確認済み。
--ping で Pi-LLM ready が返り、--replay と再生成の両方で [done] まで受信した。
再生成は実測例で約27秒（Mac 側の起動・通信時間を含む）。USB の応答がなければ以下の UART でも確認できる。

### GPIO での確認

1. 電源を切った状態で Pi の物理ピン8 (GPIO14/TXD) を 3.3 V USB-UART の RX に、
   物理ピン6を GND につなぐ。変換器の電源線と TX は接続しない。
2. PC 側で 115200 bps、8N1、フロー制御なしで端末を開き、カードを挿した Pi に USB 給電する。
   pi-llm / stories260K に続いて英文が流れ、[done] で停止ループに入る。

電源投入時は固定シードで、再生成のたびに乱数列を進める。電源投入時と引数なしの場合の書き出しはビルド時に指定する。
英語の物語向けで、対話入力には未対応。終了トークンまたはプロンプト込み512ステップで止まる。
QEMU の raspi0 ではファームウェアを省略して直接起動する。GPIO UART の配線と通信速度は実機未検証。

## 再ビルドとテスト

GNU Make、Go 1.25 以上、curl、shasum、ARM 対応の LLVM clang、ld.lld、llvm-objcopy を使う。
テストには qemu-system-arm も必要。macOS では Homebrew の LLVM を PATH の先頭に置く。
ld.lld が PATH にない場合は make LD_LLD=/path/to/ld.lld で指定できる。

```sh
make test
make test-prompt
make run PROMPT="One day a little dog"
make
```

make test は既定の書き出しで生成した最初の一文と終了マーカーを確認する。
make test-go は macOS の疑似端末で送受信を確認する。make test-prompt は QEMU で入力解析と続きを生成する処理を確認する。
make run は Ctrl+C で終了。make は既定のイメージを作り直す。
初回はモデル、語彙、[公式起動ファイル](https://github.com/raspberrypi/firmware/tree/master/boot)
を取得して SHA256SUMS と照合する。配布元の更新で不一致が起きたらファイルの版を確認する。

## Macでの4Kモデルの関係学習

[3〜6人の複数回交換実験](ja/multi/README.md) ・ [正解率と全件検査](ja/multi/summary.md) ・ [モデルの重み](ja/multi/weights.zip)。クローン後に `ja/multi/index.html` をブラウザで開くと、交換の追加と質問相手の変更ができる。

[2人の箱交換](ja/relations/README.md)と[人物の同一性](ja/identity/README.md)を通常のTransformerとWhiteMatterで比較した。[集計表](ja/identity/summary.md)と[選抜した重み](ja/identity/selected.zip)を同梱。比較画面はクローン後に `ja/identity/index.html` をブラウザで開く。
