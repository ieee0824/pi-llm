# NUCのQwen4で計算の分担を比較する

[主実験](../2026-12-29-nuc-qwen4-smp.md)、[8行配置](../2026-12-29-nuc-qwen4-panels.md)、[ゲート計算](../2026-12-29-nuc-qwen4-gates.md) の手順。リポジトリのルートから実行する。モデル・署名鍵・ファームウェア・初回スコアのバイナリは含めない。

## 前提と仮想機

[Qwen4の準備](../../nuc/QWEN4.md) で指定した3分割、全491断片の照合表、数学関数の丸め表、固定版の参照CPU、Bochs、QEMU、テスト用ランチャー、ペアリング済みの鍵を使用する。旧版のEFIを再ビルドする場合はPR #46のマージ時点のソースで別の出力先を使う。旧版と同じコンパイルでもPEの時刻などでSHAは変わり得る。検査対象はビルド後の実ファイルで固定する。

```bash
set -euo pipefail
p=experiments/2026-12-29-nuc-qwen-moe
s=experiments/2026-12-29-nuc-qwen4-smp
t=experiments/2026-12-29-nuc-qwen4-panels
g=experiments/2026-12-29-nuc-qwen4-gates
h=experiments/2026-12-29-nuc-qwen4-prefix
b=experiments/2026-12-29-nuc-qwen4-prefill
l=experiments/2026-12-30-nuc-qwen4-context-limit
w=build/nuc/qwen-moe
d="$w/compare-$(date +%Y%m%d-%H%M%S)"
mkdir "$d"
stage=build/nuc/igpu-restart/loader21
keys="$HOME/Library/Application Support/pi-llm/lanboot"
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
unset NUC_STEP_HEADS NUC_MIX_GUIDE NUC_GUIDE3 NUC_MIX_DEP2 NUC_PYTRAIN NUC_DEV_FEATURES NUC_POLICY_FEATURES NUC_CODER3
test "$(shasum -a 256 "$NUC_Q4_LIBM" | cut -d' ' -f1)" = \
  38ebeb1c5ab42c20ec9066e7c51760a6c474b0cb509c0eb80f79457d6805b9fc
for f in "$p"/test_*.py "$s"/test_*.py "$b"/test_*.py "$l"/test_*.py; do python3 -I -B "$f"; done
cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
  --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
make -j1 nuc-qwen4 NUC_RESTART_ESP="$d/esp"
efi="$d/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$efi" | cut -d' ' -f1)
rustc +stable --edition 2021 -O "$g/bounds.rs" -o "$d/bounds"
"$d/bounds" "$NUC_Q4_LIBM"
python3 -I -B "$g/verify.py" "$NUC_Q4_LIBM" "$efi"
python3 -I -B -u "$s/bochs_smp.py" build/nuc/25/bochs "$efi" "$d/bochs"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$efi" "$sha" \
  "$d/boot.console" "$d/boot.log"
```

署名付きで以前の版から切り替える場合は、手元の旧版を `old` に指定し、旧版の出所とハッシュを照合した上で次を行う。前の版が SMP 1 のとき、次の仮想機と実機の両コマンドに `--from-smp1` を付ける。共通部分再利用のない SMP 2 から拡張版に進める時は `--from-smp2` を付ける。共通部分だけに対応した f から入力のまとめ処理にも対応する g に進む時は `--from-prefix` を付ける。[Q8 実験](../2026-12-30-nuc-qwen4-q8/README.md)以降は、g からは `--from-batch`、h からは `--from-q8`、j から [k](../2026-12-30-nuc-qwen4-block4/README.md) へは `--from-joint`、k から [l](../2026-12-30-nuc-qwen4-expert-pair/README.md) へは `--from-block`、l から [m](../2026-12-30-nuc-qwen4-hc-batch/README.md) へは `--from-expert` を付ける。旧 1 本版ではいずれも付けない。相手のバージョン・機能が違えば切り替え前に停止する。

```bash
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --check
```

## 直結の実機

署名済みランチャーからQwen4の旧版が起動し全491断片が常駐しているこのNUC向け。以下の最初のコマンドは旧アプリを終了して保存済みのRAM上のモデルを解放する。新EFIの仮想機合格とハッシュ一致を確認した場合にのみ実行する。同じ版で測定を続ける場合、切り替えは不要。接続は1クライアントに限定する。

```bash
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" --log "$d/board.log"
python3 -I -B -u "$s/probes.py" "$d/probes"
python3 -I -B "$s/analyze.py" probes "$d/probes"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log"
```

