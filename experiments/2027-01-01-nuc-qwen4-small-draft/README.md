# 小型モデルでQwen4の候補を作る

[実験計画と結果](../2027-01-01-nuc-qwen4-small-draft.md)・[従来の先読み](../2027-01-01-nuc-qwen4-spec/README.md)・[NUCの準備](../../nuc/QWEN4.md)

Macで Qwen2.5-Coder-0.5B-Instruct を動かし、NUC は候補の採否を含む全位置を Qwen4-35B-A3B で計算する。通常の ASK は変更しない。後続の [OpenCode 専用ランチャー](../../nuc/QWEN4.md#opencodeで05bを使う) でもこのヘルパーとモデルを使用する。外部の推論APIは使わない。

## Macの準備

リポジトリ直下で Bash を使用する。従来と同じ Qwen4 の語彙ファイル、reference、Homebrew の llama.cpp と ggml を使用。既存の Hugging Face 形式の0.5B（単一 BF16 safetensors）から新規フォルダに変換する。作成済みなら変換と量子化を飛ばす。

```bash
set -euo pipefail
a=experiments/2027-01-01-nuc-qwen4-small-draft
w=build/nuc/qwen-moe
sd="$w/smp/small-draft1"
helper="$w/draft"
coder=/Volumes/Cache/AI-Models/Qwen2.5-Coder-0.5B-Instruct
conv="$coder/small-draft1"
model="$conv/coder-q4_0.gguf"
mkdir -p "$sd"
mkdir "$conv"
python3 -I -B "$a/convert_coder.py" "$coder/original" "$conv/coder-bf16.gguf"
llama-quantize "$conv/coder-bf16.gguf" "$model" Q4_0
clang++ -std=c++17 -O3 -Wall -Wextra -Werror \
  -isystem /opt/homebrew/opt/llama.cpp/include -isystem /opt/homebrew/opt/ggml/include \
  "$a/draft.cpp" -L/opt/homebrew/opt/llama.cpp/lib -L/opt/homebrew/opt/ggml/lib \
  -Wl,-rpath,/opt/homebrew/opt/ggml/lib -lllama -lggml -lggml-base \
  -framework Accelerate -o "$helper"
python3 -I -B "$a/bench_small.py" --offline
for test in "$a"/test_*.py; do python3 -I -B "$test"; done
```

## 実機への導入

[前版の検査と署名付き切り替え](../2027-01-01-nuc-qwen4-spec/README.md)の環境変数と検査手順を使う。旧版は spec1。直結先で利用中のクライアントや会話がないことを確認する。再起動で常駐データが消えるため、導入済みなら再起動・転送は不要。テストごとに新しい出力先を使う。

```bash
make -j1 nuc-qwen4 NUC_RESTART_ESP="$sd/esp"
sdimg="$sd/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$sdimg" | cut -d' ' -f1)
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
python3 -I -B "$a/switch_small.py" "$sdimg" --sha256 "$sha" --check
python3 -I -B -u "$a/vm_small.py" "$sdimg" "$sha" "$sd/vm" | tee "$sd/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$sdimg" "$sha" "$sd/boot.console" "$sd/boot.log"
grep -Fx "Q4_SMALL_VM_OK both $sha" "$sd/vm.log"
grep -Fx "Q4_VM_OK $sha" "$sd/boot.log"
python3 -I -B -u "$a/switch_small.py" "$sdimg" --sha256 "$sha" --log "$sd/board.log"
python3 -I -B -u "$p/measure.py" transfer "$sd/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$sd/transfer.log"
```

## 使い方

```bash
python3 -I -B "$a/small.py" --helper "$helper" --model "$model" --policy pipeline --limit 128 \
  "Write a Python function that splits a list into chunks. Code only."
```

- Q4 DRAFT の応答が Q4 DRAFT 1 3 のときだけ、4スレッドの mix4 に Q4 DRAFT ASK を送る。先読み方式はその1回だけで、SPEC の設定値は維持する。
- 初回は通常生成。以後 Q4 DRAFT pos remaining に対して Q4 OFFER pos と候補 0・1・3 個で返す。長さ・位置・語彙・残予算を検査する。壊れた通信は中断する。提案器の例外では残りを空の候補で完了させてからエラーを通知する。
- 小型モデルには質問末尾最大512トークン（変換後最大2,048）とその時点の確定出力を与える。対応しない入力はバイト単位に分割する。候補は通常語彙同士のバイト列が一致するものだけを変換する。常に最初の不一致以降の未確定履歴を破棄する。
- pair は最大1案、eager は最大3案。select は確信度0.80未満でその候補から先を見送る。2案のときは1案にする。検証中は小型モデルが続きも計算し、確定した接頭辞が一致する部分だけを再利用する。
- pipeline は確認済みの接頭辞に対応する候補が既にある場合に限り、select と同じ閾値で送る。hybrid は信頼度0.90に絞り、不一致のときだけ1案の再計算を待つ。どちらも直前の候補作成がまだ終わらなければ逐次生成で進める。これらはホスト側の方式で、EFI の診断モード4・5とは独立。

## 比較

各要求の小型モデルは新しいプロセス。全語彙と経路を監査した後、監査なしで往復する。主指標の tps は初回受信から最終受信までの継続速度。wall_tps はヘルパーの起動から入力処理・終了まで含めた表示トークン数毎秒。入力チェックポイントを使い、最初の監査だけが全入力を計算する。コールド入力の比較には --cold を指定する。

```bash
function measure_draft() {
    local task=$1
    shift
    caffeinate -i python3 -I -B -u "$a/bench_small.py" "$task" "$sd/bench" \
      --helper "$helper" --model "$model" "$@"
}
measure_draft smoke --tokens 12 --modes off,pair,eager,select --audit-only
measure_draft jp --tokens 128 --rounds 2 --modes off,eager,select,pair
measure_draft code --tokens 128 --rounds 2 --modes off,select
measure_draft jp --tokens 128 --rounds 2 --trial 2 --modes off,select,pipeline,hybrid
measure_draft anagrams --tokens 128 --rounds 2 --modes off,pipeline
measure_draft code --tokens 128 --rounds 2 --trial 2 --modes off,pipeline
python3 -I -B "$a/analyze_small.py" "$sd/bench"/*/run.json > "$sd/samples.json"
```

各実行の run.json は集計前のローカル記録。集計では前後のCPU状態、試行順、上位2件・得点・経路のダイジェスト、両側の提案数、Q8の所要時間の合計を再検査する。生の入力・出力・スコアを集計に含めない。

branch は pipeline を元に、すべての提案が採択された場合のボーナス位置で確率が0.90未満のとき、2位からの続きも用意する。IFや関数名などの特定パターンを決め打ちしない。確定列が候補の途中で分かれたら、その回の提案を見送る。実機ではここから第2候補対応のヘルパーに更新した。

```bash
measure_draft anagrams --tokens 128 --rounds 2 --trial 2 --modes off,pipeline,branch
measure_draft csv --tokens 128 --rounds 2 --modes off,pipeline
measure_draft jp --tokens 400 --rounds 2 --trial 3 --modes off,pipeline
python3 -I -B "$a/analyze_small.py" "$sd/bench"/*/run.json > "$sd/samples.json"
```

1.5B は同じ変換手順で、coder を /Volumes/Cache/AI-Models/Qwen2.5-Coder-1.5B-Instruct に替えて別の出力を作る。small.py では --model にそのGGUFを指定し --policy pipeline を使う。比較スクリプトの large はこの指定を表す。0.5B用の model 変数は維持する。

```bash
bigmodel=/Volumes/Cache/AI-Models/Qwen2.5-Coder-1.5B-Instruct/small-draft1/coder-q4_0.gguf
measure_draft code --tokens 128 --rounds 2 --trial 3 --larger-model "$bigmodel" --modes off,pipeline,large
measure_draft code --tokens 128 --rounds 2 --trial 4 --modes off,pipeline,utility
best=$(python3 -I -B -c 'import json,sys; s=json.load(open(sys.argv[1]))["summary"]; print(max(("pipeline","utility"), key=lambda mode:s[mode]["tps"]["median"]))' "$sd/bench/code-t4/run.json")
measure_draft brackets --tokens 128 --rounds 2 --modes "off,$best"
python3 -I -B "$a/analyze_small.py" "$sd/bench"/*/run.json > "$sd/samples.json"
```

utility は pipeline の候補に対し、0・1・3案それぞれで確定するトークン数の予測値を検証時間の推定値で割って比較する。検証費用の推定に使った実測は analyze_small.py の fit_costs に明記している。新しい試行の結果からパラメータを更新する処理はない。個々のプロンプトとモデルの相性で採択率や速度は変わる。
