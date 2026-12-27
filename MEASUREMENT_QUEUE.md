# Pi 実機計測を Mac で順番に実行する

Mac で `pillm queue worker` を1つ起動しておく。各調査は `queue run` で計測を投入し、自分の結果だけを待つ。同じ Mac ユーザーの端末・プロセス・worktree が Pi Zero W 1台の受付順を共有する。**RAM 更新から最後の idle 確認までが1ジョブ**。冷却中も別の調査は入らない。ビルド、QEMU、集計は並行してよい。

現在は開発用 USB ローダーの Qwen QW41 計測に対応する。[実機確認](experiments/2026-12-27-measurement-queue.md)では旧版を測定中に別の調査から調整版を投入し、約117秒の待機後に自動で切り替わった。両方の4問でイメージと参照ログが一致した。

## 最初の1件

[開発用 SD](ja/sarashina/DEVELOPMENT.md) で起動した Pi の USB データ端子を Mac につなぐ。手動の対話を終了し、[Qwen の重みと調整版](ja/sarashina/QWEN.md) を用意する。以下はすべてリポジトリのルートから実行する。

**端末1** で worker を起動し、`ready` が出たらそのままにする。調整版と重みが既にあればビルドは `make cli` だけでよい。

```sh
make cli qwen-trio-tuned
./build/pillm queue worker
```

**端末2** で [短文の設定ファイル](experiments/2026-12-27-measurement-queue/smoke.json) を渡す。別の端末からも同じ手順で投入できる。必要に応じてイメージとモデルが RAM に転送される。SD は書き換えない。

```sh
job=experiments/2026-12-27-measurement-queue/smoke.json
out=$(./build/pillm queue run "$job") && cat "$out/tuned/go.log"
```

`run` は `submit` と `wait` をまとめたもの。成功時の標準出力は結果ディレクトリの絶対パスのみ。ID、先行件数、工程、経過時間は標準エラーに出る。パスには空白があるので引用符で囲む。

### ID を受け取って後から待つ

```sh
job=experiments/2026-12-27-measurement-queue/smoke.json
id=$(./build/pillm queue submit --key tuned-dev-01 "$job") || exit $?
./build/pillm queue list
./build/pillm queue show "$id" --json
./build/pillm queue logs "$id"
out=$(./build/pillm queue wait "$id" --timeout 30m) && cat "$out/tuned/go.log"
```

- `submit` は ID だけを返す。`--key` は任意。同じキーで同じ内容を再投入すると完了済みでも同じ ID が返り、異なる入力は拒否される。意図的に再計測するならキーを変えるか省く。`run` と `submit` は `-` で標準入力からも JSON を読める。
- `list` は実行中と待機中を表示する。`AHEAD` は実行中を含む先行件数。`list --all --json` で履歴も取得できる。`show ID` は状態、時刻、失敗理由、保存先を、`logs ID` はその時点までの工程を表示する。いずれも USB に触れない。
- **待機中の Ctrl+C は待ち手だけを終了する。** 同じ ID を複数の端末で何度でも待てる。ジョブ自体を止めるときは `./build/pillm queue cancel "$id"` を使う。
- `wait` と `run` の終了値は成功 0、失敗 1、取消 3、結果不明 4、worker 停止・保留・応答なし 75、待ち手の期限切れ 124。**75 と 124 はジョブが残る**。ID を確認し、同じ `queue wait ID` で再接続する。worker 停止中も投入できる。

### 直接操作に戻す

worker は待機中も実機のロックを保持し、USB はジョブ間で閉じる。`dev`、`usb`、明示ポート、実機テストは同じロックを使い、競合するとポートを開く前に失敗する。`dev sim` や疑似端末は対象外。古いバイナリ・別ユーザー・外部のシリアル端末には効かないため、調査側の CLI も更新する。

| 操作 | 挙動 |
|---|---|
| worker の端末で Ctrl+C | 現在の1件が終了したら解放する。次回は `queue worker` で通常起動 |
| `./build/pillm queue pause` | 新規の取り出しを停止。`draining` から `paused` になったら手動の対話や保守ができる |
| `./build/pillm queue worker --resume` | 休止・保留の解除。USB の識別と `valid=true phase=idle` の確認に成功した場合だけ再開 |

