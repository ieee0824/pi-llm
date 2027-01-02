# Qwen4の入力処理と最初のトークン

[仮説・検査条件・結果](../2027-01-01-nuc-qwen4-input.md) ／ [通常利用](../../nuc/QWEN4.md) ／ [前版と0.5Bの準備](../2027-01-01-nuc-qwen4-small-draft/README.md)

## 計測点

- `bench_input.py` は4スレッドの同一EFIで比較する。1つの要求を送信してからMacで先頭の **Q4 TOKEN** 行を読んだ時刻までが first_s。通信・保存点・先頭1位置の語彙投影を含む。全語彙を照合する先行試行は統計から外す。
- `bench_opencode.py` は実際のOpenCode、直結先のNUC、Macのutility先読みを使う。Aは4-0と逐次起動、Bは採用候補と逐次起動、Cは採用候補と並行起動。全条件でランチャーの接続維持・指示文・0.5B・会話設定は固定。プロファイルと作業場所は試行ごとに空の一時領域を使う。ツール実行の許可は与えない。
- chat/agentではHTTP処理開始から空でないSSE本文の書き込みまで、別途ランチャーの起動から標準出力で関数名が読めるまでを測る。sseではクライアントが送信を始めてから空白以外の本文を初めて読むまで、tuiでは疑似端末でEnterを送ってから先頭の数字列を観測するまでを測る。物理ディスプレイの描画は測定外。done_sは本文の符号化開始からNUCのDONE受信まで。

## 準備と検査

リポジトリ直下で実行。NUCへのクライアントは同時に1つ。別の利用者や会話保存点がある時は実行しない。生ログ、会話、鍵やモデルは公開用の集計に含めない。出力先は毎回新規。

```bash
set -euo pipefail
p=experiments/2026-12-29-nuc-qwen-moe
s=experiments/2026-12-29-nuc-qwen4-smp
tt=experiments/2027-01-01-nuc-qwen4-input
w=build/nuc/qwen-moe
to="$w/smp/input-replay"
stage=build/nuc/igpu-restart/loader21
keys="$HOME/Library/Application Support/pi-llm/lanboot"
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
mkdir -p "$to"
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --target-dir "$to/host" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
for file in "$p"/test_*.py "$s/test_terminal.py" "$tt"/test_*.py; do
  python3 -E -s -B "$file"
done
```

### small-draft1版または入力処理の第1版から更新する場合だけ

対応版とモデルが既にNUC上にあれば次節に進む。[既存の署名起動環境と仮想機](../2027-01-01-nuc-qwen4-spec/README.md)が前提。旧版のEFIは `$w/smp/small-draft1/esp/EFI/BOOT/BOOTX64.EFI`。vm_inputは旧→新の署名付き切り替え、Bochsの対応・非対応CPUと合成比較を検査する。switch_inputはモデル常駐・会話なしの指定旧版専用。実機の再起動でモデルが消えるため、先に外部SSD・マニフェストを照合し、切り替えと再転送が可能な時に限る。

第1版に更新済みなら、下の `vm_input.py` の引数に `--old "$w/smp/input1/esp/EFI/BOOT/BOOTX64.EFI"` を加える。起動元はSHA256で照合する。実機では最初に旧版の機能とモデル常駐を検査し、検査後に終了させる。USBの起動ファイル、内蔵SSD、BIOSの変更は不要。転送は隔離した直結LAN内で行う。

```bash
make -j1 nuc-qwen4 NUC_RESTART_ESP="$to/esp"
img="$to/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$img" | cut -d' ' -f1)
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
python3 -I -B "$tt/switch_input.py" "$img" --sha256 "$sha" --check
python3 -I -B -u "$tt/vm_input.py" "$img" "$sha" "$to/vm" > "$to/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$img" "$sha" "$to/boot.console" "$to/boot.log"
grep -Fx "Q4_INPUT_VM_OK both $sha" "$to/vm.log"
grep -Fx "Q4_VM_OK $sha" "$to/boot.log"
python3 -I -B -u "$tt/switch_input.py" "$img" --sha256 "$sha" --log "$to/board.log"
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$to/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$to/transfer.log"
caffeinate -i python3 -I -B -u "$tt/resident.py"
```

## 実機比較

`Q4 BATCH 幅 フラグ` は `mix4` と `nt-ar-bc-du16-tvfast` の4スレッド時にだけ適用。4-0が対照。幅は4・8・16。設定変更で保存点が失効する。後続の生成・候補検証は従来の幅と処理単位。幅16の入力でも再帰部分・注意は時系列順に評価し、最後の1位置は通常の語彙投影で予測する。

|フラグの値|有効にする処理|
|---:|---|
|1|既知の進捗行を計算単位でまとめて送る。復元済みの位置は最大64行ずつ送る。|
|2|状態を保護する1区間を最大512行・512 KiBに広げる。位置数を含めて制限する。|
|4|HCのRMSとゲート計算を4系列で処理する。|
|8|BF16行列の積を厳密に表せる区間で、FP64への積和をまとめる。条件から外れる行は元の計算に戻る。|
|16|対のない専門家にも既存の16行配置を使う。|
|32|Q8の整数補正を行間で使い回す。|
|64 または 128|同じ専門家を選んだ2入力で16行配置を共用する。64はバイト、128はワードを使い、同時指定は不可。|

