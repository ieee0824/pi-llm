# Qwen4の専門家、ルータ、BF16を同じ起動で比べる

[計画と結論](../2026-12-30-nuc-qwen4-stream.md)・[BF16の検討](../2026-12-30-nuc-qwen4-dense-stream.md)・[結果の表](tables.md)・[Q8と再帰状態の比較](../2026-12-30-nuc-qwen4-contiguous/README.md)

## 実機を使わずに再検査

リポジトリ直下で実行。モデル、初回の約1 MBのFP32列、ファームウェア、鍵は含まない。保存版では受信記録とダイジェストを使う。`--raw` を加えた手元の再検査では各入力の初回全バイトとトークナイザも使用する。1回ごとの速度はMacの記録、計算区間はNUCのTSCに基づく。

```bash
set -euo pipefail
f=experiments/2026-12-30-nuc-qwen4-stream
b=experiments/2026-12-30-nuc-qwen4-dense-stream
r=experiments/2026-12-30-nuc-qwen4-contiguous
python3 -I -B "$f/test_stream.py"
python3 -I -B "$f/stream_report.py" --stages
python3 -I -B "$f/stream_report.py" | cmp - "$f/tables.md"
```

`--stages` に引数がない場合は単体の照合と集計のみ。部分照合は `--stages develop dedup` のように探索結果を先頭に指定する。保存物は同じ実機起動を使った3つのディレクトリに分けた。モデル転送は最後の統合版 p の[受領記録](../2026-12-30-nuc-qwen4-contiguous/results/transfer.log)だけ。o と o2 は仮想機まで。

## 条件

|接頭辞・指定|入力ごとに変わるもの|追加する常駐データ|
|---|---|---:|
|kp-tvfast|従来の比較条件|0|
|x-tvfast|Q4_Kの4行を直接計算、HCの同一列を1区間で計算|0|
|d16、w16|16行ずつ専門家を読む。積を32ビット、または16ビットの組で計算|18,622,709,760 B|
|u16|ルータの下位16ビットが全て0なら上位を保存しFP32に復元|41,943,040 B|
|du16、wu16|専門家とルータの両方|18,664,652,800 B|
|fc、bc|BF16の積を正確に扱える範囲でFP64の逐次和を計算。範囲外は従来処理|351,797,248 B|

`x` 以下では、単位置の行列仕事を各CPUで最大512行・512 KiBに区切る。全条件で元モデルと基準の8行パネル2,585,591,808バイトを保持する。集計中のメモリは全候補を同居させた値。対話用の `--q8` は指定方式で必要な追加配置だけを要求する。初回の準備は生成時間に含めない。

## 実機での再測定

[SMPの前提と仮想機](../2026-12-29-nuc-qwen4-smp/README.md)にある最初のシェル例で、検証済みの3分割と丸め表、鍵、テスト用ランチャー、Bochs、QEMU を準備し、新しい作業用の `d` にEFIをビルドする。変数 `p`、`s`、`w`、`d`、`stage`、`efi`、`sha` はそのシェル例、`f`、`b`、`r` は上記に対応。追加検証用の `old` は署名付きで稼働中の n と同じバイナリ。後続の版を作り直したときは新しいEFIのダイジェストで検証する。

```bash
set -euo pipefail
model=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
python3 -I -B "$f/router.py" "$model" | cmp - "$f/router.json"
rustc +stable --edition 2021 -O "$b/scan.rs" -o "$d/scan"
python3 -I -B "$b/scan.py" "$model" "$d/scan" | cmp - "$b/scan.json"
bash "$p/build-reference.sh"
ref="$d/reference-all"
cp "$w/reference" "$ref"
python3 -I -B "$f/inspect_stream.py" "$efi"
python3 -I -B "$b/inspect_dense.py" "$efi"
python3 -I -B "$r/inspect_line.py" "$efi"
python3 -I -B -u "$r/bochs_line.py" build/nuc/25/bochs "$efi" "$d/bochs-line"
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" --from-decode
grep -Fx "Q4_VM_OK $sha" "$d/boot.log"
grep -Fx "Q4_SWITCH_VM_OK $sha" "$d/switch.log"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --from-decode --check
```

以下は直結したNUCでの実行。上記検証が通った同じファイルで n を終了し、署名付きでRAM上のアプリを切り替える。最初から検証した版を起動している場合は切り替えを省く。空の状態で人工値を検査し、全て通過してから固定した重みをRAMへ平文転送する。BIOS、USB、内蔵SSDの変更はない。

```bash
set -euo pipefail
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" --from-decode --log "$d/board.log"
qwen4_measure_probe() {
  local probe=$1 dir=$2
  python3 -I -B -u "$probe" "$dir" --run
  python3 -I -B "$probe" "$dir" > "$dir/summary.json"
}
qwen4_measure_probe "$f/micro_stream.py" "$d/micro"
qwen4_measure_probe "$b/micro_dense.py" "$d/dense"
qwen4_measure_probe "$r/micro_line.py" "$d/line"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log" > "$d/receipt.json"
python3 -I -B -u "$f/prepare.py" "$d" --run
for kind in develop edge dedup long2032; do
  caffeinate -i python3 -I -B -u "$f/stream_study.py" "$d" "$kind" --run --raw
done
for kind in runs library; do
  caffeinate -i python3 -I -B -u "$f/stream_study.py" "$d" "$kind" --run --raw --reference "$ref"
done
python3 -I -B "$f/stream_report.py" "$d" --raw
```

旧条件と生成ID、停止、初回全得点、詳細検査の全予測の得点と選択経路を照合する。測定が中断した場合は保存済みの要求とエラーを残し、欠測を成功扱いしない。固定した確認問題は同じ実験の再現用。新たに条件を選び直すときは別の確認用入力を用意する。

## Cache を外してからの照合

NUCでの推論は常駐している重みを使う。[文字変換用の先頭ファイル](../../nuc/QWEN4.md#モデルが実機のramにある場合)をMacにも用意した。実機の質問を測定しながら独立のMac照合を保留する場合は、確認用の段階に限り `--run --raw --defer-reference` とする。送信とDETACHEDまで完了して保存データの再生時にSSDが外れた場合は `--raw --defer-reference` で同じ通信ログを再検査できる。照合の失敗をこの方法で保留に変更することはできない。

保留中は `reference-deferred.json` と `on-device/summary.json` のみを照合に使う。Macの合格を意味する `reference.json` や両方を含む集計は作成しない。3分割と同じ参照実行ファイルが再び使える時に、元の作業ディレクトリの同じ段階を `--raw --reference "$w/smp/reference-all"` で検査する。`--run` を付けず、NUCでの計測は繰り返さない。後段の `line_study.py` も同じ。