## ジョブの書き方

通常は1イメージ・1巡で次に譲る。対照と候補を続けて測る必要がある場合は同じ `blocks` に順番に入れる。相対パスは **投入コマンドの作業ディレクトリ** が基準。以下はウォームアップ後に補正なしと補正ありを比べる例。

```json
{
  "version": 1,
  "kind": "dev-measure",
  "name": "tuned-dev",
  "start_within": "2h",
  "run_timeout": "45m",
  "blocks": [{
    "name": "tuned",
    "kernel": "build/qwen-trio-tuned/boot/kernel.img",
    "model": "build/qwen/boot/model.sfm",
    "activation": "if-changed",
    "warmup": {"prompt": "1", "length": 2},
    "questions": [
      {"id": "1-A", "prompt": "Goで整数を2倍する関数を書いて。", "length": 256},
      {"id": "1-D", "prompt": "Goで整数を2倍する関数を書いて。", "length": 256,
       "repeat_penalty": "1.20", "repeat_ngram": 4}
    ]
  }]
}
```

| 項目 | 実行時の意味 |
|---|---|
| `start_within` | 任意。受付から開始までの有効期間。期限切れの未着手ジョブは USB を開かず失敗する |
| `run_timeout` | 必須。開始からの実行予算。転送、ウォームアップ、計測、冷却を含む。順番待ちや `wait --timeout` は別 |
| `activation: "if-changed"` | RAM 上のイメージ、モデル、配置が一致すれば再利用し、必要なときだけ更新する |
| `activation: "reload"` | 同じイメージでも再起動する。`require_resident_model: true` を併記すると、指定モデルが常駐していなければ転送前に失敗する |
| `activation: "require"` | 指定した組が RAM で有効な場合だけ計測する。更新しない |
| `kernel_sha256`、`model_sha256` | 任意。投入時のファイルが事前に決めた SHA-256 と一致するか検査する |
| `warmup`、`questions` | ウォームアップは任意で ID なし。各質問は `id`、`prompt`、`length` を指定する。`reference` に比較対象のトレースを指定できる |
| `repeat_penalty`、`repeat_ngram` | 反復補正の係数は文字列で1.00〜2.00。補正時は1個または4個の並びが指定できる。既定は補正なしの greedy 生成 |

ブロック名、質問 ID、キーは英数字で始め、英数字・`-`・`_` の96文字以内。ブロック名はジョブ内、質問 ID はブロック内で大文字と小文字を区別せず一意にする。質問 ID の `warm`、`boot`、`plan` は予約済み。JSON は最大16 MiB。質問は正規化後の UTF-8 で16,384バイトまで、長さは1〜4,066。実際には入力と制御トークンも含めて4,096位置に収める。未対応の版や項目は拒否する。シェルコマンドや対話は実行しない。

### 既存の Qwen 計測