`Q4 BATCH LAST` の6個は順に8位置の組数、16位置の組数、進捗送信回数、BF16高速処理数、専門家の追加配置を使った延べ位置数、整数補正の共用数。`Q4 PREFILL` の4位置の組数は引き続き4位置換算。`report_input.py` は1要求ずつ、計算回数・CPU状態復元・入出力の同一性・実行順を確認してから集計する。最初の1回で先頭の全語彙のFP32配列をバイト比較し、全予測の得点・経路をハッシュ照合する。通常試行は全予測の上位2件と得点ビット・終了を照合する。

```bash
python3 -I -B "$tt/bench_input.py" deque "$to/screen" --cold --rounds 4 --tokens 8
python3 -I -B "$tt/report_input.py" "$to/screen"
python3 -I -B "$tt/bench_input.py" deque "$to/duo" --cold --rounds 4 --tokens 8 --modes 4-0,16-63,16-127,16-191
python3 -I -B "$tt/bench_input.py" 2025B "$to/medium2" --raw "$w/smp/icpc1/raw" --cold --rounds 4 --tokens 8 --modes 4-0,16-63,16-127,16-191
python3 -I -B "$tt/report_input.py" "$to/duo" "$to/medium2" --select-pairs --out "$to/dual.json"
```

2025Bだけは以前の[ICPC評価](../2027-01-01-nuc-qwen4-icpc.md)のローカル入力が必要。`--raw "$w/smp/icpc1/raw"` を付ける。確認用の3入力やOpenCodeの評価はICPCデータなしで実行できる。

### 開発で選んだ条件を別の入力で確認

実機で選んだ条件は16-127。各比較内の順序、先頭までの時間、継続速度、進捗の送信、専門家の対、実行した処理数を記録する。毎回同じ会話内で初回、再送、追記を順に実行し、次の条件に移る前に会話用の保存を解放する。会話の識別子や入力・生成テキストは集計に含めない。

```bash
for name in gcd tickets sensors; do
  caffeinate -i python3 -I -B -u "$tt/bench_input.py" "$name" "$to/$name" --rounds 4 --tokens 16 --modes 4-0,16-127
done
python3 -I -B "$tt/report_input.py" "$to/gcd" "$to/tickets" "$to/sensors" --confirm 16-127 --out "$to/holdout.json"
```

## 固定のツール説明

会話の保存を使うOpenCode専用のランチャーで、組み込みのツール説明の先頭272位置が一致するかをMacとNUCの両方で検査する。照合する値は `probe_header.py` が2つの別の質問と固定文だけの符号化から確認する。最初の256位置で止めておくと、非常に短い質問でも256・272の2つの会話用保存点を残せる。要求ごとに本文は全体を渡し、履歴の切り捨ては行わない。

- `Q4 SESSION USE` の末尾に `GUIDE` を付けた要求が対象。完全一致、同じ計算設定、再帰・KVの位置が条件。この時点のEFIでは索引の有無も照合する。[次の版](../2027-01-02-nuc-qwen4-index-reuse/README.md)は常に会話の索引を保持し、短文と長文の間でも復元できる。会話の一致で256以上進める時はそちらを優先する。固定説明での復元は `reason=guide`、`skipped=256`。会話の共通長 `lcp` と区別する。
- 追加の保存点は1個、66,158,592バイト。保存に使う会話識別子はゼロに固定。会話用保存点の確保を優先する。同じ説明を使えない入力が来たら固定の保存点を捨てる。設定に合わない状態は復元しない。
- `Q4 GUIDE` の応答の末尾が1なら保存済み。`Q4 SESSION CLEAR` は個別の会話を解放する。`Q4 GUIDE CLEAR` は説明だけ、`Q4 PREFIX CLEAR` は説明と既存の16位置の固定文を解放する。RAMの上書き消去はしない。

### OpenCodeでの検査

[OpenCodeとヘルパーの準備](../../nuc/QWEN4.md#opencodeで05bを使う)を済ませ、`resident.py` の実行後と同じく固定16位置の再利用がオンで、会話もツール説明も未保存の状態から始める。ツール説明が既に保存されている場合だけ、下の `check_guide.py` に `--clear-guide` を加える。

```bash
python3 -I -B "$tt/probe_header.py" --out "$to/guide.txt"
caffeinate -i python3 -I -B -u "$tt/check_guide.py" "$to/guide.txt" --out "$to/guidecheck" --mode 16-127
for task in chat agent sse; do
  caffeinate -i python3 -I -B -u "$tt/bench_opencode.py" "$task" "$to/$task" --rounds 6
done
caffeinate -i python3 -I -B -u "$tt/bench_opencode.py" tui "$to/tui" --arms AC --rounds 2
python3 -I -B "$tt/report_opencode.py" "$to/chat" "$to/agent" "$to/sse" "$to/tui" --check-overlap --out "$to/opencode.json"
caffeinate -i python3 -I -B -u "$tt/bench_guide_cli.py" "$to/newcli"
```

最初の4比較は各条件の開始前に公開の固定情報も消す。`bench_guide_cli.py` だけは毎回OpenCodeの作業場所とプロファイルを変え、別の問いに対して直前の起動で作った固定文だけが使えるかを確認する。4問すべてで固定文なし・ありの両方を測る。
