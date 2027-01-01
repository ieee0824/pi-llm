# Q8投影と選択済みのVの測定

[実験記録](../2027-01-01-nuc-qwen4-q8-pv.md)・[通常の使い方](../../nuc/QWEN4.md)。リポジトリ直下でBashを使う。

## オフライン集計

```bash
v=experiments/2027-01-01-nuc-qwen4-q8-pv
python3 -I -B "$v/analyze_opt.py" "$v/samples.json" | cmp - "$v/summary.json"
python3 -I -B "$v/test_analysis.py"
python3 -I -B "$v/test_switch_opt.py"
```

`Q4 OPT` はPVとQ8設定の照会。設定は `Q4 OPT PV Q8`。PVは0が全位置、1が完全に選外の16位置を省略、2は混在時も選外の4位置をマスクする。QSA 0では全位置を計算。新しいEFIの初期状態は `Q4 QSA 7`、`Q4 OPT 2 0`。PR #57の計算方式は `Q4 QSA 7`、`Q4 OPT 0 0`。Q8はTwinの単位置投影に適用し、明示した従来のstride、line等が優先される。Q8の1桁は全群共通、6桁は語彙出力、QKVとゲート、その他2,048列、4,096列、256または512列、8,192列の順。方式は実験記録を参照。全桁が等しいときの応答は1桁に正規化する。

設定はDETACH後もRAMに残る。変更時に会話の再利用点と直前の測定値を破棄する。測定前に固定ヘッダも毎回CLEARする。`Q4 OPT LAST` は初回予測を除く6群のTSC時間と、PVの走査候補と選択後の16位置タイル数を順に返す。全位置方式と索引選択が始まる前はタイルの計数を行わない。Q8の6値は合計が `Q4 DECODE LAST` の2番目に一致する。PVの数は再計算前の計画であり、実行命令数やDRAM転送量は分からない。

## 準備と仮想機

[会話版](../2026-12-31-nuc-qwen4-session-cache/README.md)と[QSA版](../2027-01-01-nuc-qwen4-qsa/README.md)の環境変数、p、s、w、keys、stage、参照用の得点ファイル、固定語彙と丸め表、モデルの全ページ照合、ホスト検査を前提とする。旧版のEFIは `$w/smp/qsa1/esp/EFI/BOOT/BOOTX64.EFI` に置く。署名鍵、本文、会話ID、得点の生データは集計に含めない。

```bash
set -euo pipefail
v=experiments/2027-01-01-nuc-qwen4-q8-pv
t="$w/smp/q8pv-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$t/bench"
cp "$w"/smp/session1/bench/jp-{seed,follow}.ref.{json,f32} "$t/bench/"
python3 -I -B "$v/bench_opt.py" --offline
make -j1 nuc-qwen4 NUC_RESTART_ESP="$t/esp"
next="$t/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$next" | cut -d' ' -f1)
python3 -I -B "$v/switch_opt.py" "$next" --sha256 "$sha" --check
python3 -I -B -u "$v/vm_opt.py" "$next" "$sha" "$t/vm" | tee "$t/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$next" "$sha" "$t/boot.console" "$t/boot.log"
```

## NUCの実機測定

他のクライアントがいないこと、直結LANと外付けCache、旧版の491ページと会話保存点がないことを確認する。以下の切替は旧ゲストを終了し、新しい署名付きゲストをRAMから起動する。USBは変更しない。単層比較の後、同じ直結LANで同じNUCのRAMへ平文でモデルを再転送する。

```bash
grep -Fx "Q4_OPT_VM_OK both $sha" "$t/vm.log"
grep -Fx "Q4_VM_OK $sha" "$t/boot.log"
python3 -I -B -u "$v/switch_opt.py" "$next" --sha256 "$sha" --log "$t/board.log"
python3 -I -B -u "$v/micro_opt.py" "$t/micro.json"
python3 -I -B "$v/analyze_opt.py" "$t" --mode micro
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$t/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$t/transfer.log"

function measure_candidate() {
    caffeinate -i python3 -I -B -u "$v/bench_opt.py" "$1" "$t/bench" --pv "$2" --q8 "$3" --trial "$4"
}
measure_candidate setup 0 0 1
measure_candidate tune-audit 0 0 1
i=0
for order in 01234567 76543210 34567012; do
    i=$((i+1))
    for ((j=0;j<8;j++)); do measure_candidate tune 0 "${order:j:1}" "$i"; done
done
python3 -I -B "$v/analyze_opt.py" "$t" --mode tune > "$t/tune.json"
win=$(python3 -I -B -c 'import json,sys; print(json.load(open(sys.argv[1]))["selected"])' "$t/tune.json")
measure_candidate tune-audit 0 "$win" 1
measure_candidate confirm-audit 0 0 1
measure_candidate confirm-audit 0 "$win" 1
for i in 1 2 3 4; do
    if test "$i" = 1 || test "$i" = 4; then order="0 $win"; else order="$win 0"; fi
    for m in $order; do measure_candidate confirm 0 "$m" "$i"; done
done
measure_candidate jp 0 0 1
measure_candidate jp 0 "$win" 1
measure_candidate jp 2 "$win" 1
measure_candidate long-audit 0 0 1
measure_candidate long-audit 2 "$win" 1
```

各測定は別の接続で、会話用の保存点はJPの系列内でのみ使う。中断時は.partialを調査し、旧ゲスト終了をやり直さない。0/0で監査の参照を作ってから同じ入力を別方式で照合する。出力内容は実行しない。

追加の探索と通常利用への復帰。最後はEFI初期値と同じOPT設定から通常のランチャーで1回だけ短い質問を送り、自動設定を確認する。RAMに準備済みの配置を利用する。出力は捨てる。

```bash
measure_candidate jp 2 "$win" 2
measure_candidate jp 0 "$win" 2
measure_candidate jp 0 0 2
measure_candidate jp-audit 2 "$win" 1
measure_candidate jp 2 0 1
measure_candidate restore 2 0 1
./nuc/NUC-Qwen4.command --limit 8 '1+1の答えを数字だけで返してください。' > /dev/null
./nuc/NUC-Qwen4.command --status
measure_candidate restore 2 "$win" 1
./nuc/NUC-Qwen4.command --status
python3 -I -B "$v/analyze_opt.py" "$t" --mode collect > "$t/samples.json"
python3 -I -B "$v/analyze_opt.py" "$t/samples.json" > "$t/summary.json"
```

通常のランチャーは今回確認した `2 770000` を使用する。新しく測った値で選択を再現する場合は、選抜結果とランチャーの設定が同一かを確認する。集計の `jp` は事前計画、`reverse` は逆順、`combined` は各2系列計4回の追記・再送を等しく扱った値。`exploratory_pv_only` は最後の追加系列。監査付きの速度は通常計時に混ぜない。