[15トークン/秒を目指した比較手順](experiments/2026-12-26-qwen-15tps-plan/README.md#実機を使うとき)の [board.sh](experiments/2026-12-26-qwen-15tps-plan/board.sh) は従来の引数で1巡を投入し、完了後に集計用の形式で回収する。`--prepare` を先頭に付けると入力検査と `job.json` の作成まで。途中で待機を終えたら `bash "$p/board.sh" --collect "$out"` で `queue.id` を使って回収できる。

[投入側](experiments/2026-12-26-qwen-15tps-plan/board-job.go) が問題順、比較ログ、試行番号、イメージと重みのハッシュを固定する。最終試行は重みの再転送を禁止し、起動イメージを毎回再送する。通常は回答終了時に75℃以上で18秒、77℃以上で30秒休止する。最終試行・単価測定では72℃以上で18秒、75℃以上で30秒、77℃以上で45秒。長文試行では最低45秒、72℃以上で75秒、75℃以上で110秒。すべて79℃以上で停止する。

## 実機処理と保存

1. [受付処理](internal/piqueue/request.go) がカーネル・モデル・比較ログを変更されない専用コピーに固定する。同じ SHA-256 の実体は共有し、コピー中に変化した入力は拒否する。受付後に元のビルド先を上書きしても測定内容は変わらない。
2. [状態管理](internal/piqueue/store.go) がロック下でキーと連番を確定し、受付順に `queued` として公開する。この確定順が FIFO。未公開のディレクトリは実行しない。長いコピー、転送や計測中に状態のロックを保持しない。
3. [worker](internal/piqueue/worker.go) は先頭を `running` にして固定した入力を再検証する。[実機処理](cmd/pillm/queue_device.go) は VID/PID とシリアル番号 `PILLM1` に一致する1台を自動選択。状態確認、転送計画、必要な RAM 更新、GPU 検査、質問、冷却、終了確認まで同じ接続を使う。
4. [各質問の直前](cmd/pillm/dev_ask.go)にもイメージとモデルを照合する。[回答検査](cmd/pillm/queue_trace.go) は `STATS` と `RESULT`、生成終了条件、設定値、温度、電源、クロックを確認する。参照ログを指定した場合は入力、各位置の上位2候補と両得点、EOS、本文も照合する。入力の再利用は行わない。
5. USB を閉じ、結果を保存してから状態を確定する。次の処理に待ち手の応答は不要。待ち手は0.5秒ごとに Mac 上の状態だけを確認する。

保存先は `~/Library/Application Support/pi-llm/queue/PILLM1/`。同じユーザー専用で、ジョブ履歴や入力を自動削除しない。モデルの初回コピーは約309 MB。プロンプトと出力も残る。

```text
device.lock        worker または直接操作が保持する実機の排他ロック
state.lock         短時間のキュー更新用ロック
state.json         次の連番、キー、受付順、状態、停止理由の正本
objects/<sha256>   受付時に固定したイメージ、モデル、比較用データ
jobs/<id>/         request.json、events.log、result.json、ブロック別の結果
```

実行したジョブの `result.json` には入力ダイジェスト、worker のバイナリの SHA-256、受付・開始・終了時刻、各工程の所要時間を残す。各ブロックの `source.txt`、`plan.log`、`boot.log`、`current.txt`、`before.txt`、`order.txt`、質問別の `.log`、`after.txt` を読むと転送量と処理順を追える。待ち時間や冷却時間は Pi の `first_us`、`decode_us` に加えない。未着手の取消・期限切れや異常終了では結果が揃わないことがある。**集計に渡すのは `queue wait` が成功した結果だけ**。

## 途中で止まった場合

| 事象 | ジョブと後続の扱い |
|---|---|
| 未開始で取消・開始期限超過 | `cancelled` または `failed(start_deadline)`。実機を使わず次へ |
| 実行中の取消・実行予算超過 | 進行中の転送と起動、または1問の応答を完結させ、新しい質問を送らない。必要な冷却と idle 確認後に `cancelled` または `failed(run_timeout)` |
| 入力の破損、事前条件の不一致、比較不一致 | `failed`。残りのブロックを打ち切る。実機未使用または正常な idle 確認済みなら次へ |
| USB 切断、応答欠落、未完の転送、温度・電源・GPU 異常 | `blocked` で worker を停止。完了が不明なら `interrupted`、明確な異常終了なら `failed`。途中ログを保存する |
| worker が異常終了 | 次の起動時に `running` が残っていれば `interrupted` として `blocked` にし、いったん終了する。結果ファイルがあっても自動再送しない。未着手の列は保持する |

`blocked` では `queue show ID` と `queue logs ID`、[RAM 更新の復旧手順](ja/sarashina/DEVELOPMENT.md#途中で止まった場合)を確認する。必要な復旧を行ってから `./build/pillm queue worker --resume` で後続を再開する。送信済みか不明な質問の再試行は、新しいジョブとして明示的に行う。

[固定ファイルの flock](internal/piqueue/lock_unix.go) が排他の根拠。worker は5秒ごとに生存時刻を更新し、30秒を超えると `unresponsive` と表示される。時刻だけでは所有権を移さない。状態と結果は同じファイルシステムで一時ファイルへの書き込み、同期、rename の順に公開する。破損した状態を空の列として再初期化しない。
