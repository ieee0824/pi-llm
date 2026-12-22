# Pi Zero W 向け Sarashina2.2 0.5B

学習済み Instruct v0.1 の層別4bit量子化版 `iso-direct-vocab` をPi Zero Wで動かす。[従来のCPU版](../../experiments/2026-12-22-sarashina-usb.md)と[CPU・GPU比較版](../../experiments/2026-12-22-sarashina-qpu.md)は同じ290,107,570バイトの重みを使う。[最初のQEMU版の照合ログ](../../experiments/2026-12-22-sarashina-zero.md)も参照。

[USBからRAMのファームウェアとモデルを更新する](DEVELOPMENT.md)。SDの原本を残したまま、対応する別の量子化モデルと推論コードを試せる。開発用のSDが入っている場合は `make sarashina-dev-chat` でビルドとRAM更新の後に1行ずつ質問できる。ビルド済みの場合は `./build/pillm dev chat --keep-open --ram`。Macだけでビルドから試す場合は `make sarashina-dev-sim`、ビルド済みなら `./build/pillm dev sim --prepack --reuse --length 6`。`--prepack` を外すと起動時の重みの並べ替えも仮想ARMで実行する。どちらも対話中に `/status`、`/plan`、`/reload` が使える。同じRAM版が動作中なら再起動を省く。質問の末尾だけを変えて試すときは `./build/pillm dev chat --keep-open --ram --reuse` を使うと、直前の入力の先頭からトークンが一致する部分を再計算せずに済む。毎回、質問は全文を入力する。

## 290 MBにした方法

