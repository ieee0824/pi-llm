# Qwen4のQ8投影と先読み生成

[記録](../2027-01-01-nuc-qwen4-spec.md)・[実機の使い方](../../nuc/QWEN4.md)。この実験で変更するのはRAMに載せるEFIとMac側のクライアント。元の3分割の重みをそのまま使う。

## 何が変わるか

最初の1予測は逐次。次から直近の確定IDと、履歴からの候補1個または3個を一緒に評価する。40層の投影と248,320語の出力重みを2位置・4位置で共有できる。各位置の1位が次に与えた候補に一致すれば、その先も有効。違えば最初の訂正までを出力して、GDN・畳み込み・PLE・注意のカーソル・QSAの部分和をそこで復元する。全候補の一致時は最後の予測も使う。終了IDの時点で打ち切る。学習や追加モデルは不要。

`Q4 SPEC` で現在値、`Q4 SPEC n` で選択。初期値0。4スレッドのmix4で有効。会話の再利用点は入力中だけにあり、方式をまたいで共有できる。監査付きから通常への再利用はハッシュを捨て、逆方向は入力を再計算する。先読みの照合対象は毎回その要求の入力と既に確定した出力だけ。接続を切っても設定はRAMに残る。

| n | CLI | 提案 |
|---|---|---|
| 0 | off | 逐次 |
| 1 | pair | 1個まで |
| 2 | auto | 最長一致と多数決で1個または3個 |
| 3 | strict | 一致が強いときだけ。棄却が続くと閾値を上げる |
| 4, 5 | 診断専用 | 直前のIDを強制的に1個、または3個反復する。残り2〜3予測では1個 |

`Q4 SPEC LAST` は直前の2位置の組数、4位置の組数、提案数、採択数。先頭を除く予測数をN、提案数をP、採択数をAとすると、実際に計算した位置数はN+P−A。棄却の計算量も費用に含める。主指標は監査なしのMac受信時間による継続速度。監査時の全語彙ハッシュの計時範囲が方式で違う。内部時間だけで実効速度を比較しない。

## 検証環境

[従来の準備手順](../2027-01-01-nuc-qwen4-q8-pv/README.md)と同じ環境変数、鍵、語彙、丸め表、`w`、`p`、`s`、`stage`、`keys` が必要。リポジトリ直下でBashを使う。仮想機で切り替える旧EFIは `$w/smp/q8pv1/esp/EFI/BOOT/BOOTX64.EFI`。ホストのテストに加えCPU状態と丸め表の検査も行う。

```bash
set -euo pipefail
u=experiments/2027-01-01-nuc-qwen4-spec
lab="$w/smp/spec-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$lab"
python3 -I -B "$u/test_switch_spec.py"
python3 -I -B "$u/test_bench_spec.py"
python3 -I -B "$u/bench_spec.py" --offline
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
make -j1 nuc-qwen4 NUC_RESTART_ESP="$lab/esp"
specimg="$lab/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$specimg" | cut -d' ' -f1)
python3 -I -B "$u/switch_spec.py" "$specimg" --sha256 "$sha" --check
python3 -I -B -u "$u/vm_spec.py" "$specimg" "$sha" "$lab/vm" | tee "$lab/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$specimg" "$sha" "$lab/boot.console" "$lab/boot.log"
```

## 直結NUCでの切り替え

他のクライアントが接続していない状態で、会話を保持していない旧版から1回だけ切り替える。新しい版が既に動作中で491ページが揃っていれば次のブロックは不要。署名付きで切り替えると常駐モデルが消え、Macから直結先のRAMへ平文で転送し直す。USBと内蔵SSDには書き込まない。

```bash
grep -Fx "Q4_SPEC_VM_OK both $sha" "$lab/vm.log"
grep -Fx "Q4_VM_OK $sha" "$lab/boot.log"
python3 -I -B -u "$u/switch_spec.py" "$specimg" --sha256 "$sha" --log "$lab/board.log"
python3 -I -B -u "$p/measure.py" transfer "$lab/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$lab/transfer.log"
```

## 比較手順

毎回の入力を作り直し、先に逐次版の上位2件・得点と全語彙・経路のダイジェストを得る。最初の監査だけがコールド入力。再利用するのは入力の共通部分。次の `M` は日本語64予測における先読み方式のうち、監査なしの速度中央値が最大のもの。追加の監査は400予測の上限に固有の参照値を作るために行う。

```bash
function measure_speculation() {
    local question=$1
    shift
    caffeinate -i python3 -I -B -u "$u/bench_spec.py" "$question" "$lab/bench" "$@"
}
measure_speculation smoke --tokens 12 --modes 0,4,5,1,2,3
measure_speculation jp --tokens 64 --modes 0,1,2,3 --rounds 2 --also-audit 400 --keep-session
M=$(python3 -I -B -c 'import json,sys; data=json.load(open(sys.argv[1]))["summary"]; print(max("123",key=lambda m:data[m]["tps"]["median"]))' "$lab/bench/jp-t1/run.json")
measure_speculation jp --trial 2 --resume 1 --timed-only --tokens 400 --modes "0,$M" --rounds 2
measure_speculation code --tokens 64 --modes 0,1,2,3 --rounds 2
measure_speculation edit --tokens 256 --modes 0,2,3 --rounds 2
measure_speculation copy --tokens 64 --modes 0,1,2,3 --rounds 2
```

`--keep-session` は同じ課題を続けるときだけ使う。ローカルのスコープ、転送ログ、最初の全得点の生データは公開用の結果に含めない。課題ごとに正常終了時に方式0、詳細監査なし、共通部分の再利用有効に戻す。通信断の場合はまず `./nuc/NUC-Qwen4.command --status` で確認する。

## 結果の検査

保存済みの集計はNUCやモデルなしで再計算できる。前版の400予測との一致、監査から通常測定への一致、順序、CPU状態復元、棄却も含む位置数と計時の整合を確認する。

```bash
u=experiments/2027-01-01-nuc-qwen4-spec
python3 -I -B "$u/analyze_spec.py" "$u/samples.json" | cmp - "$u/summary.json"
python3 -I -B "$u/test_analyze_spec.py"
```

同一EFIで測り直した結果を確認するときは、切り替えログ `$lab/board.log` と各課題の結果がある環境で次を実行する。

```bash
python3 -I -B "$u/analyze_spec.py" "$lab/bench" --export "$lab/samples.json" > "$lab/summary.json"
```
