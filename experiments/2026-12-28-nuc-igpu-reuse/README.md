# GPUで複数の出力射影をまとめる

同じ起動から続けて測る場合は[常駐版](../2026-12-29-nuc-igpu-session/README.md)を使う。このページに記した最初の実機版は1回ごとに停止する。

[測定計画と判定](../2026-12-28-nuc-igpu-reuse.md)。実機の[単独の射影](../2026-12-28-nuc-igpu-speed.md)で確認したBLOCK16を比較対象に使う。計4周の各周で、同じ4入力を別々に計算した後、先頭2、3、4入力をまとめて計算する。奇数周は投入順を反転。最初の周だけを捨てる。GPUに送るのは同じQW41 Cで、CPU参照やGPU命令をモデルに混ぜない。

## 手元のデータだけで再検査

プロジェクトのルートで実行。Python 3.11以降。ここではネットワーク、実機、モデルやキーは使わない。

```sh
r=experiments/2026-12-28-nuc-igpu-reuse
s=experiments/2026-12-28-nuc-igpu-speed
u=experiments/2026-12-28-nuc-igpu-uefi
b=build/nuc/igpu-reuse
mkdir -p "$b"
python3 -B "$r/traffic.py" | diff -u "$r/traffic.log" -
python3 -B "$r/test_board.py"
python3 -B "$s/test_measure.py"
python3 -B "$u/test_probe.py"
python3 -I -B "$r/board.py" "$r/board-9.log" | diff -u "$r/time9.log" -
```

[traffic.py](traffic.py)は過去のCPUの先読み履歴からGPUの論理読出し量を再計算する。対象の2試行で入力ごとの幅、予測数、出力のダイジェストの一致を要求する。テストに用いる合成ログは保存せず、実測に含めない。

## 実モデルと逆アセンブル

[モデル、活性、Intel IGAの準備](../2026-12-28-nuc-igpu-uefi/README.md)を行う。ここでは `IGA` を実行ファイルへの絶対パスとする。C++20とzstdを使用する。Macの例で、別環境ではzstdのヘッダーとライブラリの位置を調整する。

```sh
set -e -o pipefail
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
python3 -B "$r/reuse_asm.py" "$IGA" | diff -u "$r/iga.log" -
python3 -B "$r/translate.py" "$IGA" "$b/disassembled.inc"
clang++ -O3 -Wall -Wextra -Werror -std=c++20 -ffp-contract=off -fno-fast-math \
  -I"$b" "$r/execute.cpp" -o "$b/execute"
clang++ -O3 -Wall -Wextra -Werror -std=c++17 -I/opt/homebrew/opt/zstd/include \
  "$r/sizes.cpp" -L/opt/homebrew/opt/zstd/lib -lzstd -o "$b/sizes"
python3 -B -c 'import sys; sys.path.insert(0,sys.argv[1]); import vocab; sys.stdout.buffer.write(memoryview(vocab.inputs())[:vocab.WEIGHTS])' "$u" | "$b/sizes"
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
  --target-dir build/nuc/igpu-speed/target --features native-reuse -- --test-threads=1
work=$(mktemp -d "$PWD/$b/check.XXXXXX")
for name in dev reserve; do
  export NUC_REUSE_IN="$work/$name.in" NUC_REUSE_OUT="$work/$name.data"
  if test "$name" = dev; then
    python3 -B "$r/fixture.py" "$NUC_REUSE_IN"
  else
    python3 -B "$r/fixture.py" "$NUC_REUSE_IN" --reserve
  fi
  cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
    --target-dir build/nuc/igpu-speed/target --features native-reuse -- --ignored --exact \
    panel::eu_head::tests::export_reuse_fixture --nocapture --test-threads=1
  "$b/execute" "$NUC_REUSE_OUT" | diff -u "$r/$name-eu.log" -
done
```

[入力のハッシュとCPU参照](fixture.py)、[CPU側パネル作成](../../nuc/src/panel/eu_head/tests.rs)、[機械語からの変換](translate.py)、[逐次実行と番地・得点照合](execute.cpp)。`work` 内は重みや活性を含む再生成可能な一時ファイルなので公開しない。この手順の所要時間をGPUの性能に用いない。`--write` を付けない生成スクリプトは[固定バイナリ](../../nuc/src/igpu/ring/eu/head/reuse_words.rs)との一致を確認する。可逆圧縮の全比較は[sizes.log](sizes.log)。

## 署名付き起動と実測

[前提と終了手順](../2026-12-28-nuc-igpu-uefi/README.md)と[LAN起動](../../nuc/lanboot/README.md)に従う。`--check` はローカルの照合だけを行い、ソケットを開かず秘密鍵も読まない。既定のEFIは実験時にビルドした `build/nuc/igpu-reuse/esp9/EFI/BOOT/BOOTX64.EFI`。`board.py` が[仮想機](vm9.log)で確認したイメージのSHA-256と一致することを要求する。再ビルドするときは以下の別パスで検査した上で、使用するファイルと検査時のダイジェストを `--efi PATH --sha256 HEX` で明示する。

```sh
make nuc-efi NUC_EFI_FEATURES='--features native-reuse' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -B "$u/probe.py" vm "$b/new-vm.log" --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
```

同じNUCと直結LANを使うときはMac側で以下を実行する。使用するUSBにはペアリング済みの起動用EFIを残す。電源断待ちの個体は電源を切ってからF10でそのUSBを起動する。`--board` は署名付きのEFI送信、アプリの受信、構成確認、表示領域の退避と復元の検査、固定の194,510,848 Bの平文送信、比較、終了、ログ再検査を1回ずつ行う。既存ログには上書きしない。画面下端に一時的な乱れが出ることがある。

```sh
python3 -I -B "$r/board.py" --check
python3 -I -B -u "$r/board.py" --board "$b/new-board.log"
python3 -I -B "$r/board.py" "$b/new-board.log"
```

[固定スケジュール](../../nuc/src/igpu/ring/eu/head/speed/reuse.rs)は28個の計測区間と52組の得点を持つ。幅ごとに各周の同じ入力の単独時間の和と、一括の時間を比較する。`shorter=1` は初回を除く全3周が同じ方向で、中央値が10%以上短縮した場合。CPUの値は同じ幅の4スレッド版で、CPU入力変換を含む。GPU入力変換は計時前。`BYE` 後にDMAメモリを保持したまま停止する。この手順は推論経路を変更せず、BIOSにも内蔵SSDにも書き込まない。
