# Q8の複数内積の実機比較

[研究記録](../2027-01-02-nuc-qwen4-fmatrix.md) ・ [通常利用](../../nuc/QWEN4.md) ・ [切り替え前の版](../2027-01-02-nuc-qwen4-index-reuse/README.md)

## 保存した測定を検査する

リポジトリ直下で実行。集計と負例テストにはPython標準ライブラリを使う。NUC、重み、署名鍵、Mac用の語彙処理は不要。

```bash
fm=experiments/2027-01-02-nuc-qwen4-fmatrix
python3 -I -B "$fm/report_dot.py"
python3 -I -B "$fm/test_dot.py"
```

- [実機の記録](board.json)は合成試験と実モデルの測定値。条件ごとに入力、最初の全語彙と上位2件の列のハッシュ、監査時には全得点と専門家経路のハッシュも収録する。入力そのもの、応答本文、所有者を示すIDは保存しない。合成試験の入力はEFI内で構成する。
- 集計の3値は中央値、最小、最大。時間の変化率が負なら短縮、速度の変化率が正なら向上。開発では対象2群の中央値が最短の候補を選ぶ。確認では各ABまたはBAを一組として B/A − 1 を計算する。監査試行を速度の集計に含めない。
- `short` は選抜候補と対照、`packed_short` は桁詰めと対照のGo・Rust計8組。4Kの `routes` はそれぞれ `fresh` と `packed` に分けた。両方の実行時期が異なるため、各系列の直近の対照を使う。追加の桁詰め試験は選抜と判定に使わない。
- `estimated_vnni_per_step` は実際の分岐数と下記の逆アセンブルから、継続1予測で重みに使うVNNI命令数を推定する。対照は8行×32要素に4命令。方式1は範囲外ならバイト積和4命令、それ以外はワード積和8命令。補正や浮動小数点演算は含まない。ハードウェアカウンタは使用していない。
- `target_ms` は先頭予測を除いた語彙出力とQKV・ゲートの合計、`q8_ms` は全Q8投影、`model_ms` は計時したモデル内の処理。いずれも継続1予測あたり。`tps` はMacで最初から最後の予測を受け取るまでの秒数で、先頭と終端記号を除く表示トークン数を割った値。先頭時間 `first_s` はプレフィックス再利用を無効にした単発質問による。重み転送と準備、OpenCodeの描画・ツール処理は含まない。
- 各試行の初回語彙出力はバイトでも直接比較し、基準のバイナリだけを作業領域に残す。ハードウェア検証では比較中に得点、経路、終了、CPU状態に相違があれば中断する。ログからの検査は保存されたハッシュと計数を使う。

## 命令列を調べる場合

[inspect_efi.py](inspect_efi.py)は測定したEFIのダイジェストと命令アドレスに固定した任意の分析。LLVM 23.1.4を使用。別ビルドにはそのまま適用できない。下の手順で用意した `$img` に対して次を実行する。

```bash
python3 -I -B "$fm/inspect_efi.py" "$img" /opt/homebrew/opt/llvm/bin
```

## ファームウェアの制御

`Q4 DOT` で照会し、`Q4 DOT n` で選択する。まず `Q4 OPT 2 770000` を設定しておく。OPTを明示設定すると、同じ値でもDOTは0に戻る。DOTの値を変えると通常のOPT変更と同じく個別の会話と公開説明の保存点・直前の計時が消える。

|n|対象行の計算方法|
|---:|---|
|0|従来のTwin。既定値|
|1|2行の積を32ビットに詰める。4つの部分和すべての上限を確認し、8項一括、4項ずつ、補正つきバイト演算を使い分ける|
|2|ブロックごとの補正を事前計算し、従来の16行の積和で共有|
|3|2と同じ補正と、16行分の倍率の同時変換・乗算|
|4|16行の倍率を同時変換・乗算し、補正をその場で計算|

対象はVNNIのTwinかつOPTの方式7の2048列の単一位置投影。2〜4の末尾に残る8行のタイルは従来のバイト演算を使う。通常設定では語彙248,320行と30層のQKV・ゲート各12,288行。先読みの複数位置、入力をまとめる既存の演算、Q8_K、BF16には適用しない。`Q4 DOT LAST` は継続時の「行×32要素ブロック」単位で、8項一括、4項ずつ、バイト演算の順に計数を返す。0では計数も無効。合成試験のときだけ `Q4 OPT 2 7` を使い、2048列の検査用行列にも同じ計算を適用する。

## 準備