元はSB Intuitionsの [Sarashina2.2-0.5B-Instruct-v0.1](https://huggingface.co/sbintuitions/sarashina2.2-0.5b-instruct-v0.1)。Transformer本体の約5.31億に、入力と出力の語彙表を加えると[793,048,320パラメータ](../../experiments/2026-12-22-sarashina-fmatrix.md)。層数・語彙・パラメータ数を変えず、再学習もしていない。

1. 行列の重みをBF16から、倍率と−7〜7の整数で表す4ビット量子化に変えた。正規化の係数はBF16のまま。ここで丸め誤差が生じる。
2. 同じ倍率を使う範囲を、行列ごと、語彙表では4,096行ごとに選んだ。元の出力確率が変わりやすい部分に細かく倍率を割り当てる。[使った設定](../../experiments/2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.json)は最小32個、−1はタイル内の1行。
3. 整数コードと倍率の元になる最大値の上下バイトを別々にrANSで可逆圧縮する。モデルファイルは1,586,121,792 Bから290,107,570 Bになった。従来版は圧縮したままRAMに読み込み、演算に使うタイルだけ順次復号する。開発版はメモリに収まる場合、起動後に[GPU用の4ビット配置](../../experiments/2026-12-23-sarashina-q4-gpu.md)をRAMに一度だけ作る。SD上の形式と重みの値は変わらない。

[Macでの別評価100問](../../experiments/2026-12-22-sarashina-mixed.md#確認結果)では、参照文の続きを1トークンずつ当てる正解率がBF16で51.83%、倍率を一律512個で共有すると47.79%、今回の配分では51.35%だった。元モデルと同じ第一候補を選んだ割合は73.20%。PiでのCPU・GPU比較は、同じ量子化モデルでの計算方法の違いを調べている。

## SD起動・USB版

Macから使う場合はリポジトリのルートで次のように実行する。Pi Zero WはPWR INの隣のUSBデータ端子から接続する。

```sh
make cli
./build/pillm usb --ping
./build/pillm usb --length 6 '日本の首都はどこですか。'
./build/pillm usb --sara-bench
```

- 起動後はSD上の `MODEL.SFM` をPiが読み込む。USBにはモデルを送信しない。`--ping` で `sara-v1 loading` に続く16進数が読込済みバイト数。`checking` のあと `sara-v1 ready 96b9bf49` になる。プロンプト送信とベンチは読み込みの完了を待つ。
- 質問ごとに文脈を初期化する。`--length` は生成するトークン数の上限で、既定は6。入力と制御用トークンも合わせて1024まで。先頭が `--` の質問は `./build/pillm usb -- '質問'` で渡す。
- 通常の質問では、先に入力のトークン数と6層ごとの進捗が出る。続いて生成数と累積秒数が表示され、生成が終わると本文が出る。首都の例では、最初のトークンに約97秒、6個目まで約4分34秒かかった。起動時は別にSD読み込みと検査に約68秒かかる。
- 推論はCPUで行う。New-42の `--qpu`、`--cpu`、`--load-model` はこのファームウェアでは使わない。推論中に別の端末から同じUSBポートに接続しない。
- `--sara-bench` は3問を最大6トークンずつ生成する。Pi上で測った最初のトークンまでの時間、続くトークンの速度、最後のトークンまでの時間と、Mac側の往復時間を記録する。起動時の読込・CRC検査は推論時間に含めない。
- USB版のファイルは `make sarashina-usb` で `build/sarashina/usb/boot/` に生成する。実機用のSDは今回のFAT32カードと同じ構成を使う。先頭パーティションがLBA 2048、512 B/セクタ、16セクタ/クラスタ、FATが2面のSDHC。Piのカード処理は読み取り専用。ホストが作るファイル名 `model.sfm` はカード上の8.3形式で `MODEL.SFM` として配置する。USB版では `initramfs` の指定を使わない。
- `make test-sarashina-usb` は作業用の仮想SDを作り、同じUSB版カーネルでFAT32の読み出しと推論を試す。QEMUではPL011経由で同じコマンドを送るため、USBの列挙は実機で確認する。ビルドと仮想SD試験は物理SDに触れない。

## CPUとVideoCore IVを比較する

`make cli sarashina-qpu` でMac用CLIと実機用の `build/sarashina/qpu/boot/` を作る。上のUSB版をインストール済みで重みと設定が同一なら、SD上で差し替えるのは `kernel.img` だけ。通常の質問では従来のCPU経路を使う。

```sh
# 起動ごとに高速復号とGPUの数値を検査
./build/pillm usb --sara-audit
./build/pillm usb --sara-check

# 条件を選んで1回だけ実行
./build/pillm usb --sara-mode E --length 6 '日本の首都はどこですか。'

# 2種類の検査と、日本語3問 × 6条件を順に実行
./build/pillm usb --sara-compare
```

| モード | CPUによる重み復号 | 積和 |
|---|---|---|
| A | 従来 | CPU |
| B | 従来 | GPU完了を待ってから次を復号 |
| C | 従来 | GPU実行中に次を復号 |
| D | 4個ずつ復号 | CPU |
| E | 4個ずつ復号 | GPU実行中に次を復号 |
| F | 4個ずつ復号 | CPUで8要素ずつ積和 |

`--sara-audit` は復号した全339タイルのCRCを調べる。`--sara-check` は実重みと合成入力でGPUとCPUの結果を比べる。B、C、Eには同じ起動中のGPU検査合格が必要。失敗はエラーとして返す。比較中は1つの端末だけで接続する。

[Pi Zero Wでの計測](../../experiments/2026-12-22-sarashina-qpu.md#実機の結果)では、3問を各方式で1回ずつ、6トークンずつ生成した。最速のEは初回平均37.70秒、2〜6個目の平均20.01秒/個（A比1.69倍）。通常復号のまま積和をGPUに移すと33.89→24.53秒/個、復号と重ねると23.53秒/個。Eでも重みの復号に18.12秒/個を使う。全18試行でMac版と生成IDが一致した。モデル読込と検査の時間は除外した。

保管した実機ログを使い、[36行の計測表](../../experiments/2026-12-22-sarashina-qpu/summary.csv)と[照合結果](../../experiments/2026-12-22-sarashina-qpu/validation.log)を再現できる。リポジトリのルートで `go test -count=1 ./experiments/2026-12-22-sarashina-qpu -run '^TestRecordedRun$'` を実行する。モデル本体と実機は不要。

`PROFILE` の時間単位はµs。`unpack` は重みの復号で、うち入力埋め込みが `embed`。`cpu` はCPUでの線形層の積和とスケールの適用。`prep` はGPUの準備・投入、`wait` は先読みを終えた後も必要だった待ち時間、`collect` は結果の回収。GPUを投入してから完了までの区間は `gpu_lo` と `gpu_hi` の範囲、そのうち次の復号との重なりは `overlap_lo` と `overlap_hi` の範囲にある。GPUの経過時間をCPUでの処理時間に足すと重複が生じる。`STATS` の `decode_us` は2トークン目以降を生成した時間全体を指す。

`make test-sarashina-qpu` でQEMUのSD起動、CRC、CPUの出力とGPUが使えない場合の停止を確認する。VideoCore IV自体の動作と速度は実機で確認する。通常のビルドは生成済みの `gemv.inc` を使う。`gemv.qasm` を変更した場合は [vc4asm](https://github.com/maazl/vc4asm/tree/80ab48de58ca6db3c0c52fbc93b6ed3e77177297) で次のように再生成する。`VC4ASM` はビルドしたリポジトリのルート。

```sh
"$VC4ASM/vc4asm" -V -C ja/sarashina/gemv.inc "$VC4ASM/share/vc4inc/vc4.qinc" ja/sarashina/gemv.qasm
```

### USBを認識しない場合の単体測定

`make sarashina-qpu-sd` で作る `build/sarashina/qpu-sd/boot/kernel.img` は、USB設定が完了していればUSB版と同じように使える。USB未接続のときだけ、モデルを読み込んだ後でFAT32のルートにある専用ファイルを探す。この版だけが専用ファイルの空きセクタへの書き込みを行う。通常版のSDアクセスは読み取り専用。

以下のコマンドでMac上に未使用の結果ファイルを作る。既存のファイルは上書きできない。対象のSDと既存ファイルの退避を確かめてから、`SARAQPU.LOG` の名前でルートに配置する。カード全体の初期化は不要。

```sh
dir=experiments/2026-12-22-sarashina-qpu
go run "./$dir/journal" blank build/SARAQPU.LOG
```

- 1レコード8 KiB。最初の2件は全タイルCRCとGPU検査、続く18件はUSB比較と同じ順序・入力・上限。各試行が終わってから書き込み、セクタごとに読み戻す。途中再開時は既存の連続した成功分を保持し、必要な検査を再実行する。部分書き込み、失敗記録、連番の欠落があれば次の書き込みは行わない。
- 起動直後のUSB状態表示と、読み込み後の測定表示は異なる。測定中は緑LEDが1秒周期で点滅する。全件を読み戻して検証すると毎秒5回の速い連続点滅に変わる。短い3回点滅と長めの休みを繰り返す場合はエラー。完了またはエラーの点滅を15秒ほど確認してから電源を切り、SDをMacへ戻す。点灯・消灯したままの場合は完了と判断できない。
- 結果ファイルをMac上の別の場所にコピーしてから、例えば次のように読む。CRCと順序を検査し、失敗があれば記録済みの診断を表示して終了コードを非ゼロにする。SD版ではMacとの往復時間は記録しない。

```sh
go run "./$dir/journal" read build/SARAQPU-result.LOG > build/sara-pi.log
go run "./$dir" build/sara-pi.log > build/sara-phases.csv
```

`make test-sarashina-qpu-sd` は一時ディレクトリの仮想SDだけを使い、QEMUで復号とGPU初期化エラーを保存できることを確かめる。`SARA_RECORD_DAMAGED=1 make test-sarashina-qpu-sd` は空き印が壊れた場合の書き込み拒否を試す。`SARA_RECORD_RESUME=1 make test-sarashina-qpu-sd` は実機の途中記録3件を複製し、次の位置での再検査と失敗時の保存内容の保護を試す。

## 最初のQEMU版を手元のビルドで試す

リポジトリ直下で実行する。1つ目の引数は生成上限。入力と合わせて1024トークンまで。出力中の `TEXT` 行が生成文で、長さはトークン単位。途中で文が切れたら上限を増やす。MacでのQEMUの実行には時間がかかる。

```sh
./build/sarashina/zero/mix zero-run 6 '日本の首都はどこですか。'
./build/sarashina/zero/mix zero-check 6 '雪が降る季節といえば何ですか。'
```

- `zero-run` はQEMUを起動して元のUTF-8入力を送る。起動ファイルと `assets/model.addr` を読む。Mac側でモデルの推論はしない。
- `zero-check` は同じ重みとBF16のKVを使うMac版でも独立に計算し、入力と生成のID列、EOS、表示文字列を検査する。比較のためMac側ではFP32に展開し、数GBのRAMを使う。最後の `max_rss_bytes` はGoプログラムの値で、Piの使用量とは異なる。
- 引数に質問を並べると、同一のQEMUプロセスで順番に処理する。質問ごとに新しい会話を始める。貪欲法で最大値を選び、同点ならIDの小さい方を採用する。
- 空文字、改行、`▁` そのもの、4096バイトを超える入力は受け付けない。語彙に単独で存在しない文字はバイト列に分ける。生成上限でUTF-8の途中までしか出なかった場合はホストの結果欄で置換文字を表示する。

## 必要なもの

Apple Silicon Mac、Goとcgo、Accelerate、Command Line Toolsのclang、LLVMのld.lldとllvm-objcopy、QEMUのqemu-system-arm、rustupとrust-srcを使う。検証環境のツールチェーンは `nightly-2026-02-12`。標準ライブラリのうちcoreとcompiler_builtinsをARMv6向けにビルドする。ホストのGoツールは[層別量子化の実装](../../experiments/2026-12-22-sarashina-mixed/src/)と、隣の[使用版を固定したFMatrix](https://github.com/ieee0824/fmatrix/tree/b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77)を使う。場所を変える場合はmakeに `FMATRIX_DIR=...` を渡す。

```sh
rustup toolchain install nightly-2026-02-12 --profile minimal --component rust-src
export DEVELOPER_DIR=/Library/Developer/CommandLineTools
export PATH="$DEVELOPER_DIR/usr/bin:$PATH"
```

次のファイルを用意する。既に手元にある場合はダウンロード・再量子化を省略できる。

- [原モデル](https://huggingface.co/sbintuitions/sarashina2.2-0.5b-instruct-v0.1/tree/e4b9aacc3f644893d0179847946ef6c58d868f29)の `config.json`、`tokenizer.model`、`LICENSE` を `build/sarashina/0.5b/` へ。[照合用ハッシュ](../../experiments/2026-12-22-sarashina-fmatrix/0.5b/SHA256SUMS)。
- `build/sarashina/mixed/iso-direct-vocab.sfm`、290,107,570 B、SHA-256 `a90703bfdb67aa5abd88c9e0cab3beb405bcbc897110a9ba4580aa2d4fdc9306`。配分は[保存済みのJSON](../../experiments/2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.json)。

重みを作り直す際は[層別量子化の手順](../../experiments/2026-12-22-sarashina-mixed/README.md)の `inputs`、`prepare` まで実行し、次のように配分を指定する。変換用の各グループ幅のSFM1と元の重みは再作成のときだけ必要。

```sh
d=experiments/2026-12-22-sarashina-mixed
b=build/sarashina/mixed
mkdir -p "$b/plans"
cp "$d/results/plans/iso-direct-vocab.json" "$b/plans/"
"$b/mix" write iso-direct-vocab
```

## ビルドと検査

```sh
make sarashina-zero-kernel
make sarashina-zero-test
make sarashina-zero-check
make sarashina-zero-run SZ_LIMIT=6 SZ_PROMPT='日本の首都はどこですか。'
```

`zero-pack` は元データと辞書のハッシュを確認し、SFM2の各タイルの位置と形状、復号データのCRC、分割辞書とRoPEの表を生成する。プロンプトや生成結果はカーネルに含めない。ゲストも起動時にモデルのヘッダとCRC32を検査する。CRCは読み込みミスやビット化けの検出用。検査用のターゲットではモデル未配置と破損、シリアル入力の拒否と復帰、トークン分割、全タイルの復号を調べる。

### QEMUを直接起動する

```sh
b=build/sarashina/zero/boot
qemu-system-arm -M raspi0 -display none -serial mon:stdio \
  -bios "$b/kernel.img" \
  -device "loader,file=$b/model.sfm,addr=0x05000000,force-raw=on"
```

`READY` の後、例えば `6 日本の首都はどこですか。` を改行付きで送る。改行はLF、CR、CRLFのいずれか。入力をエコーしない。先頭の整数を0にするとトークン化だけを行う。`!` の1行で全タイルを検査する。次の入力は再び `READY` を受けてから送る。終了はCtrl+Aを押してからX。

### 従来のUART専用版の起動設定

`make sarashina-zero` は `build/sarashina/zero/boot/` に起動ファイル一式を作る。手元にPiの起動ファームウェアがない場合は既存の `make check` で取得できる。SDへの書き込みは行わない。

QEMUでは `-bios` と `loader` がメモリに直接配置する。UART専用版の `config.txt` は `initramfs model.sfm 0x05000000` で同じ配置を指定している。Piの起動ファームウェアがこのサイズのファイルを読み込めるかは未検証。シリアルはGPIO14/15、PL011、115200 8N1。このUART専用版で `pillm usb` は使えない。MacからUSBで質問を送るには、冒頭の `make sarashina-usb` を使う。
