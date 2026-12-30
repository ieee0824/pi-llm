# Qwen4 の HC を 2・4 位置で処理する

[実験計画と結果](../2026-12-30-nuc-qwen4-hc-batch.md)と [実機の集計](tables.md)。Qwen4-35B-A3B Q4_K_M の既知入力だけを束ねる。重みは [前回の 415 行列](../2026-12-29-nuc-qwen4-panels.md)の配置をそのまま使う。新たな量子化や学習は行わない。

| 方式 | 入力での HC の計算 |
|---|---|
| `both4` | 位置ごとに処理する対照。注意と共有専門家の処理は既に 4 位置対応 |
| `mixq4` | 注意前だけ、Q8 の 80 行列 |
| `mixb4` | FFN 前だけ、BF16 の 80 行列 |
| `mix4` | 両方の 160 行列 |

- 80 行列は 40 層それぞれの連続した下向きと上向きの射影の合計。両射影は間の活性化を挟んで順番に処理する。各射影の中で複数の位置を同時に計算する。
- `Q4 MIXER` が `Q4 MIXER 1` を返す m 版以降で `./nuc/NUC-Qwen4.command --prefill mix4` などを実行する。Mac は機能を確認してからモードを切り替える。接続中にほかのクライアントを併用しない。
- `Q4 MIXER LAST` の 4 値は Q8 の集約した行列数、延べ位置数、次いで BF16 の同じ 2 値。1 位置ずつ計算する最後の入力と生成位置を除く。各行列の末尾 4 行の仕事量は変わらない。各形式で延べ位置数と集約した行列数の差だけ作業指示が減る。
- 実験は [専門家版の結果](../2026-12-30-nuc-qwen4-expert-pair/README.md)を再生して最終選択を読み、全比較で同じ計算方式を使う。再生は固定した前版の条件に限る。

[互換性検査](check_options.py)は主測定の後で、23 通りの `--q8` と追加 3 通りの `--prefill` を 1 回ずつ試す。各試行で既存の入力 15 個と 2 予測を照合し、`--status` と同じ読取りで行列の集計も検査する。ここでは速度を比較しない。

## オフラインでの再生

リポジトリ直下から実行。Python 3.11 以降。記録だけの検査にはモデルや NUC、秘密鍵は不要。

```bash
set -eo pipefail
m=experiments/2026-12-30-nuc-qwen4-hc-batch
python3 -I -B "$m/test_mixers.py"
python3 -I -B "$m/report.py" --firmware-only
python3 -I -B "$m/empty_mixer.py" "$m/results/micro"
python3 -I -B "$m/mixers.py" "$m/results" confirm
python3 -I -B "$m/check_options.py" "$m/results"
python3 -I -B "$m/report.py" | cmp - "$m/tables.md"
```

## 実機での測定

[SMP の準備](../2026-12-29-nuc-qwen4-smp/README.md) の最初のコードブロックで検証済みの重み、数学関数表、鍵、Bochs、QEMU を用意して新しい `d` にビルドする。直前のアプリ l が `old`。ビルドの時刻などに依存するので、保存したハッシュは当時の記録の検証に使う。ビルドし直した場合はその実ファイルを検査する。

```bash
set -euo pipefail
m=experiments/2026-12-30-nuc-qwen4-hc-batch
bash "$p/build-reference.sh"
ref="$w/reference"
python3 -I -B experiments/2026-12-30-nuc-qwen4-block4/inspect_loops.py "$efi" > "$d/previous-loops.json"
python3 -I -B experiments/2026-12-30-nuc-qwen4-expert-pair/inspect_experts.py "$efi" > "$d/previous-expert.json"
python3 -I -B "$m/inspect_mixer.py" "$efi" > "$d/image.json"
python3 -I -B -u "$m/bochs_mixer.py" build/nuc/25/bochs "$efi" "$d/bochs-m" | tee "$d/bochs-m.log"
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" --from-expert
grep -Fx "Q4_VM_OK $sha" "$d/boot.log"
grep -Fx "Q4_SWITCH_VM_OK $sha" "$d/switch.log"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --from-expert --check
```

次の操作は検証済みの NUC と直結 LAN で行う。旧アプリを終了し、RAM 上のページを解放。専用ランチャーの署名確認後に検査したアプリに切り替える。合成データの全値照合が通った場合のみ 3 分割を RAM に平文転送する。USB、BIOS、内蔵 SSD は変更しない。初回のパネル作成は時間に含めない。

```bash
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" --from-expert --log "$d/board.log"
python3 -I -B -u "$m/empty_mixer.py" "$d/micro" --run
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log" > "$d/receipt.json"
for phase in develop edge; do
  caffeinate -i python3 -I -B -u "$m/mixers.py" "$d" "$phase" --run --raw
done
caffeinate -i python3 -I -B -u "$m/mixers.py" "$d" confirm --run --raw --reference "$ref"
caffeinate -i python3 -I -B -u "$m/check_options.py" "$d" --run --raw
```

`--run` と `--reference` を外すと既存の測定を再生する。`--raw` はローカルに保存した初回の全語彙とトークナイザーも照合する。保存用の記録に生の全得点やモデル、EFI、鍵は含めない。
