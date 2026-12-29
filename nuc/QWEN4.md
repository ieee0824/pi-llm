# NUCのUEFIでQwen4-35B-A3Bのテキストを生成する

この実験は [Qwen4-35B-A3B](https://huggingface.co/Qwen/Qwen4-35B-A3B) の [Q4_K_M の3分割](https://huggingface.co/ggml-org/Qwen4-35B-A3B-GGUF/tree/3491e7cd686ae33d406931faf76db98fc6cb9c06) に限定する。Macがトークン化と表示を担当する。実機ではNUCのCPUが全40層を評価し、各層で選ばれた8つの専門家と共有1つを通して、全語彙の中から貪欲に選ぶ。GPU、画像、音声、MTP、外部APIは使わない。文脈は入力と出力を合わせて最大2,048位置を実際に評価する構成で、疎な注意の選択予算内に過去の全位置が収まる。

## モデルが実機のRAMにある場合

Macのターミナルでプロジェクトのルートから実行する。

```sh
./nuc/NUC-Qwen4.command --status
./nuc/NUC-Qwen4.command
./nuc/NUC-Qwen4.command --limit 32 '日本語で短い挨拶をしてください。'
./nuc/NUC-Qwen4.command --threads 4 --limit 32 'Return the Python code for twice(n).'
./nuc/NUC-Qwen4.command --no-prefix --prefill off --limit 32 'Return the Python code for twice(n).'
./nuc/NUC-Qwen4.command --baseline --limit 8 '1+1は？数字だけで答えてください。'
```

`--status` はCPU設定、転送済み断片数、重みサイズ、UEFIの通常空きメモリを表示する。SMP 2では8行単位の重みの追加配置も調べ、確保済みで現在の方式から使っていない場合には「待機中」と表示する。SMP 2版での通常の質問は4スレッドを選ぶ。`--threads 1`、`--threads 2`、`--threads 4` で高速版の分担数を指定し、`--baseline` で元の1本に戻す。1本は起動CPUのみ、2本は異なる物理コアに1本ずつ、4本は起動CPUと3本の補助CPUが計算する。補助CPUを使うのは推論中だけ。旧EFIでは無指定で現在の方式を使い、2本や4本を明示すると非対応を通知する。

4本の対応版では、システム文とユーザー発話を始める記号までの固定16 IDを再利用できる。質問本文は保存対象にせず、前回の会話も次の入力に連結しない。初めての一致時に63.72 MiBのスナップショットを作る。以後、固定ID列・計算方式・入力のまとめ方が同じで、先頭に続く入力がある場合に復元する。`--no-prefix` は毎回計算する指定で、保存済みの領域は解放しない。`--status` では保存量と直前に再利用した個数を確認できる。

4スレッドの最新版では `pair4` が既定。未対応の旧版ではこれまでの単位置に戻る。`--prefill off` は入力を1位置ずつ進める。`order2`、`order4` は層単位で処理順を変更し、`reuse2`、`reuse4` はさらに同じ重みのタイルを再利用する。`pair2`、`pair4` は2位置の積和で重みの読出しも共用する。これらは既に分かっている入力だけをまとめる。生成中の未知の答えを先読みする処理は含まない。最初の予測を出す位置と後の生成は1位置ずつ計算する。方式を切り替えて固定16 IDの記録と合わなくなった場合、自動的に全入力を計算する。

記録を作り直したいときは `./nuc/NUC-Qwen4.command --clear-prefix` を単独で実行すると、共通16 IDの保存領域だけを解放できる。モデルと重みの追加配置は残り、次の対応する質問で新しい記録を作る。

対話時は1行ごとに質問固有の履歴を初期化する。`/detach` で対話を終えても重みはRAMに残る。既定は64予測、上限128。入力ID数＋最大予測数−1を2,048以内にする。思考出力を無効にする。モデルが出したコードを自動で実行しない。接続先はMacの有線ポート `10.0.2.100:24041` と直結のNUC `10.0.2.15`。同じポートのクライアントを複数起動しない。

## 実機で得た値

### 4スレッドと同一方式の比較

[NUC11PAHi3の測定記録](../experiments/2026-12-29-nuc-qwen4-smp.md)。同一のQ4_K_Mで、40トークンの入力に対してPython関数を16トークン分表示し、次の終了予測を待つ。各4回の中央値。固定16 IDの復元も入力のまとめ処理も使わない。

| CPU方式 | 最初の予測まで | 継続表示 | 継続の予測 | 終了まで |
|---|---:|---:|---:|---:|
| 旧1本 | 27.97秒 | 1.23 tok/s | 1.31予測/s | 40.17秒 |
| pfast 1本 | 7.47秒 | 4.44 tok/s | 4.74予測/s | 10.84秒 |
| pfast 2本 | 4.97秒 | 6.70 tok/s | 7.15予測/s | 7.25秒 |
| pfast 4本 | 4.06秒 | 8.08 tok/s | 8.62予測/s | 5.97秒 |

継続表示は初回後に表示した15個を終了予測までの時間で割る。予測速度は同じ時間で終了予測を含む16個を数える。旧版からの6.57倍にはカーネルと重み配置の変更も含む。同じ高速版で1本から4本にすると1.82倍。追加の配置には415行列、2.408 GiBを使い、配置後の通常空きは30.30 GiBだった。初期の読み込み・追加配置にかかる時間は表に含めない。

[重い部分の分析](../experiments/2026-12-29-nuc-qwen4-smp/bottleneck.md)と[全条件の結果](../experiments/2026-12-29-nuc-qwen4-smp/tables.md)。別の確認用2問で、旧版と4本版は全31予測、各248,320語彙の得点をMacの固定版と照合し一致した。NUC側では各層の選択と係数も照合した。この結果だけで任意の文章の一致は保証できない。

### 同じ16トークンを繰り返し使う場合

[固定履歴の比較](../experiments/2026-12-29-nuc-qwen4-prefix.md) では、上と同じ入力の初回応答が4.05秒から2.45秒に短縮された。繰り返し使えるのは固定16 IDに続く入力があるとき。最初の保存時は4.06秒だった。別の日本語の質問は3.45秒から1.85秒、コードの質問は3.85秒から2.25秒。継続表示の速度はほぼ同じ。

| 常駐させる履歴 | 2,048位置用の領域 | 固定16位置のコピー |
|---|---:|---:|
| 全履歴注意10層のKとV | 80 MiB | 0.625 MiB |
| GDN 30層の行列と畳み込み | 62.8125 MiB | 62.8125 MiB |
| PLEの履歴 | 0.28125 MiB | 0.28125 MiB |
| 合計 | 143.09375 MiB | 63.71875 MiB |

すべてFP32。注意のK・Vは保存位置数に比例する。GDNとPLEは途中の状態を再現するため、固定16位置でも表の容量を使う。表は履歴の浮動小数点配列だけを数えた。直近の2 ID（8バイト）、照合用の情報、推論の作業領域、ページ管理は別。実際のUEFIの空きは `--status` で確認する。

### 最新版の初回応答

入力のうち、答えを予測する最後の位置を除いて、最大4位置ずつGDNの射影に同じ重みを使う。2位置の積和を同じロードから実行し、順序が必要な履歴は先頭から1つずつ更新する。[7条件の比較](../experiments/2026-12-29-nuc-qwen4-prefill.md)では、固定16 IDを使い回さないときも開発例で4.056秒から3.497秒に短縮した。

未使用の確認例で以下の結果になった。各4回の中央値。すべて同じ4本の計算。最後の列だけは初回の後の継続表示速度。

| 質問 | 1位置ずつ | 4位置ずつ | 4位置ずつ＋固定16 IDを復元 | 復元時の継続 |
|---|---:|---:|---:|---:|
| 日本語、49入力 | 4.965秒 | 4.245秒 | 2.881秒 | 7.56 tok/s |
| Python、42入力 | 4.258秒 | 3.658秒 | 2.293秒 | 8.20 tok/s |

MacとNUCで出力が一致しても、モデルの誤答は残る。実際に日本語の確認例では、どの方式でも果物の五十音順が正しくなかった。[Q8補正をまとめる案](../experiments/2026-12-29-nuc-qwen4-compute.md)は実機で遅かったため既定に含めなかった。

実際の[対話コマンド](../experiments/2026-12-29-nuc-qwen4-prefill/results/terminal.log)でも40入力の同じコード例で、単位置4.06秒、4位置の初回3.50秒、共通部分を使える2回目2.13秒。各1回、すべて16個を表示し、継続は8.09～8.10 tok/sだった。モデルと追加配置、固定履歴を含むと、起動直後からの通常空きの減少は約33.26 GiB、残りは約30.24 GiB。

[2,048位置の実機検査](../experiments/2026-12-30-nuc-qwen4-context-limit.md) では上限での1予測の全得点と、直後の短文の全予測も一致した。すでに上限まで入力したら予測できるのは1回。続けて出力させるには必要な分の入力を減らす。

[採用した4スレッド版で上限近くまで生成した結果](../experiments/2026-12-30-nuc-qwen4-decode.md)。同じPythonの質問に対し、長い方は入力の一部を繰り返した。両方とも共通16位置を復元し、同じ16個を表示した。初回後の予測間隔は終了予測を含む。各4回の中央値。

| 入力 | 最初の予測まで | 継続表示 | 予測間隔 | 終了まで |
|---|---:|---:|---:|---:|
| 40 | 2.13秒 | 8.09 tok/s | 115.84 ms | 4.03秒 |
| 2,032 | 179.37秒 | 7.62 tok/s | 123.04 ms | 181.41秒 |

長い方の継続表示は5.86%低下した。入力が長い場合は、質問文を読む時間が全体の大半を占める。2,032入力なら `--limit 17` で最後の予測が上限に収まる。初回はMacからの入力送信開始から最初の予測の受信までを測った。トークン化、LANの接続待ち、重みの転送は別。

### 初期の1スレッド測定

NUC11PAHi3のCPU 1スレッドで、全重み30.638 GiBをRAMに読み込んだ。初回生成後のUEFIの通常空きは32.716 GiB。日本の首都を尋ねると24.27秒で「東京」を、Python関数の依頼では初回27.75秒、継続1.24 tok/sで16トークンを返した。継続速度には終了判定の時間を含む。いずれも1回ずつの測定で、重み転送の約31分26秒は含めていない。

[実機記録と確認条件](../experiments/2026-12-29-nuc-qwen-moe.md)の5入力、計7回で、初回の全語彙の得点、各予測の上位2件のIDと得点、生成列と終了条件がMacの参照と一致した。この初期測定では後続の全語彙を検査していない。

## モデルと検査環境

[既存の署名付きLAN起動](lanboot/README.md) を設定してあるNUC11PAHi3、64 GiB、CPUで検査する。実験時の外付けSSDは `/Volumes/Cache`。取得スクリプトはこのマウントを確認する。LANは平文。インターネットに公開せず専用のケーブルを使う。署名鍵やモデルをリポジトリに置かない。

```bash
p=experiments/2026-12-29-nuc-qwen-moe
w=build/nuc/qwen-moe
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
python3 -I -B "$p/fetch.py"
python3 -I -B "$p/layout.py" "$Q4_CACHE"
python3 -I -B "$p/catalogue.py" "$Q4_CACHE" --check nuc/src/qwen4/catalogue.rs
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
python3 -I -B "$p/test_layout.py"
python3 -I -B "$p/test_channel.py"
python3 -I -B "$p/test_report.py"
bash "$p/build-reference.sh"
bash "$p/check-rows.sh"
python3 -I -B "$p/test_vocab.py"
```

3分割の合計は32,897,838,496バイト。先頭のファイルは語彙とメタデータ。2番目のファイルには11,520,258,048バイトの語彙履歴表があり、1位置で使うのは16行、合計1,152バイト。ファイル単位のSHA-256は [layout.py](../experiments/2026-12-29-nuc-qwen-moe/layout.py) に固定している。Macの参照計算だけは CPU 版の [llama.cpp](https://github.com/ggml-org/llama.cpp/tree/e7cf044795a45a80a7882f2399a462ab7135e521) を使う。参照と検査の実行中は重みファイルを変更しない。

## ビルドと切り替え前の検査

旧1本版から4本版への変更は[署名付き切り替えとSMP検査の手順](../experiments/2026-12-29-nuc-qwen4-smp/README.md)に従う。両版がRAM用のランチャーを使っていればNUC自体の再起動を省ける。EFIの入れ替えにより元の重みはRAMから解放される。入れ替え後はモデルの再転送が必要で、計算方式や分担数の切り替えには再転送は要らない。

Mac上で実行する。Python 3.11以降、Apple Command Line Tools、CMake、指定のRustとrust-src、既存のQwen用アセットが必要。CPUの検査には[BochsとOVMF](../experiments/2026-12-28-nuc-3b-25.md)、署名付きの転送検査にはQEMU、netcat、既存のペアリングと `cryptography` を使う。アセットは3Bとの共通ビルド部分で参照する。追加の3B用予測器は使わない。

今回の実機版は[数学関数の丸めを揃える表](../experiments/2026-12-29-nuc-qwen4-rounding.md)を使う。ビルド用Macだけで生成し、同じ表をホストとEFIに組み込む。モデル、質問、生成結果を入力に使わない。下記のハッシュは今回のMacの数学関数に対応する。異なるCPUやOSで生成した表は一致しないことがある。環境変数を設定しなければ表のない近似計算が選ばれ、専門家の選択や出力が変わり得る。

```bash
r=experiments/2026-12-29-nuc-qwen4-rounding
mkdir -p "$w/rounding"
rustc +nightly-2026-02-12 --edition 2021 -O "$r/profile.rs" -o "$w/rounding/profile"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
"$w/rounding/profile" "$NUC_Q4_LIBM"
test "$(shasum -a 256 "$NUC_Q4_LIBM" | cut -d' ' -f1)" = \
  38ebeb1c5ab42c20ec9066e7c51760a6c474b0cb509c0eb80f79457d6805b9fc || exit 1
```

### 4スレッド版の検査

この段階からは [SMPの手順](../experiments/2026-12-29-nuc-qwen4-smp/README.md) に進む。そこに記載した `bochs_smp.py`、署名付き切替、実機の CPU 検査を使う。すでにRAMに同じ版とモデルがある場合は、この文書の先頭の対話手順だけで使える。

### 初期の1本版を再現する場合

次は PR #46 当時のビルドと、3B の検査アプリから初めて移行したときの記録。4スレッド版が常駐している場合、この節の再起動コマンドは使わない。

```bash
export SARA_ASSETS="$PWD/build/qwen/assets"
unset NUC_STEP_HEADS NUC_MIX_GUIDE NUC_GUIDE3 NUC_MIX_DEP2
cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
  --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
cargo +nightly-2026-02-12 build --locked --release -j1 --example qwen4-host \
  --manifest-path nuc/Cargo.toml --features qwen4 --target-dir "$w/host"
cp "$w/host/release/examples/qwen4-host" "$w/qwen4-host"
make -j1 nuc-qwen4
efi="$w/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$efi" | cut -d' ' -f1)
keys="$HOME/Library/Application Support/pi-llm/lanboot"
stage=build/nuc/igpu-restart/loader21
test "$(cat "$stage/nuc.cfg")" = 'ram tcp 10.0.2.15 10.0.2.100 24041'
python3 -I -B -u "$p/bochs_q4.py" build/nuc/25/bochs "$efi" "$w/bochs-final"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$efi" "$sha" \
  "$w/q4-final.console" "$w/q4-final.log"
```

`stage` はUSB上と同一のランチャーと `nuc.cfg` を用意したローカルの検査用ディレクトリ。検査のたびに新しい出力先を使う。実機への切り替えは両CPUの `PASS` と `Q4_VM_OK`、同じSHA-256を確認してから行う。仮想機では全体の常駐や生成を検査しない。検証するのは命令、状態復元、署名、ページの照合、破損・切断への応答、再接続、終了後のランチャー復帰。

初回の3Bからの移行では、自動USB起動を確認済みのこの機体で[署名付きコールドリセット](../experiments/2026-12-29-nuc-igpu-restart/README.md)で一度だけ切り替える。下記の2行目は最初の行が実際に `id=0 idle=1 current=0005 first=0004 next=none` を返し、同じUSBと同じ起動順で自動起動できることを確認済みの場合に限る。再起動で以前のモデルはRAMから消える。応答が途絶えたときは再起動を繰り返さず、先にランチャーまたは子EFIの状態を確認する。

```bash
./nuc/NUC-GPU.command --restart-status
./nuc/NUC-GPU.command --restart 0 --observed-boot 0005/0004 \
  --next-efi "$efi" --sha256 "$sha" --timeout 180
```

## RAM転送

[可逆圧縮実験](../experiments/2026-12-29-nuc-qwen4-lossless.md)のアーカイブは保管用。このEFIは元の3分割GGUFを使用する。圧縮版だけが手元にある場合は、先にファイルを復元して照合する。

EFIは対応する3分割を連結した順に64 MiBずつSHA-256を保持する。ファイルの境界をまたぐ場合もバイト位置は64ビット。NUCはBoot Servicesで確保したページに4 MiB単位で受け、491個の断片を順番に照合する。再接続時は同じEFIに残る確認済みの先頭部分を再利用し、確認途中の断片から送り直す。再起動すると全て消える。

```bash
python3 -I -B "$p/measure.py" status
python3 -I -B -u "$p/measure.py" transfer "$w/transfer.log"
```

転送を再開する場合は新しいログ名を指定する。全てのページの検証が終わるまで生成を受け付けない。実機は任意のGGUFを解釈せず、ヘッダを照合して作った固定のカタログで重みを参照する。

## 初期の1本版の照合を再現する

[実験記録](../experiments/2026-12-29-nuc-qwen-moe.md)で固定した開発用3入力に対して、同じGGUFを使うMacの参照、移植版のスカラー計算、実機の順で試す。各実行に新しいディレクトリを使い、同じ名前を上書きしない。途中の実行で計算エラー、転送の異常、状態復元の失敗があれば止める。

```bash
set -e
mkdir -p "$w/data"
for key in single:s1 next:n1 math:m1; do
    task=${key%:*}
    tag=${key#*:}
    python3 -I -B "$p/measure.py" measure reference "$task" "$w/data/ref-$tag"
    python3 -I -B "$p/measure.py" measure host "$task" "$w/data/rust-$tag"
    python3 -I -B "$p/measure.py" measure nuc "$task" "$w/data/nuc-$tag"
    python3 -I -B "$p/measure.py" compare "$w/data/rust-$tag" "$w/data/nuc-$tag"
    python3 -I -B "$p/measure.py" compare "$w/data/ref-$tag" "$w/data/nuc-$tag"
done
for tag in m2 m3; do
    python3 -I -B "$p/measure.py" measure nuc math "$w/data/nuc-$tag"
done
python3 -I -B "$p/report.py" --development "$w/data" "$w/transfer.log"
```

開発の照合を終えてから確認用2問を各1回。転送が複数ログに分かれた場合は時系列で全ファイルを指定する。

```bash
for task in capital twice; do
    python3 -I -B "$p/measure.py" measure reference "$task" "$w/data/ref-$task"
    python3 -I -B "$p/measure.py" measure nuc "$task" "$w/data/nuc-$task"
done
python3 -I -B "$p/report.py" "$w/data" "$w/transfer.log"
```

Macの参照で使われる丸めと積和順序を再現している。異なるライブラリや構成、すべての文章での一致は保証しない。先頭の全語彙のコサイン類似度、上位2件と得点差、生成ID列と終了を記録する。実機で繰り返すときには初回全語彙と各位置の上位2件のID・得点ビットまで照合する。対話の初回時間はトークン化とLAN接続を終え、入力列の送信を始めてから最初の予測が届くまで。継続速度は最初の表示分を除いた可視トークン数を、最初から最後の予測までの時間で割る。終端の判定時間は含み、表示が1個以下なら数値は出さない。重みの転送は初回だけに必要で、質問ごとの時間に含めない。
