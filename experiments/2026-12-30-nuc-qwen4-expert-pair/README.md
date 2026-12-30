# 専門家ごとの Q4_K 行列を 2 位置で使う

[計画と考察](../2026-12-30-nuc-qwen4-expert-pair.md) ・ [全条件](tables.md) ・ [経路と削減量の見積り](../2026-12-30-nuc-qwen4-route-reuse/README.md) ・ [実機の使い方](../../nuc/QWEN4.md)

モデル全体は Qwen4-35B-A3B Q4_K_M。選ばれた専門家の重みは Q4_K。入力を Q8_K に変換する。共有専門家の Q8_0 計算は [4 位置版](../2026-12-30-nuc-qwen4-block4/README.md) と同じ。全方式とも単独の系列、同じ 4 CPU、上位 8 件の元の和の順番を使う。

| 略号 | `--q8` | Q8_K 準備 | 複数位置の割当 | 同じ ID の 2 件を同時に内積 |
|---|---|---|---|---|
| A | tvfast | 従来 | なし | なし |
| V | k-tvfast | SIMD | なし | なし |
| G | g-tvfast | 従来 | あり | なし |
| P | p-tvfast | 従来 | あり | あり |
| GV | kg-tvfast | SIMD | あり | なし |
| PV | kp-tvfast | SIMD | あり | あり |

- [入力変換と 2 位置の内積](../../nuc/src/qwen4/quant/expert.rs)は 256 個ごとの絶対最大値の最初の符号を保持。4 bit の同じ重みを展開して、それぞれの Q8_K 入力と掛ける。ゲート、活性化後の入力、補正値は位置ごとに独立。
- [作業の割当](../../nuc/src/qwen4/store/routed/group.rs)は 2 件組を 4 CPU へ順番に配ってから、残った 1 件ずつを埋める。処理後に位置と選択順位を元に戻す。各 CPU は 2 位置なら 4 件、4 位置なら 8 件。複数位置を合わせた件数を等しくする。
- G、P、GV、PV を使う場合は `--prefill both4` または `--prefill share4` も指定できる。最後の入力と予測後の位置は個々に実行。V の変換は単位置の生成にも使える。`Q4 EXPERT LAST` の 3 つの数はグループ作業数、まとめた延べ位置数、同じ ID の組数。G と GV の組は連続処理し、P と PV は実際の積和も 2 位置同時に行う。単独の行末処理は共用せず各入力で計算。

## 記録の再生

リポジトリのルートで実行。Python 3.11 以降。保存したハッシュと照合し、選択済みの k の条件および経路の独立確認から計算する。モデル、署名鍵、USB、NUC は不要。

```bash
set -eo pipefail
x=experiments/2026-12-30-nuc-qwen4-expert-pair
python3 -I -B "$x/test_experts.py"
python3 -I -B "$x/report.py" --firmware-only
python3 -I -B "$x/empty_probe.py" "$x/results/micro"
python3 -I -B "$x/experts.py" "$x/results" confirm
python3 -I -B "$x/report.py" | cmp - "$x/tables.md"
```

## 実機での測定

[SMP の準備](../2026-12-29-nuc-qwen4-smp/README.md) の最初のコードブロックで検証済みの重み、数学関数表、鍵、Bochs、QEMU を用意して新しい `d` にビルドする。直前のアプリ k が `old`。ビルドの時刻などに依存するので、保存したハッシュは当時の記録の検証に使う。ビルドし直した場合はその実ファイルを検査する。

```bash
set -euo pipefail
x=experiments/2026-12-30-nuc-qwen4-expert-pair
bash "$p/build-reference.sh"
ref="$w/reference"
python3 -I -B "$x/inspect_experts.py" "$efi" > "$d/image.json"
python3 -I -B -u "$x/bochs_expert.py" build/nuc/25/bochs "$efi" "$d/bochs-l" | tee "$d/bochs-l.log"
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" --from-block
grep -Fx "Q4_VM_OK $sha" "$d/boot.log"
grep -Fx "Q4_SWITCH_VM_OK $sha" "$d/switch.log"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --from-block --check
```

次の操作は検証済みの NUC と直結 LAN で行う。旧アプリを終了し、RAM 上のページを解放。専用ランチャーの署名確認後に検査したアプリに切り替える。合成データの全値照合が通った場合のみ 3 分割を RAM に平文転送する。USB、BIOS、内蔵 SSD は変更しない。初回のパネル作成は時間に含めない。

```bash
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" --from-block --log "$d/board.log"
python3 -I -B -u "$x/empty_probe.py" "$d/micro" --run
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log" > "$d/receipt.json"
for phase in develop edge; do
  caffeinate -i python3 -I -B -u "$x/experts.py" "$d" "$phase" --run --raw
done
caffeinate -i python3 -I -B -u "$x/experts.py" "$d" confirm --run --raw --reference "$ref"
```

`--run` と `--reference` を外すと既存の測定を再生する。`--raw` はローカルに保存した初回の全語彙とトークナイザーも照合する。保存用の記録に生の全得点やモデル、EFI、鍵は含めない。
