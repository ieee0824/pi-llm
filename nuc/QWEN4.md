# NUCのUEFIでQwen4-35B-A3Bのテキストを生成する

この実験は [Qwen4-35B-A3B](https://huggingface.co/Qwen/Qwen4-35B-A3B) の [Q4_K_M の3分割](https://huggingface.co/ggml-org/Qwen4-35B-A3B-GGUF/tree/3491e7cd686ae33d406931faf76db98fc6cb9c06) に限定する。Macがトークン化と表示を担当する。実機の生成はNUCの起動CPUで全40層を評価し、各層で選ばれた8つの専門家と共有1つを通して、全語彙の中から貪欲に選ぶ。GPU、画像、音声、MTP、外部APIは使わない。文脈は入力と出力を合わせて最大2,048位置を実際に評価する構成で、疎な注意の選択予算内に過去の全位置が収まる。

## モデルが実機のRAMにある場合

Macのターミナルでプロジェクトのルートから実行する。

```sh
./nuc/NUC-Qwen4.command --status
./nuc/NUC-Qwen4.command
./nuc/NUC-Qwen4.command --limit 32 '日本語で短い挨拶をしてください。'
```

`--status` は転送済み断片数、重みサイズ、UEFIの通常空きメモリを表示する。対話時は1行ごとに履歴を初期化する。`/detach` で対話を終えても重みはRAMに残る。既定は64予測、上限128。入力ID数＋最大予測数−1を2,048以内にする。思考出力を無効にする。モデルが出したコードを自動で実行しない。接続先はMacの有線ポート `10.0.2.100:24041` と直結のNUC `10.0.2.15`。同じポートのクライアントを複数起動しない。

## 実機で得た値

NUC11PAHi3のCPU 1スレッドで、全重み30.638 GiBをRAMに読み込んだ。初回生成後のUEFIの通常空きは32.716 GiB。日本の首都を尋ねると24.27秒で「東京」を、Python関数の依頼では初回27.75秒、継続1.24 tok/sで16トークンを返した。継続速度には終了判定の時間を含む。いずれも1回ずつの測定で、重み転送の約31分26秒は含めていない。

[実機記録と確認条件](../experiments/2026-12-29-nuc-qwen-moe.md)の5入力、計7回で、初回の全語彙の得点、各予測の上位2件のIDと得点、生成列と終了条件がMacの参照と一致した。後続の全語彙や別の文章での一致は未検証。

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

自動USB起動を確認済みのこの機体では、[署名付きコールドリセット](../experiments/2026-12-29-nuc-igpu-restart/README.md)で一度だけ切り替える。下記の2行目は最初の行が実際に `id=0 idle=1 current=0005 first=0004 next=none` を返し、同じUSBと同じ起動順で自動起動できることを確認済みの場合に限る。再起動で以前のモデルはRAMから消える。応答が途絶えたときは再起動を繰り返さず、先にランチャーまたは子EFIの状態を確認する。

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

## 照合の再現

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