各ステージは別の出力先を使う。予測やCPUの復元エラーが出た場合はその先の計測を続行しない。初回全語彙の生データは各入力の最初の1組だけを収録し、後続は受信直後にバイト単位で照合する。予測と終了時間を記録した後、初回全語彙を読み戻す。

```bash
qwen4_compare() {
    local phase=$1
    shift
    caffeinate -i python3 -I -B -u "$s/bench.py" "$phase" "$d/$phase" "$@"
    python3 -I -B "$s/analyze.py" "$phase" "$d/$phase" --raw "$@" > "$d/$phase/summary.json"
}
qwen4_compare check
qwen4_compare equiv
qwen4_compare speed
qwen4_compare long
python3 -I -B "$t/prepare.py" "$d/prepare"
qwen4_compare panels
qwen4_compare gates
python3 -I -B "$s/audit.py" "$d" --through gates --raw --nuc-only
python3 -I -B "$s/selection.py" "$d"
```

`check` は5問の詳細照合、`equiv` は速度を測る40入力の全14条件での詳細照合。`speed` は全語彙と経路の連続ハッシュを外した速度比較。`long`、`panels`、`gates` は各方式ごとに先に詳細照合を行う。未使用2問に進む前に、開発例から4本の方式を1つ選び、`winner` に代入して固定する。 `selection.py` が複数の候補を返した場合は表示された順に `python3 -I -B "$s/paired.py" tie "$d/tie" 方式A 方式B --run` のように再測定する。次に `selection.py` に `--tie "$d/tie"` を付けて決定する。通常の比較は開始時に `Q4 PREFIX CLEAR` を送り、再利用のない旧版も許可する。最終コマンドの後もNUCには選択した4本の方式が残り、詳細ハッシュは無効になる。

```bash
qwen4_compare scale --winner "$winner"
qwen4_compare long-final --winner "$winner"
qwen4_compare confirm --winner "$winner"
qwen4_compare serving --winner "$winner"
python3 -I -B "$s/compare_reference.py" check "$d/check" "$d/ref-check"
python3 -I -B "$s/compare_reference.py" long "$d/long" "$d/ref-long"
python3 -I -B "$s/compare_reference.py" confirm "$d/confirm" "$d/ref-confirm" --winner "$winner"
python3 -I -B "$s/audit.py" "$d" --winner "$winner" --raw
python3 -I -B "$s/results.py" "$d" --winner "$winner" > "$d/tables.md"
```

参照側は `run-all` 対応の [reference.cpp](../2026-12-29-nuc-qwen-moe/reference.cpp) をビルドする。CPUで1位置ずつ計算した全語彙得点のダイジェスト、全上位2件、生成列を比較する。Mac側でNUCの出力やコードを実行しない。

## 保存した実機記録の読み方

`logs` は仮想機、署名付き切替、実機の起動記録。a は初回不合格、b は予備試験、c と d は中間の仮想機試験、e は 4 本とゲートの本測定、f は共通 16 ID の再利用・Q8 補正の追加実験、g は複数位置の入力処理まで含む EFI を表す。`bochs_smp.py` は g までの検査を行う。後継の h と j には [Q8 の検査手順](../2026-12-30-nuc-qwen4-q8/README.md)を使う。`preliminary` は b の実機記録、`results` は e。各段階の `wire.log` から応答を再生し、`runs.jsonl` の各行で入力・得点・停止・計時・担当と復元数を確認する。結果照合に実機は必要ない。初回全語彙約1 MBのバイナリは各質問1組だけビルド先に残すため、公開用の記録では `--raw` を外す。その場合、確認用2問は入力IDの同一性だけを確認し、文字列からの再トークン化を省く。

```bash
s=experiments/2026-12-29-nuc-qwen4-smp
python3 -I -B "$s/audit.py" "$s/preliminary" --through check
python3 -I -B "$s/selection.py" "$s/results" --tie "$s/results/tie" | cmp - "$s/selection.json"
python3 -I -B "$s/audit.py" "$s/results" --previous "$s/preliminary" --winner pfast | cmp - "$s/audit.json"
python3 -I -B "$s/results.py" "$s/results" --previous "$s/preliminary" --winner pfast | cmp - "$s/tables.md"
python3 -I -B "$s/bottleneck.py" "$s/results" --through serving --winner pfast --seed
```

`--nuc-only` は Mac での追加照合中に NUC の記録だけを確認する指定。採用前の全件照合はこの指定を外して実行する。全試行では初回全語彙と、その後の各予測の上位2件・得点・停止を検査。詳細照合に限り追加で、入力から終端予測までの全経路と各予測の全語彙を検査する。各条件が同じ入力で詳細照合を通過していないと、`audit.py` は計時試行を受け付けない。

