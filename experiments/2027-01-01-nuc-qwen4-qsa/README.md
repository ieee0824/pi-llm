# QSAの検査と対照実験

[記録と判定条件](../2027-01-01-nuc-qwen4-qsa.md)・[通常の使い方](../../nuc/QWEN4.md)。署名鍵・モデル・初回の生得点・会話識別子は公開用ログに含めない。以下はリポジトリ直下でBashを使用する。

## 保存済みの値を確認

```bash
q=experiments/2027-01-01-nuc-qwen4-qsa
python3 -I -B "$q/analyze_qsa.py" "$q/samples.json" | cmp - "$q/summary.json"
python3 -I -B "$q/test_analysis.py"
```

`Q4 QSA` は設定の照会。`Q4 QSA n` は0〜7の1桁。0は比較用、7が初期値。1は4ヘッドの索引の並列採点、2は選外のKを読み飛ばす処理、4はマスク済みの指数処理。加算して指定する。タイルを使用しない方式は従来のまま。指数処理にはバッチ版softmaxが必要。異なる設定に変更すると直前の会話再利用点と測定値を破棄する。同一設定の再送では破棄しない。

`Q4 QSA LAST` は初回予測までの採点・選択、全予測までの採点・選択の順でTSCの差を返す。採点はワーカーの起動と合流を含む。選択は同点処理とマスクの作成を含む。投影、正規化、回転は両方から除く。主注意は既存の `Q4 DECODE LAST` の7番目。合計時間は既に全区間を含むので重ねて足さない。単層の `Q4 TEST fast 4 qsa` と `qsa32` は4,191位置と32,768位置の索引を検査する。長さを数値で渡す単層検査は主注意を測る。

## 準備と仮想機

[会話対応版の準備](../2026-12-31-nuc-qwen4-session-cache/README.md)に従い、環境変数と `p`、`s`、`x`、`w`、`keys`、`stage` を設定。CargoのARM64・x86_64検査、固定語彙、参照丸め表、モデルのSHA-256とページ表も同じ手順。旧EFIは `$w/smp/session1/esp/EFI/BOOT/BOOTX64.EFI` に置く。旧版のSHA-256はswitch_qsa.pyのPREVIOUSと一致させる。前版の[実機照合](../2026-12-31-nuc-qwen4-session-cache/board.md)で `--stage parity --case jp --slots 2` を実施し、参照JSONと生のFP32を用意する。参照の公開ダイジェストも照合する。

```bash
set -euo pipefail
q=experiments/2027-01-01-nuc-qwen4-qsa
r="$w/smp/qsa-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$r/bench"
cp "$w"/smp/session1/bench/jp-{seed,follow}.ref.{json,f32} "$r/bench/"
python3 -I -B "$q/test_switch_qsa.py"
python3 -I -B "$q/bench_qsa.py" --offline
make -j1 nuc-qwen4 NUC_RESTART_ESP="$r/esp"
img="$r/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$img" | cut -d' ' -f1)
python3 -I -B "$q/switch_qsa.py" "$img" --sha256 "$sha" --check
python3 -I -B -u "$q/vm_qsa.py" "$img" "$sha" "$r/vm" | tee "$r/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$img" "$sha" "$r/boot.console" "$r/boot.log"
```

## 同じNUCで測る

ここからは稼働中の旧EFIを終了し、RAM内のモデルを再転送する。旧会話版で491ページが常駐済み、他クライアントと会話保存点がないこと、専用直結LAN、外付けCache、仮想機での合格を確認する。切替と単層試験は1回。切替後は旧版の終了を繰り返さない。重みは直結LANで平文転送する。実機の計算コードはRAM内で動き、USBには書き込まない。

```bash
grep -Fx "Q4_QSA_VM_OK both $sha" "$r/vm.log"
grep -Fx "Q4_VM_OK $sha" "$r/boot.log"
python3 -I -B -u "$q/switch_qsa.py" "$img" --sha256 "$sha" --log "$r/board.log"
python3 -I -B -u "$q/micro_qsa.py" "$r/micro.json" | tee "$r/limits.log"
python3 -I -B "$q/analyze_qsa.py" --micro "$r/micro.json"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$r/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$r/transfer.log"
for step in setup:7 parity:7 timing:0 timing:7 heldout:0 heldout:7 restore:7; do
    caffeinate -i python3 -I -B -u "$q/bench_qsa.py" "${step%:*}" "$r/bench" --flags "${step#*:}"
done
./nuc/NUC-Qwen4.command --status
python3 -I -B "$q/analyze_qsa.py" --collect "$r" > "$r/samples.json"
python3 -I -B "$q/analyze_qsa.py" "$r/samples.json" > "$r/summary.json"
```

`bench_qsa.py` は合成入力のみを使い、完了した段階を上書きしない。中断時は保存した `.partial` と停止原因を確認する。実機が正常であると確認できた場合に限り、未完了の段階を `--retry-arm` で最初からやり直せる。通常設定に戻す段階は `restore --flags 7`。生成コードの実行は含まない。
