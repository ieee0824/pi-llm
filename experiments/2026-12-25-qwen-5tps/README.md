# Qwen 0.5B を Pi Zero W で測る

[仮説、探索と判定](../2026-12-25-qwen-5tps.md)と[通常の使い方](../../ja/sarashina/QWEN.md)。以下はリポジトリのルートで bash を使用。Mac の Go・Rust・LLVM・QEMU は従来の Qwen 用のもの。USB のプロンプト選択に jq を使う。

## ログだけで再集計

```bash
z=experiments/2026-12-25-qwen-5tps
bash "$z/verify.sh"
go test -count=1 "./$z" ./experiments/2026-12-23-sarashina-q4-gpu/qpu
```

[report.go](report.go) は INPUT の全 ID、PREFIX の有無と長さ、生成数、EOS、時刻、異常フラグを確認する。各 TOKEN の時刻差から STATS の first_us、decode_us、total_us を検算し、Mac の RESULT と突き合わせる。主指標の分子は各試行から最初の 1 個を引いた個数の和、分母は decode_us の和。host-decode は Mac の受信時刻差、overall は入力処理を含めた Pi 内の予測総数 / 総時間。最初に行う USB 転送・起動と自己検査は含めない。64 個ごとの区間は最初だけ 2–64 個目とする。

- `-strict` は選択 ID、次点 ID、両 FP32 スコアのビット差があれば失敗する。指定を外すと探索中に差が出た案も比較できる。サンプリング時は「選択したものとそれ以外の最上位」の組。
- `-confirm` はさらに 3 問の巡回順序、入力の長さ、再利用なし、48 個または EOS、9 件、候補が 5 token/s 以上であることを検査する。既存の対照との全入力一致も要求する。
- [base.log](base.log) と [final.log](final.log) が確認用。`*-pair` は C と Go、`*-long` は LRU の開発用 256、[final-512.log](final-512.log) と [base-512.log](base-512.log) は同じ入力での延長。シード 42 の対照は [前回の Y1](../2026-12-24-qwen-coder-zero/pi-sample42.log)。[comparison.log](comparison.log) は検算出力。[verification.log](verification.log) はビルドと回帰テストの抜粋。

## 実機を使う場合

開発用 SD と USB 接続済みの Zero W だけを対象にする。端末の対話を終了してから実行する。下記は実機の RAM を更新する。ログの上書きを避けるため毎回別のディレクトリへ保存する。

```bash
set -euo pipefail
z=experiments/2026-12-25-qwen-5tps
a=experiments/2026-12-24-qwen-coder-zero
make qwen-fetch
make qwen-zero
export QWEN_VERIFY_MODEL="$PWD/build/qwen/boot/model.sfm"
make qwen-test
make qwen-sim-test
bash "$z/arm-check.sh"
out=$(mktemp -d "$PWD/build/qwen-test.XXXXXX")
for version in qwen-shared qwen-fast; do
    make qwen-kernel QW_FEATURES="$version"
    ./build/pillm dev run --if-changed build/qwen/boot/kernel.img
    bash "$z/bench.sh" confirm > "$out/$version.log" 2>&1
    bash "$z/bench.sh" pair > "$out/$version-pair.log" 2>&1
    ./build/pillm dev chat --qwen --keep-open --trace --length 256 \
        < "$z/long.txt" > "$out/$version-long.log" 2>&1
    ./build/pillm dev chat --qwen --keep-open --trace --length 512 \
        < "$z/long.txt" > "$out/$version-512.log" 2>&1
done
go run "$z/report.go" -confirm "$out/qwen-shared.log" "$out/qwen-fast.log"
go run "$z/report.go" -strict "$out/qwen-shared-pair.log" "$out/qwen-fast-pair.log"
go run "$z/report.go" -strict "$out/qwen-shared-long.log" "$out/qwen-fast-long.log"
{ jq -r '.[1]' "$a/prompts.json"; jq -r '.[1]' "$a/prompts.json"; } |
    ./build/pillm dev chat --qwen --keep-open --reuse --sample=42 --length 24 --trace \
        > "$out/sample.log" 2>&1
go run "$z/report.go" -strict "$out/qwen-shared-512.log" "$out/qwen-fast-512.log"
```

