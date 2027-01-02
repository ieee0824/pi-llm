# 会話の索引を再利用する実機試験

[研究記録](../2027-01-02-nuc-qwen4-index-reuse.md) ／ [通常の使い方](../../nuc/QWEN4.md) ／ [前回の切り分け](../2027-01-02-nuc-qwen4-after-input.md)

## 保存済みの結果を検査する

リポジトリ直下で実行。Python標準ライブラリのみ。実機、モデル、秘密鍵へのアクセスは不要。

```bash
ix=experiments/2027-01-02-nuc-qwen4-index-reuse
python3 -I -B "$ix/report_index.py"
python3 -I -B "$ix/test_index.py"
```

- `board.json` には入力と出力のハッシュ、4論理CPUの計数、所要時間、復元位置を収録。所有者を示す会話IDやモデルの応答本文は含めない。時刻の単位は秒。再集計で表示する3値は中央値、最小値、最大値の順。
- `bench_index.py` は旧版の毎回先頭からの監査結果を参照にする。実測時には3問の先頭語彙の全バイトも比較。最初の語彙投影から最後までの全得点と経路はダイジェストで検査する。監査しない回では全予測の上位2件と停止を比較する。
- `bench_sse.py` はOpenCodeと同じローカルサーバー・セッションヘッダー・0.5Bを使用。画面描画と実際のOpenCodeプロセスは対象外。サーバーはループバックのみで、試行終了時に閉じる。
- 公開説明は[入力処理第2版の保存済み結果](../2027-01-01-nuc-qwen4-input/guide.json)を参照する。長さをまたぐ2件で復元数だけが0から256になること、全18件の答えと監査済み15件の得点・経路が一致することを確認する。
- `standalone.py` は同一の1,029入力・保存点なしで上限だけを入れ替える。Bは索引用の鍵を作り、Cは作らない。いずれも実際の回答は短く、QSAの採点と選択を行わない。集計は条件別の秒数と、隣り合う2回ごとに計算した差（B−C）の両方を表示する。最後の3件は従来の固定16位置の復元可否も検査する。

## 再現の準備

[入力処理第2版の環境](../2027-01-01-nuc-qwen4-input/README.md)を使う。検査時はQwen4-35B-A3B Q4_K_Mの同じ3分割、固定の丸め表、Mac用の語彙処理、[0.5Bのヘルパーとモデル](../2027-01-01-nuc-qwen4-small-draft/README.md)、署名付きLAN起動用のUSBと鍵が準備済み。旧版のSHA256は `switch_input.py` の SECOND。既に新版が常駐している場合は旧版からの切り替えを繰り返さない。

```bash
set -euo pipefail
p=experiments/2026-12-29-nuc-qwen-moe
s=experiments/2026-12-29-nuc-qwen4-smp
tt=experiments/2027-01-01-nuc-qwen4-input
an=experiments/2027-01-02-nuc-qwen4-after-input
ix=experiments/2027-01-02-nuc-qwen4-index-reuse
base=build/nuc/qwen-moe
old="$base/smp/input2"
work="$base/smp/index-replay"
guide="$old/guide.txt"
stage=build/nuc/igpu-restart/loader21
keys="$HOME/Library/Application Support/pi-llm/lanboot"
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$base/rounding/math.bin"
mkdir -m 700 "$work"
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --target-dir "$work/host" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
for file in "$p"/test_*.py "$s/test_terminal.py" "$tt"/test_*.py; do
  python3 -E -s -B "$file"
done
python3 -I -B "$ix/bench_index.py" "$guide"
python3 -I -B "$ix/bench_sse.py" "$guide"
python3 -I -B "$ix/standalone.py" "$guide"
```

`guide.txt` は前回と同じ組み込みツール説明。`probe_header.py` で生成できる。内容のハッシュが変わる場合は測定を中止する。実機は直結LANだけで利用し、同時に接続するクライアントは1つ。OpenCodeや他のAPIを終了し、個人の会話が残っていない状態で実行する。各実験は実行前に状態を照会し、既存の会話を検出したら中止する。失敗した推論を自動で再送しない。新しい記録先を使い、未完なら `run.partial` を確認する。

### 旧版の対照

```bash
caffeinate -i python3 -I -B -u "$ix/bench_index.py" "$guide" --out "$work/compare" --run before
caffeinate -i python3 -I -B -u "$ix/bench_sse.py" "$guide" --out "$work/sse-before.json" --run before
```

### 切り替えと再転送

ここからはモデルを常駐させた旧版を使う場合だけ。再起動でRAMのモデルと会話情報は消える。BIOS、USB、内蔵SSDへの書き込みなし。物理的に隔離した直結LANで、受信相手とページを検査しながら32.9 GBの重みを平文でRAMに送る。

```bash
make -j1 nuc-qwen4 NUC_RESTART_ESP="$work/esp"
img="$work/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$img" | cut -d' ' -f1)
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
python3 -I -B "$tt/switch_input.py" "$img" --sha256 "$sha" --index --check
python3 -I -B -u "$tt/vm_input.py" "$img" "$sha" "$work/vm" --index --old "$old/esp/EFI/BOOT/BOOTX64.EFI" > "$work/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$img" "$sha" "$work/boot.console" "$work/boot.log"
grep -Fx "Q4_INDEX_VM_OK both $sha" "$work/vm.log"
grep -Fx "Q4_VM_OK $sha" "$work/boot.log"
python3 -I -B -u "$tt/switch_input.py" "$img" --sha256 "$sha" --index --log "$work/board.log"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$work/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$work/transfer.log"
caffeinate -i python3 -I -B -u "$tt/resident.py"
```

### 新版で同じ入力を検査する

`before` で作成した参照ファイルが必要。追加の `boundary` は前回の測定と同じ入力で、旧版の失効を前提にした集計だけを新版用に分けた。`check_guide.py` は公開説明の状態を消去する。次の `standalone.py` はこの空の状態を確認してから測り、最後に公開説明だけを戻す。

```bash
caffeinate -i python3 -I -B -u "$ix/bench_index.py" "$guide" --out "$work/compare" --run after
caffeinate -i python3 -I -B -u "$an/probe.py" boundary --guide "$guide" --out "$work/boundary"
caffeinate -i python3 -I -B -u "$ix/bench_sse.py" "$guide" --out "$work/sse-after.json" --run after
caffeinate -i python3 -I -B -u "$tt/check_guide.py" "$guide" --out "$work/guidecheck" --mode 16-127 --clear-guide
caffeinate -i python3 -I -B -u "$ix/standalone.py" "$guide" --out "$work/standalone"
python3 -I -B "$ix/report_index.py" --from-runs "$work" --output "$work/board.json"
./nuc/NUC-Qwen4.command --status
```