ビルド時の丸め表の判定は `verify.py` で両符号の合格・不合格例を検査する。生成したバイナリを LLVM の `llvm-objdump` で逆アセンブルし、FP64の多項式とCPU状態復元の命令列を検査する。ここではコンパイラと実機用の数学関数の表を固定した。将来のコンパイラで命令数などが変わった場合、出力を確認して検査を更新する。

## Q8 補正と共通16位置の追加実験

[入力ごとの符号補正](../2026-12-29-nuc-qwen4-compute.md) と [固定文の履歴](../2026-12-29-nuc-qwen4-prefix.md) は同じ拡張版 f を使い、片方ずつ切り替える。最初の 4 スレッド版の測定は e で完了してから移行した。通常の CPU 比較は共通文の再利用をしない。

e からの切替では、検証する EFI のパスと SHA-256 を固定し、上記の `vm_switch.py`、`switch.py` の両方に `--from-smp2` を指定する。候補が f の場合、転送試験の前に以下の固定履歴の往復と Q8 の単体検査を行う。直結している NUC のみを対象にする。ここでは `d` を測定用の新しいディレクトリとする。署名済みランチャーの再起動や USB への書き込みは不要。旧アプリの終了に伴い旧モデルは RAM から解放される。

```bash
h=experiments/2026-12-29-nuc-qwen4-prefix
python3 -I -B "$h/check.py" "$d/check.log" --run
python3 -I -B -u "$s/probes.py" "$d/probes"
python3 -I -B "$s/analyze.py" probes "$d/probes"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log"
qwen4_paired_trial() {
    local phase=$1
    shift
    caffeinate -i python3 -I -B -u "$s/paired.py" "$phase" "$d/$phase" "$@" --run
    python3 -I -B "$s/paired.py" "$phase" "$d/$phase" "$@" --raw > "$d/$phase/summary.json"
}
qwen4_paired_trial warm pfast
python3 -I -B "$t/prepare.py" "$d/prepare"
python3 -I -B "$t/prepare.py" "$d/prepare" --verify
qwen4_paired_trial seed pfast sfast p8fast s8fast rfast srfast
```

`warm` が実際に走らせるのは 1 入力・1 予測の旧 1 本。以後の方式は対照の 4 本版に合わせ、`pfast` と `sfast`、`p8fast` と `s8fast`、`rfast` と `srfast` をペアにする。比較の間は共通部分の再利用を無効にする。`seed-confirm` では同じ配置だけを許し、開発用の選択を未使用 2 問で確認。生出力の参照検査は、同じ `paired.py` の `--run` の代わりに `--raw --reference "$w/reference"` を指定して行う。

```bash
qwen4_paired_trial seed-confirm pfast sfast
python3 -I -B "$s/paired.py" seed-confirm "$d/seed-confirm" pfast sfast --raw --reference "$w/reference"
python3 -I -B "$s/paired.py" seed-confirm "$d/seed-confirm" pfast sfast --raw \
    --check-reference "$d/ref-seed-confirm/result.json"
```

`paired.py` のライブ実行で `--run` を指定した後、同じ引数で `--run` を外すとローカル検査になる。生の得点がある場合は `--raw` も付ける。公開用のログは実験ごとの `results/各段階/` に `wire.log` と `runs.jsonl`、`ref-各段階/` には `result.json` のみを配置する。E の計測後に行う F の確認、続く G の確認では、先行実験の保存済み ID 列を参照して重複を検査する。各確認の前に先行分を所定の場所に用意する。参照用の実行ファイルは上の `run-all` 対応版を使う。

共通部分の確認では、選んだ同一の計算方式を使い、間に別の要求を挟まずに次の 2 段階を実行する。固定の 16 位置に完全に一致する入力だけを対象にする。入力長が 16 以下なら省略しない。

```bash
# plan は Q8 補正の確認後に固定した pfast または sfast
qwen4_paired_trial prefix "$plan"
qwen4_paired_trial prefix-confirm "$plan"
python3 -I -B "$s/paired.py" prefix-confirm "$d/prefix-confirm" "$plan" --raw --reference "$w/reference"
python3 -I -B "$s/paired.py" prefix-confirm "$d/prefix-confirm" "$plan" --raw \
    --check-reference "$d/ref-prefix-confirm/result.json"
```

## 既知の入力をまとめて処理する実験と文脈の上端

