# Q8補正の再利用とタイル数の検査

[計画と分析](../2026-12-30-nuc-qwen4-stride.md)。元の8行配置を読み、全候補で既存の加算木、入力変換、CPUの退避・照合・復元を保持する。追加のモデルを使わない。仮想機での処理時間は実機の速度として扱わない。

|方式|1回の内側ループが扱う行|変更点|
|---|---:|---|
|x|16|p までの通常版|
|q3-x|24|同じ入力で3タイルを処理|
|q4-x|32|同じ入力で4タイルを処理|
|qs-x|16|入力依存の負補正を計算開始前の表で共有|
|qp-x|16|次の4 KiB境界の手前で範囲内の2ラインだけ先読み|

すべて `-tvfast` を付ける。タイル単位以外で区切った処理には適用しない。Q8の別配置 `co`、`car` と同時に指定できない。

## オフライン

```bash
set -euo pipefail
u=experiments/2026-12-30-nuc-qwen4-stride
python3 -I -B "$u/test_stride.py"
python3 -I -B experiments/2026-12-30-nuc-qwen4-decode10/check_images.py
```

## 新しいバイナリでの再検査

[SMPの準備](../2026-12-29-nuc-qwen4-smp/README.md)の前提条件とシェル変数を使用する。旧 `old` は実機で稼働する p の検証済みバイナリ、`efi` はビルドした新しいファイル。ハッシュには実行時に計算した値を使う。下記はホストのファイルと仮想機での検査で、実機の終了やモデル送信は行わない。

```bash
set -euo pipefail
python3 -I -B "$u/inspect_stride.py" "$efi"
python3 -I -B -u "$u/bochs_stride.py" build/nuc/25/bochs "$efi" "$d/bochs-stride"
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" --from-line
grep -Fx "Q4_VM_OK $sha" "$d/boot.log"
grep -Fx "Q4_SWITCH_VM_OK $sha" "$d/switch.log"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --from-line --check
```

`micro_stride.py` は実機のモデルが空のときのみ人工値を実行できる。`--run` を付けない場合は既存の通信記録の検証だけを行う。
