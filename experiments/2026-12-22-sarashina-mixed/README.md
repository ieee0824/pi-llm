# Sarashina2.2 の層別4bit量子化を再現する

[研究記録](../2026-12-22-sarashina-mixed.md)に仮説、関連研究、判定基準、実測結果をまとめた。Mac用の実験で、Piのファームウェアは変更しない。

## 必要なもの

- Apple Silicon Mac、Go 1.27.5で確認。cgo と Accelerate を使う。Command Line Tools の clang が必要。
- pi-llm の隣に [FMatrix](https://github.com/ieee0824/fmatrix) の Git リポジトリを置く。ビルドは b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77 を一時ディレクトリに展開する。FMatrix の作業ツリーには書き込まない。
- [SB Intuitions の重み](https://huggingface.co/sbintuitions/sarashina2.2-0.5b-instruct-v0.1/tree/e4b9aacc3f644893d0179847946ef6c58d868f29)の[9ファイル](../2026-12-22-sarashina-fmatrix/0.5b/SHA256SUMS)を `build/sarashina/0.5b` に用意する。前回の取得スクリプトを使うと1Bもダウンロードする。今回は0.5Bのファイルのみ使用。
- [ELYZA-tasks-100](https://huggingface.co/datasets/elyza/ELYZA-tasks-100/tree/240fc800c4695d86ce0f32a713e199cd2ba66ab6) は ELYZA, Inc. による [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) のデータ。取得用の [fetch.sh](fetch.sh) がリビジョンを固定して検査する。参照回答をトークン化し、各位置を順に与えた。元の回答、トークン列、ロジットはローカルの build 以下のみに置く。

## 実行順

リポジトリのルートから実行する。各ステージは同じ出力先を使う。長時間の測定なので、一段ずつ進めてもよい。重み、候補、参照ロジットには数十GBの空き容量を用意する。

```bash
d=experiments/2026-12-22-sarashina-mixed
bash "$d/run.sh" inputs
bash "$d/run.sh" prepare
bash "$d/run.sh" calibrate
bash "$d/run.sh" screen
bash "$d/run.sh" extended
bash "$d/run.sh" freeze
bash "$d/run.sh" confirm
bash "$d/run.sh" results
bash "$d/run.sh" memory
bash "$d/run.sh" audit
bash "$d/run.sh" samples
bash "$d/run.sh" extend
bash "$d/run.sh" export
```

- 前回の0.5Bの圧縮ファイルがそろっている場合は inputs を省ける。prepare は4つの追加幅と参考条件448の生成を含む。各幅の圧縮元のハッシュは前回の検査表、sweep.csv、extra.csv、near.csv にある。
- calibrate は20問を使う。scan は完了した層を `build/sarashina/mixed/scan` に残し、再実行時に読み直す。重み・実装・校正データを変更した場合は別の作業ディレクトリを使うこと。
- screen と extended は同じ40問を使う。freeze はKLで選び、派生2条件を作り、モデルのハッシュと確認候補の名前を保存する。confirm が初めて100問にモデルを適用する。results は再推論せず CSV を再集計する。
- export は評価表と配分の記録をこのディレクトリの results に書き出す。保存済みの結果を維持したい場合は省略する。
- audit は確認用100問を再利用した数値検査。128トークンずつBF16でKVを保存する経路を確かめる。推論の重みと採用する配分はここで変更しない。
- samples で最大32トークンまで生成する。extend は打ち切りの影響を見る補足検査で、64トークンまで再実行し、前半の一致を確認する。
- 実行ログの `max_rss_bytes` は macOS の getrusage で終了直前までに観測したプロセスの最大常駐バイト数。多数の問題を処理する confirm と examples ではCPU時間を抑えるため全層をFP32に展開する。圧縮重みを扱うときの測定は別プロセスの memory を使う。

## 測定済みの配分を使う

長い探索をやり直さずに圧縮版を再作成する場合は inputs と prepare の後に、保存した配分だけを読み込める。元モデルや大きな候補はGitに入れない。

```bash
d=experiments/2026-12-22-sarashina-mixed
b=build/sarashina/mixed
winner=$(sed -n 's/^winner=//p' "$d/results/selection.txt")
mkdir -p "$b/plans"
cp "$d/results/plans/"*.json "$b/plans/"
"$b/mix" write "$winner" "small-$winner"
"$b/mix" bundle "small-$winner"
```

`write` は各候補の対応するフレームを抜き出して連結し、再度開いて全フレームを原本と照合する。`bundle` は圧縮した重みと辞書、設定、ライセンスを tar にまとめ、取り出した全7ファイルのハッシュを再照合する。実行ファイルは別。展開した `package` に元のBF16重みは必要ない。

```bash
b=build/sarashina/mixed
"$b/mix" ask "$b/package" 32 '日本で一番高い山の名前を教えてください。'
"$b/mix" ask-compact "$b/package" 8 '日本で一番高い山の名前を教えてください。'
```

数値は最大生成トークン数。両方とも最も確率が高いトークンを選ぶ。`ask` はFP32で計算し、`ask-compact` は各ステップで圧縮ファイルをRAMから順次復号し、KVをBF16で保持する。後者は復号に時間を要する。丸めによって第一候補が変わる場合がある。このトークナイザは当該モデル専用で、制御用の特殊トークンを入力する機能はない。

## 保存形式

SFM2 はこの実験用のコンテナ。元の FMatrix が直接認識する形式ではない。先頭は ASCII の SFM2、1バイトの識別子100、4バイトの索引長、元の safetensors のJSON索引。数値はリトルエンディアン。索引を元データのオフセット順に並べ、各行列を最大4096行×4096列に分け、行方向を外側にして順に格納する。

各フレームは符号列の長さを示す4バイト、共有幅を示す符号付き2バイト、本体の順。幅0は正規化係数のBF16、−1はタイル内の行全体で1個の倍率。その他は同じ行で左から指定個数ごとに区切り、末尾の余りにも独立した倍率を持つ。量子化フレームは整数コード、絶対最大値の下位バイト、上位バイトの3本のrANS列を連結する。[エンコードと復号](../2026-12-22-sarashina-fmatrix/src/entropy.go)・[幅を切り替える読込処理](src/bank.go)・[32行ごとの復号](src/compact.go)を参照。

入力埋め込みと出力はそれぞれ102,400行×1,280列なので25区間ずつ。層内の down は幅4,480を4,096列と384列に分ける。行単位の指定でもこの境界を越えない。保存表は層と区間が0始まり。図では層を1から24、語彙区間を1から25と表記する。
