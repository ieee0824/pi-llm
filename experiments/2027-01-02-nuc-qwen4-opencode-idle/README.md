# OpenCodeの表示と履歴処理の再現

[事前の計画・結果・制約](../2027-01-02-nuc-qwen4-opencode-idle.md)。Goのテスト用オーバーレイだけで計測する。専用のデバッグAPIは起動しない。前回の[テスト用コード](../2027-01-02-nuc-qwen4-opencode-bottleneck/_profile/)の公開プロンプト、スコアのハッシュ、NUC状態検査、端末入出力を共用する。直接のHTTPと実際の端末を区別した。

## 集計のみ

リポジトリのルートで実行する。Go 1.25以降のmacOS。NUC、重み、OpenCodeは不要。絶対パスの指定はテストの作業ディレクトリに依存しないため。

```sh
exp=experiments/2027-01-02-nuc-qwen4-opencode-idle
NUC_BENCH_ROOT="$PWD" go test -p 1 -overlay "$exp/overlay.json" \
  -count=1 -run '^TestIdleReport$' -v ./internal/nucq4/chat
```

- [board.jsonl](board.jsonl) は2条件の表示、2問×3組×2条件の事前処理、直後・処理中の割り込み。計16会話。
- [long.jsonl](long.jsonl) は過去の読み取り結果として3,730個の `pad ` を含め、初回の入力を4,096にした追加の3会話。
- [screen.jsonl](screen.jsonl) と [screen-repeat.jsonl](screen-repeat.jsonl) はそれぞれ実際のOpenCodeでの4会話。順に符号変化の一括・早期送信、隣接増加の準備なし・完了後。端末ではEnterから `def` または `func` が出た時点までを測る。モデル名の描画後1.2秒、貼り付けてからEnterまで0.45秒は含めない。
- [launcher.jsonl](launcher.jsonl) は通常のGo起動バイナリをテスト用のルートから別プロセスで起動した検査。語彙・先読みの補助プログラムだけを共有し、OpenCodeの設定と履歴は空から開始する。統計出力のため `NUC_SESSION_CACHE=2` を指定し、`NUC_IDLE_PREFILL` は未指定で動作を確認する。再実行時に初回の先読みが遅れると候補数の検査が失敗する。
- `hold` は対照として生成中の本文を終端でまとめてハンドラへ渡す。`stream` は通常の送信。どちらも同じ入力と未実行の通知を使う。`off` と `ready` は履歴準備の無効・完了後。`immediate` は終了直後、`during` は準備の1区間目を開始して約150 ms経過したところで次の質問を送る。
- HTTPの `first_prediction_s`、`first_content_s`、`def_s`、`total_s` の起点は各POSTの送信直前。`prep_s` は再符号化から処理終了まで。`steps[].overlap_s` は次のPOSTから準備の最終区間が応答確認を終えるまで。`tps` は終了記号を除く出力数から1を引き、最初の予測から終了記号までの秒数で割る。
- `input_sha` は全入力ID、`top2_sha` は終了記号を含む各予測の1位ID、2位ID、1位得点、2位得点をこの順に32ビット、リトルエンディアンで連結したSHA-256。得点は浮動小数点のビット列のまま。会話本文、入力トークン列、鍵、端末の生出力は保存しない。

## 実機で取り直す場合

[実機利用手順](../../nuc/QWEN4.md)どおりモデル、索引保持に対応するEFI、公開ガイド、Macの語彙と0.5Bの先読みを準備する。既存のOpenCodeや互換APIを閉じ、専用の直結LANで1件ずつ実行する。実機は空き状態で公開ガイドが常駐し、私用セッションが空のときだけ測定する。入力に実際のユーザーファイルを使わない。画面用の作業先は空の一時ディレクトリ。提案の許可も生成コードの実行もしない。1試行ごとに会話用状態を解放してCPUとモデルの状態を照合する。端末の検証にはPATH上のOpenCodeが必要。

```sh
set -eu
exp=experiments/2027-01-02-nuc-qwen4-opencode-idle
mkdir -p build/nuc/opencode-idle
run=$(mktemp -d build/nuc/opencode-idle/run.XXXXXX)
export NUC_BENCH_ROOT="$PWD" GOMAXPROCS=3 GOFLAGS=-buildvcs=false
go test -p 1 -overlay "$exp/overlay.json" -c -o "$run/verify" ./internal/nucq4/chat
"$run/verify" -test.run '^TestIdleFixture$' -test.v
./nuc/q4 --help
export NUC_BENCH_BOARD=direct
NUC_BENCH_OUTPUT="$PWD/$run/board.jsonl" caffeinate -i "$run/verify" -test.run '^TestIdleBoard$' -test.v -test.timeout 25m
NUC_BENCH_OUTPUT="$PWD/$run/long.jsonl" caffeinate -i "$run/verify" -test.run '^TestIdleLong$' -test.v -test.timeout 25m
for trial in screen screen-repeat; do
  NUC_BENCH_OUTPUT="$PWD/$run/$trial.jsonl" NUC_BENCH_TUI=loopback caffeinate -i "$run/verify" -test.run '^TestIdleScreen$' -test.v -test.timeout 25m
done
NUC_BENCH_OUTPUT="$PWD/$run/launcher.jsonl" NUC_BENCH_TUI=loopback caffeinate -i "$run/verify" -test.run '^TestIdleLauncher"$run" "$run/verify" -test.run '^TestIdleReport$' -test.v
```
 -test.v -test.timeout 5m
NUC_IDLE_DATA="$run" "$run/verify" -test.run '^TestIdleReport$' -test.v
```
