# 出力射影の所要時間を分解する

[実験記録と比較表](../2026-12-28-nuc-igpu-speed.md)。Qwen2.5-Coder-3B-Instruct、QW41 C、UEFIのIntel NUC11PAHi3用。1回の投入に10条件×4位置を含める。既定のCPU推論や元の `native-head` は切り替えない。

## 実機ログの再集計

リポジトリのルートからPython 3.11以降で実行する。モデル、秘密鍵、ネットワークは不要。

```sh
d=experiments/2026-12-28-nuc-igpu-speed
u=experiments/2026-12-28-nuc-igpu-uefi
python3 -B "$u/test_probe.py"
python3 -B "$d/test_measure.py"
python3 -B "$d/measure.py" "$d/board-8.log" | diff -u "$d/time8.log" -
```

[実機ログ](board-8.log)では、表示の退避・復元だけの検査を3回してから1回だけ投入した。[集計](time8.log)は校正、CPU記録、結果CRC、表示・ページ表・終了応答を再検査する。最初の入力を除く3位置の中央値と範囲を示す。hot8、hot16、xor8は診断用で、推論の値には含めない。入力の作成、送信、パネルへの変換、検算はGPUの計時範囲外。

## 再生成と事前検査

[前段の準備](../2026-12-28-nuc-igpu-uefi/README.md)に従ってモデル、活性、`heldhead.dat` とIntel IGA 12p1の実行ファイルを用意する。`IGA` はその絶対パス。既存の[配列](../../nuc/src/igpu/ring/eu/head/speed_words.rs)でEFIをビルドするだけならIGAは不要。再生成の検査は上書きしない。

```sh
b=build/nuc/igpu-speed
mkdir -p "$b"
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
python3 -B "$d/speed_asm.py" "$IGA" | diff -u "$d/iga8.log" -
python3 -B "$d/speed_audit.py" "$IGA" build/nuc/igpu-uefi/heldhead.dat | diff -u "$d/audit8.log" -
cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
  --manifest-path nuc/Cargo.toml --features native-speed --target-dir "$b/target" \
  -- --test-threads=1
make nuc-efi NUC_EFI_FEATURES='--features native-speed' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -B "$u/probe.py" vm "$b/new-vm.log" --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
```

[実機投入時のホスト検査](host8.log)と[仮想機](vm8.log)。元の実機計測後にスケジュールを[単独](../../nuc/src/igpu/ring/eu/head/speed/compare.rs)と[複数位置](../../nuc/src/igpu/ring/eu/head/speed/reuse.rs)に分離した。全EFIのハッシュはビルド条件やコードの版で変わる。元の実機ハッシュは[実験記録](../2026-12-28-nuc-igpu-speed.md)、演算バイナリは[IGAの記録](iga8.log)を参照。

## 実機で比較する場合

検査を通した実行ファイルに限定する。[署名付きLAN起動](../../nuc/lanboot/README.md)の準備を済ませた同じNUCとMacを直結する。下の `SHA256` は仮想機で試したEFIのダイジェストを設定する。ログは新規のパスにする。

```sh
python3 -I -B nuc/lanboot/serve.py serve "$b/rebuilt/EFI/BOOT/BOOTX64.EFI" --sha256 "$SHA256"
python3 -B "$u/probe.py" scan "$b/new-scan.log"
python3 -B "$d/measure.py" "$b/new-board.log" --board
```

この実験の送信は固定の出力層と4入力、合計194,510,848 Bの平文。表示下端の仮想アドレスを一時使用する。[メモリ保持と電源断](../2026-12-28-nuc-igpu-uefi/README.md)の条件は同じ。`BYE` 後もGPU用の割当てを保持して停止する。続けるには電源を切ってコールドブートする。USBの交換、BIOSや内蔵SSDの変更は不要。

次に試す[複数位置の比較](../2026-12-28-nuc-igpu-reuse/README.md)は別のEFI。