[複数位置の比較](../2026-12-29-nuc-qwen4-prefill.md) と [2,048 位置の検査](../2026-12-30-nuc-qwen4-context-limit.md)。新しい出力先 `d` に切り替える。f から g の署名付き切替では、`vm_switch.py` と `switch.py` に `--from-prefix` を付ける。g も起動ファイルだけが変わる。ひとたび 491 断片を検査して追加配置を作った後は、全条件と長文検査まで再起動も再転送も行わない。

```bash
python3 -I -B "$h/check.py" "$d/check.log" --batch --run
python3 -I -B -u "$s/probes.py" "$d/probes"
python3 -I -B "$s/analyze.py" probes "$d/probes"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log"
qwen4_paired_trial warm "$plan"
python3 -I -B "$t/prepare.py" "$d/prepare"
python3 -I -B "$t/prepare.py" "$d/prepare" --verify

qwen4_grouped_trial() {
    local phase=$1
    shift
    caffeinate -i python3 -I -B -u "$b/batch.py" "$phase" "$d/$phase" "$plan" "$@" --run
    python3 -I -B "$b/batch.py" "$phase" "$d/$phase" "$plan" "$@" --raw > "$d/$phase/summary.json"
}
qwen4_grouped_trial develop
choice=$(python3 -I -B -c 'import json,sys; print(json.load(sys.stdin)["selection"]["choice"])' < "$d/develop/summary.json")
qwen4_grouped_trial edge --choice "$choice"
qwen4_grouped_trial confirm --choice "$choice"
python3 -I -B "$b/batch.py" confirm "$d/confirm" "$plan" --choice "$choice" --raw --reference "$w/reference"
python3 -I -B "$b/batch.py" confirm "$d/confirm" "$plan" --choice "$choice" --raw \
    --check-reference "$d/ref-confirm/result.json" > "$d/confirmed.json"
adopted=$(python3 -I -B -c 'import json,sys; print(json.load(sys.stdin)["adopted"])' < "$d/confirmed.json")
```

`choice` は開発で選んだ確認対象。未使用の入力での照合・速度基準を全て通過した場合にだけ `adopted` がその方式になる。長文検査では保存済みの結果から同じ判断が再現でき、かつ固定履歴の再利用が採択されていることを接続前に検査する。直前の方式を照会する際は、別の実験を同時に開かずに `./nuc/NUC-Qwen4.command --status` を使う。

```bash
caffeinate -i python3 -I -B -u "$l/context.py" "$d/ref-limit" --reference "$w/reference"
caffeinate -i python3 -I -B -u "$l/context.py" "$d/limit" --mode "$plan" --choice "$adopted" --run
python3 -I -B "$l/context.py" "$d/limit" --mode "$plan" --choice "$adopted" --raw \
    --check-reference "$d/ref-limit/result.json"
```

検査後の保存用には、f の起動直後の `check.log`、`probes/`、`transfer.log` を `prefix/results`、予熱・配置と補正の計測を `compute/results`、以降の固定履歴の計測を `prefix/results` に分けた。g では起動から確認まで `prefill/results`、上端の検査だけ `context-limit/results`。各 EFI の署名付き起動のログは `smp/logs`。秘密鍵、モデル、得点の生バイナリ、ローカルの参照実行ログは含めない。

次は保存済みのログの一括再検査。実機やモデルを使わず、EFI の SHA-256、伝送完了、起動前後の検査、常駐メモリ、予測・語彙・経路、各条件の閾値を照合し、設定を再選択する。時刻は収録時のもので、速度そのものの再測定には実機が必要。

```bash
s=experiments/2026-12-29-nuc-qwen4-smp
python3 -I -B "$s/followup.py" --through seed
python3 -I -B "$s/followup.py" --through prefix
python3 -I -B "$s/followup.py" --through prefill
python3 -I -B "$s/followup.py" | cmp - "$s/followup.json"
python3 -I -B "$s/follow_tables.py" | cmp - "$s/follow-tables.md"
python3 -I -B "$s/prefill_cost.py"
```

## 上限付近での継続生成と全段階の検査

[詳細な条件と採用後の実機手順](../2026-12-30-nuc-qwen4-decode.md)。保存記録をまとめて検査するときは次の 1 コマンドで e の方式選択、f と g、2,048 入力、上限直前の継続生成までを再生できる。検査にはモデルや実機は不要。Mac 側の独立計算は、終了に到達した同じ入力の ID 列と全得点の重複を除く。

```bash
t=experiments/2026-12-30-nuc-qwen4-decode
python3 -I -B "$t/verify_all.py" | cmp - "$t/totals.json"
```
