# 内蔵GPUが読む重みの範囲と所要時間

[計画・全条件・限界](../2026-12-29-nuc-igpu-footprint.md)。NUC11PAHi3、UEFI、Qwen2.5-Coder-3B-Instruct、QW41 C。重みの配置は1種類、実行するGPU命令列も1種類に固定した。出力151,936行分の計算で、参照する重みのパネル番号だけを折り返す。全9,496パネルを使った条件だけが通常の出力射影になる。折返しの7条件は内部の読出しを調べるためだけに使う。

## 収録したログから再集計

リポジトリのルートでPython 3.11以降を使う。以下の検証にモデル、ネットワーク、鍵、実機は不要。

```sh
set -e -o pipefail
f=experiments/2026-12-29-nuc-igpu-footprint
t=experiments/2026-12-28-nuc-igpu-stripe
r=experiments/2026-12-28-nuc-igpu-reuse
u=experiments/2026-12-28-nuc-igpu-uefi
b=build/nuc/igpu-footprint
python3 -I -B "$f/test_footprint.py"
python3 -I -B "$f/footprint.py" "$f/board-11.log" | diff -u "$f/time11.log" -
```

[通信ログ](board-11.log)は入力位置ごとに比較の順を反転した4周分。[集計](time11.log)は最初の1周を除く。出力のCRC、上位2行の番号とビット、時刻の順序と校正、メモリと画面の復元を再確認する。EFIは全行をCPUと照合する。Macでの再集計はログの検証であり、全行の生データは保存していない。

## 逆アセンブルと一致検査

[モデルとIntel IGAの用意](../2026-12-28-nuc-igpu-uefi/README.md)を参照。`IGA` は12p1対応の実行ファイル。以下は既存の[命令列](../../nuc/src/igpu/ring/eu/head/sweep_words.rs)を検査する。`assemble_sweep.py` に `--write` を付けた時だけRustの命令配列を作り直す。

```sh
mkdir -p "$b"
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
python3 -B "$r/translate.py" "$IGA" "$b/disassembled.inc"
python3 -B "$t/stripe_asm.py" "$IGA" --cpp "$b/stripe.inc" | diff -u "$t/iga.log" -
python3 -B "$f/assemble_sweep.py" "$IGA" --cpp "$b/sweep.inc" | diff -u "$f/iga.log" -
clang++ -std=c++20 -O3 -ffp-contract=off -fno-fast-math -Wall -Wextra -Werror \
  -DCHECK_STRIPE -DCHECK_SWEEP -I"$b" "$r/execute.cpp" -o "$b/execute"
work=$(mktemp -d "$PWD/$b/check.XXXXXX")
for name in dev reserve; do
  export NUC_REUSE_IN="$work/$name.in" NUC_REUSE_OUT="$work/$name.data"
  if test "$name" = dev; then
    python3 -B "$t/fixture.py" "$NUC_REUSE_IN"
  else
    python3 -B "$t/fixture.py" "$NUC_REUSE_IN" --reserve
  fi
  cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
    --target-dir build/nuc/igpu-speed/target --features native-stripe -- --ignored --exact \
    panel::eu_head::tests::export_reuse_fixture --nocapture --test-threads=1
  "$b/execute" "$NUC_REUSE_OUT" | grep ' panels=' | diff -u "$f/$name-eu.log" -
  if test "$name" = dev; then
    python3 -I -B "$f/reference.py" "$NUC_REUSE_OUT" | diff -u "$f/expected.log" -
  fi
  rm "$NUC_REUSE_OUT" "$NUC_REUSE_IN"
done
rmdir "$work"
```

ホストの参照出力には元のパネルと並べ替えたパネルが両方ある。[照合用の出力](reference.py)は元のCPU得点をパネル単位で繰り返して作る。[逐次検査](../2026-12-28-nuc-igpu-reuse/execute.cpp)はGPU用バイナリから取り出した演算を実行する。GPUの実行時間やスケジューリングはシミュレートしない。一時ファイルにはモデルの重みを含む。

## 実機での再現

[既存の手順](../2026-12-28-nuc-igpu-stripe/README.md)の再ビルドで `native-footprint` を指定する。再ビルド後は下記の2つの実機用コマンドに、仮想機で確認したファイルとそのSHA-256を `--efi PATH --sha256 HEX` で指定する。省略時は実験時の `build/nuc/igpu-footprint/esp11/EFI/BOOT/BOOTX64.EFI` を[当時のダイジェスト](preflight.log)で照合する。

```sh
make nuc-efi NUC_EFI_FEATURES='--features native-footprint' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -B "$u/probe.py" vm "$b/new-vm.log" --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
python3 -I -B "$f/footprint.py" --check
python3 -I -B -u "$f/footprint.py" --board "$b/new-board.log"
```

`--check` はローカルだけで照合し、署名鍵を読まない。`--board` だけが[専用のLAN](../../nuc/lanboot/README.md)で署名付きのEFIと既存の194,510,848 BをNUCのRAMへ送る。USBの起動プログラム、BIOS、内蔵SSDを変更しない。表示の下端を一時使用する。これは測定終了時に停止する単発版。複数の独立した一括計算を同じ起動で試すには[常駐版](../2026-12-29-nuc-igpu-session/README.md)を使う。
