# NUCの入力・生成・表示の計測

[研究記録と結論](../2027-01-02-nuc-qwen4-after-input.md)の再集計用。基準は pi-llm 567ff65。

## 保存済みデータの確認

リポジトリのルートで実行。Python 3.15.3で確認。標準ライブラリのみを使い、OpenCodeの起動、ダウンロード、実機接続は行わない。

```bash
an=experiments/2027-01-02-nuc-qwen4-after-input
python3 -I -B "$an/test_diagnose.py"
python3 -I -B "$an/diagnose.py"
python3 -I -B "$an/diagnose.py" --json
```

- `pr66.json` は[前の測定](../2027-01-01-nuc-qwen4-input/README.md)の公開集計に含まれなかった数値を含む。監査を除いた16-127の36要求、OpenCodeはC条件を抽出。異なる質問での公開説明の再利用は前の `guide-cli.json` を直接読む。
- `board.json` は今回の合成入力の計測値。モデルへの入力、応答本文、会話ID、LANの通信ログを含めない。実行環境が変わると所要時間も変わる。
- `--json` の集計配列は原則として中央値・最小・最大。初回はms、継続はms/確定予測、`*_pct` は%、`predictions_s` は毎秒の確定予測数。クライアント時刻は秒。各 `seeds` は保存予定位置・再利用数・復元理由・初回ms。各 `sensitivity` は他区間一定で対象の時間を20%削減した算術試算などを含む。
- `first` には語彙投影を1回含む。`post` の `vocab` など6項目と `within_q8_prep` はいずれもQ8の内数。 `score_select` は `score` と `select` の合計。`skip_span` は計時外に含まれる。 `wall` はモデル内とモデル外の和。集計前の1要求内で各区間の加算を検査する。

## 実機で同条件を繰り返す場合

[入力処理の測定環境](../2027-01-01-nuc-qwen4-input/README.md)を使う。NUCで同じEFIと491ページが常駐し、CPUは4スレッド、BATCH 16 127、QSA 7、OPT 2 770000、SPEC 0。短文用の固定説明を保持し、個別会話は空であること。固定説明には前回の7ツールのテンプレートが必要で、異なるものは実行前に拒否する。実際の測定に使ったファイルは前回の測定先の `guide.txt`。リポジトリ外の生ログは再集計に不要。

以下は1台を占有するので、利用中のクライアントがない場合に限り、1系列ずつ実行する。手元の環境の例を示す。異常終了時は `run.partial` を確認し、同じASKを自動で再送しない。入力はプログラムで生成した数値と指示だけで、モデルの出力を実行しない。 `--out` や `--measure` の指定がなければ実機に接続しない。

```bash
set -eu
an=experiments/2027-01-02-nuc-qwen4-after-input
prev=experiments/2027-01-01-nuc-qwen4-input
base=build/nuc/qwen-moe
data="$base/smp/after-input-replay"
guide="$base/smp/input2/guide.txt"
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$base/rounding/math.bin"
mkdir -m 700 "$data"
# 同じOpenCodeがあり固定説明を取り直す場合のみ、一時プロファイルで再生成する
if ! test -f "$guide"; then
  guide="$data/guide.txt"
  python3 -I -B "$prev/probe_header.py" --out "$guide"
fi
for task in boundary inventory calendar; do
  python3 -I -B "$an/probe.py" "$task" --guide "$guide"
done
```

実機ジョブごとにクライアントの有無を再確認する。 `link.py` は推論を行わず、接続を閉じるところから再受理までを測る。 `paired.py` は[0.5Bのセットアップ](../2027-01-01-nuc-qwen4-small-draft/README.md)も必要。空の会話で始め、長文系列の最後に短文用の固定説明を再構築する。テスト会話を解放してDETACHする。

```bash
idle_nuc_client() {
  if pgrep -f '[o]pencode_nuc.py|[N]UC-OpenCode.command|[t]erminal.py .*--(chat|serve)' ||
     lsof -nP -iTCP:24041 -iTCP:24042; then
    echo "NUC client active" >&2
    return 1
  fi
}
for task in boundary inventory calendar; do
  idle_nuc_client
  caffeinate -i python3 -I -B -u "$an/probe.py" "$task" --guide "$guide" --out "$data/$task"
  if test "$task" = inventory; then
    idle_nuc_client
    python3 -I -B "$an/link.py" "$data/link.json"
  fi
done
for task in inventory calendar; do
  idle_nuc_client
  caffeinate -i python3 -I -B -u "$an/paired.py" "$task" "$guide" "$data" --measure
done
```

Mac側の対照試験は専用の仮プロファイルでOpenCode 2.5.1を実行。ローカルのHTTPサーバーを使い、NUC照会と推論を模擬する。実験時は在庫表の実機測定中に別のMacプロセスから順に実行し、NUCには接続しなかった。

```bash
python3 -I -B "$an/display.py" "$data/display.json"
python3 -I -B "$an/display.py" "$data/chunks.json" --chunks
python3 -I -B "$an/extract.py" "$data" "$data/board.json" --board
cp "$an/pr66.json" "$data/pr66.json"
python3 -I -B "$an/diagnose.py" --data "$data"
```

前回の測定原本が手元にある場合は次の手順で再照合できる。公開済みの `holdout.json` と `opencode.json` にある項目を再生成して完全一致を検査し、その後で追加の数値を抽出する。

```bash
python3 -I -B "$an/extract.py" "$base/smp/input2" "$data/pr66-replay.json"
cmp "$an/pr66.json" "$data/pr66-replay.json"
```
