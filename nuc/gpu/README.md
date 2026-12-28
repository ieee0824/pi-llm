# QW41 C 3Bのホスト上での数値検査

このディレクトリはMacでGPU分担の計算結果を検査した記録。NUCの実機検査は[UEFI専用の実装](../src/igpu.rs)と[手順](../../experiments/2026-12-28-nuc-igpu-uefi/README.md)を使う。ここにあるOpenCL用コードや別途VMで検討したRAM起動案はNUC用EFIや実機USBには含めない。ホスト用の `host-gpu` は既定で無効。

- [出力射影](../../experiments/2026-12-28-nuc-igpu.md)では、最後の正規化済み2,048要素から語彙151,936行の得点を求める部分を分担する。先読み設定を揃え、最初の予測と続く15予測を別々に計測する。
- [入力処理](../../experiments/2026-12-28-nuc-igpu-prefill.md)では、各層のFFNで同じ入力から計算できる2つの行列のうち、GPUに `gate`、CPUに `up` を割り当てる。36層分の `gate` の重み507,248,640バイトを常駐させる。16位置が揃う場合だけGPUを使い、残った入力と語彙の採点はCPUで処理する。最初の1予測で止め、生成中の先読みの影響を除く。
- [両者の併用](../../experiments/2026-12-28-nuc-igpu-joint.md)では1問の先頭16予測までを検算した。Apple M2での一致はIntel GPUでの性能や正しさを示さない。

## ビット単位の検査

[通常の計算](src/qw41.cl)は1行を1ワークアイテムに割り当て、幅1〜4で重みを共有する。CPU版と同じ16行パネル、4bitの重み、符号付き16bitの入力を使う。32列の内積と零点補正はi32、その後の変換、乗算、累積はFP32でCPUと同じ順序を保つ。[追加の整数内積](src/dp4a.cl)は低位バイトと高位バイトの内積を正確に再結合する。`-cl-fast-relaxed-math` は使わない。

[CPUとの分担](src/split.rs)は64行単位。GPUに後半を投入してからCPUが前半を計算し、全位置を結合する。GPUは明示的に選択し、見つからない場合、範囲エラー、未書込み、NaN、非一致は失敗とする。[比較処理](src/bench.rs)ではCPUだけの条件にも同じ4スレッドと先読み設定を使用する。LinuxのスレッドとベアメタルのAPには実行環境の差がある。両環境の速度を直接割ってGPUの効果としない。

## Macでの準備

リポジトリのルートから実行する。ローカルに構築済みの3B用資産、SHA-256が一致するCPU版、以前の実験で記録した正規化後入力を使う。重みやモデルの一部はGitに含めない。開発時はPython 3.15、rust-src付きのnightly-2026-02-12、Zig 0.15.2、QEMU、OVMFを利用した。

```sh
work=build/nuc/igpu
lab=experiments/2026-12-28-nuc-igpu
model=build/nuc/qwen-3b/boot/model.sfm
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_GUIDE3="$PWD/build/nuc/coder3b/train/guide.bin"
mkdir -p "$work"
python3 -B "$lab/cases.py"
python3 -B "$lab/fixture.py" dev "$work/dev.bin"
python3 -B "$lab/fixture.py" reserve "$work/reserve.bin"
cargo +nightly-2026-02-12 test -j1 --locked --manifest-path nuc/gpu/Cargo.toml --target-dir build/nuc/target -- --test-threads=1
cargo +nightly-2026-02-12 build -j1 --locked --release --manifest-path nuc/gpu/Cargo.toml --target-dir build/nuc/target
```

`fixture.py` は新しい出力だけを作る。元の `hidden.bin` は[以前のCPU実験](../../experiments/2026-12-28-nuc-code-draft.md)で用意したもの。Apple Siliconでの検査は下記から必要なものを1つずつ選ぶ。GPUアクセスを許可した環境が必要。`replay`、`prefill`、`joint` はCPU側が低優先度の1スレッドで全行を検算するため時間がかかる。

```sh
bin=build/nuc/target/release/nuc-gpu
"$bin" check
"$bin" head "$model" "$work/dev.bin"
"$bin" head "$model" "$work/reserve.bin"
"$bin" split "$model" "$work/dev.bin"
"$bin" check-bytes
"$bin" head-bytes "$model" "$work/dev.bin"
nice -n 10 "$bin" replay "$model"
nice -n 10 "$bin" prefill "$model"
nice -n 10 "$bin" joint "$model"
python3 -B "$lab/test_report.py"
python3 -B "$lab/report.py" --host
```

Macでの `bytes` は8bit値の復元検査用。GPUイベントのナノ秒値を速度の根拠にしない。`replay` は固定された日本語の関数生成1問の先頭16予測で、入力ID、上位2件のID・得点、生成バイトを既存のNUCのログと照合する。`prefill` は同じ問の最初の1予測と、GPUに渡した `gate` 全行を検算する。生成物を実行しない。`--host` は実験ディレクトリの保存ログを再検査する。