[arm-check.sh](arm-check.sh) は高速版のビルド直後に実行する。ビルド済みの ARM 用ライブラリから GPU 出力の検査関数を抽出し、[合成入力の検査](arm-check.rs)とリンクする。QEMU で GQA の 7 ヘッドを 16 種の長さでスカラー式と比較し、異常な値を混ぜた 192 件、正規化やゲートも検査する。実機の GPU の挙動は別途、起動後の照合と通常生成で検査する。USB と SD にはアクセスしない。

旧版の実測対照は 5612de58 の Y1、CRC e95d4d89。現行の `qwen-shared` は同じ計算を残した互換モードで、実行ファイルのハッシュは異なる。標準の `qwen-fast` は CRC d10b6253。どちらも QW41 C（CRC be34a60c）を使う。時計だけなら `QW_FEATURES=qwen-fast,qwen-clock`、V3D 計数を含める場合は `QW_FEATURES=qwen-fast,qwen-counters`。qwen-clock の p_ は入力から最初の出力まで、d_ はそれ以降の区間を表す。qwen-counters の during は QPU 動作中に試みた ARM の作業時間で、GPU の終了を実際に検出した gpu_us と重複し得る。この記録の最終比較は診断なし。

## QPU の再組み立て

標準ビルドは同梱した .inc を使う。命令列を変えるときは [vc4asm の使用版](https://github.com/maazl/vc4asm/tree/80ab48de58ca6db3c0c52fbc93b6ed3e77177297) で VC4ASM を実行ファイル、VC4INC を share/vc4inc/vc4.qinc の絶対パスに設定し、両方を export する。

```bash
j=ja/sarashina
tmp=$(mktemp -d)
for n in gemv4qwen gemv4qwenpair gemv4qwenquad; do
    "$VC4ASM" -V -C "$tmp/$n.inc" "$VC4INC" "$j/$n.qasm"
    cmp "$j/$n.inc" "$tmp/$n.inc"
done
go test -count=1 ./experiments/2026-12-23-sarashina-q4-gpu/qpu
```

## 不採用案の再現

[prototypes.patch](prototypes.patch) は比較用の古いシェーダ、読み出しの合成実験、当時の実装を隔離したもの。**現行ツリーに適用しない**。tight 時点のスナップショットであり、それ以前・以後すべての途中版と同じバイナリにはならない。最終版は上の通常ビルドで作る。Mac でモデルを用意した後、次の手順で別ツリーに tight を復元した。

```bash
set -euo pipefail
z=experiments/2026-12-25-qwen-5tps
src=$PWD
tmp=$(mktemp -d)
git archive 5612de58 -- Makefile go.mod go.sum cache.S start.S link.ld uart.h usb.h qpu ja/hundred ja/sarashina experiments/2026-12-23-sarashina-q4-gpu/qpu | tar -x -C "$tmp"
mkdir -p "$tmp/$z" "$tmp/build/qwen/boot"
cp "$z"/{stripes.h,stripes.qasm,assemble-probes.sh} "$tmp/$z/"
cp -R build/qwen/assets "$tmp/build/qwen/"
ln -s "$src/build/qwen/boot/model.sfm" "$tmp/build/qwen/boot/model.sfm"
ln -s "$src/build/qwenpack" "$tmp/build/qwenpack"
ln -s "$src/build/asm-comparison" "$tmp/build/asm-comparison"
cd "$tmp"
patch -s -p1 < "$src/$z/prototypes.patch"
bash "$z/assemble-probes.sh"
make -o build/qwenpack -o build/qwen/assets/index.rs qwen-kernel QW_FEATURES=qwen-shared,qwen-clock,qwen-collect,qwen-vector,qwen-overlap,qwen-striped,qwen-counters,qwen-bulk,qwen-prepare QW_STRIPE_KERNEL=gemv4tight > replay.build 2>&1 || { tail -20 replay.build;exit 1; }
shasum -a256 build/qwen/boot/kernel.img
cmp "$src/$z/stripes.inc" "$z/stripes.inc"
```

復元した tight の SHA-256 は `98eb235a0def78fe92acb79a8bdf33f6038d940138b5e630d07a543b2d317f5c`。この版の速度は [tight-long.log](tight-long.log)。アセンブラやコンパイラの版が異なればハッシュが変わり得る。モデル、イメージ、USB ポートはこのパッチには含まれない。