[前の検査環境](../2027-01-02-nuc-qwen4-index-reuse/README.md)を使う。NUCは旧版（switch_input.pyのINDEXED）の検査済みアプリが常駐している場合を想定する。Macの専用鍵、対のUSBローダー、外付けのCache、LAN直結、モデルと語彙処理、既存の公開説明が必要。署名鍵はリポジトリに置かない。全手順を順番に実行し、実機は同時に1クライアントで使う。OpenCode等を停止し、個人の会話が残っていないことを確認しておく。新しい測定ごとに空の作業ディレクトリを指定する。

```bash
set -euo pipefail
p=experiments/2026-12-29-nuc-qwen-moe
s=experiments/2026-12-29-nuc-qwen4-smp
tt=experiments/2027-01-01-nuc-qwen4-input
ix=experiments/2027-01-02-nuc-qwen4-index-reuse
fm=experiments/2027-01-02-nuc-qwen4-fmatrix
w=build/nuc/qwen-moe
old="$w/smp/index-reuse1"
work="$w/smp/dot-replay"
stage=build/nuc/igpu-restart/loader21
keys="$HOME/Library/Application Support/pi-llm/lanboot"
guide="$w/smp/input2/guide.txt"
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
mkdir -m 700 "$work"
cargo +nightly-2026-02-12 test --offline --locked --release -j1 --lib --target-dir "$work/host" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
# Macのx86_64テスト。Apple SiliconではRosettaとnightlyのrust-srcを使用
CARGO_PROFILE_RELEASE_PANIC=unwind cargo +nightly-2026-02-12 test -Zbuild-std --target x86_64-apple-darwin --offline --locked --release -j1 --lib --target-dir "$work/x86" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
for file in "$p"/test_*.py "$s/test_terminal.py" "$tt"/test_*.py "$ix"/test_*.py experiments/2027-01-01-nuc-qwen4-q8-pv/test_*.py; do
  python3 -E -s -B "$file"
done
python3 -I -B "$fm/cases.py"
make -j1 nuc-qwen4 NUC_RESTART_ESP="$work/esp"
img="$work/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$img" | cut -d' ' -f1)
python3 -I -B -u "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256 > "$work/chunks.log"
python3 -I -B -u "$tt/vm_input.py" "$img" "$sha" "$work/vm" --dot --old "$old/esp/EFI/BOOT/BOOTX64.EFI" > "$work/vm.log"
python3 -I -B "$tt/switch_input.py" "$img" --sha256 "$sha" --dot --check
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$img" "$sha" "$work/boot.console" "$work/boot.log"
grep -Fx "Q4_DOT_VM_OK both $sha" "$work/vm.log"
grep -Fx "Q4_VM_OK $sha" "$work/boot.log"
```

## 署名付き切り替え、単層の測定、全モデルの測定

以下は旧版での待機時のみ。切り替えるとRAMのモデルを再度転送する必要がある。元の3ファイルを照合し、直結LANを通じて平文で約32.9 GBをRAMに送る。内蔵SSD・BIOS・USBの変更はない。ハードウェア起動をやり直す場合も、モデル常駐状態と空の検査状態を混ぜない。

```bash
python3 -I -B -u "$tt/switch_input.py" "$img" --sha256 "$sha" --dot --log "$work/board.log"
caffeinate -i python3 -I -B -u "$fm/micro_dot.py" "$work/micro.json"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$work/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$work/transfer.log"
caffeinate -i python3 -I -B -u "$tt/resident.py"
caffeinate -i python3 -I -B -u "$fm/bench_dot.py" merge "$work/merge"
for name in go rust routes; do
  caffeinate -i python3 -I -B -u "$fm/bench_dot.py" "$name" "$work/$name" --control "$work/merge"
done
# mergeで1以外が選ばれた場合に限り、主比較をすべて終えてから追加で実行
winner=$(python3 -I -B - "$fm" "$work/merge" <<'PY'
from pathlib import Path
import sys
sys.path.insert(0, sys.argv[1])
from report_dot import choose, read_case
print(choose(read_case(Path(sys.argv[2])))[0])
PY
)
if test "$winner" != 1; then
  for name in go rust routes; do
    caffeinate -i python3 -I -B -u "$fm/bench_dot.py" "$name" "$work/packed/$name" --control "$work/merge" --digits
  done
fi
caffeinate -i python3 -I -B -u "$fm/bench_dot.py" restore "$guide"
python3 -I -B "$fm/report_dot.py" --from-runs "$work" --output "$work/board.json"
```

測定中は各ケースの `run.partial` に完了した要求を記録し、全件の照合と設定の復元後に `samples.json` に改名する。失敗した質問の自動再送は行わない。restoreは従来の方式と公開説明だけがある状態を確認する。report_dot.pyは記録の混在を防ぐため、この実験のEFIと原本のページ表のダイジェストを照合する。異なる鍵や別ビルドを使った試行は別の結果として扱う。
