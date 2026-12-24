# Qwen2.5-Coder 0.5B Instruct を Pi Zero W で使う

対象は初代 Raspberry Pi Zero W（BCM2835、512 MiB）。[RAM更新に対応した開発用SD](DEVELOPMENT.md)と、MacからのUSBデータ接続が必要。SDには元のSarashinaを残す。PiにはLinuxもPythonも不要。

## 手元のビルドで始める

```sh
cd ~/Documents/ChatGPT/pi-llm
./build/pillm dev chat --qwen --ram --keep-open --reuse --length 128
```

手元の実機で初めてモデルを切り替えたときは、USB転送と検査で約6分27秒かかった。起動中のイメージとモデルが同じなら転送は0バイト。変わったときだけRAMを更新する。電源を切るとSD版に戻るので、もう一度同じコマンドを実行する。すでにQwenが動いていて更新したくないときは `--ram` を外す。転送・対話中は別のプロセスから同じUSBを開かない。

- `--keep-open` でUSB接続を保つ。各行は独立した質問。前の回答は次の質問には渡さない。
- 特に指定しなければ常に最高スコアのトークンを選ぶ。候補を変えてみたいときは `--sample` を付ける。表示したシードを `--sample=42` のように指定すると固定できる。どちらもモデルの転送や再学習は不要。
- `--reuse` は同じセッションの直前の質問と一致する冒頭のKVだけを再利用する。全く同じ質問でも最後の位置は再計算する。
- `/length 256` で生成上限の変更、`/quit` で終了。`--ram` 付きでは `/status`、`/plan`、`/reload` も使える。
- 通常は最初の質問でGPUを検査してから使う。GPUの誤差・応答の検査が通らない場合は処理を止める。ARMのみで実行するには `--cpu` を追加する。
- 質問の上限はNFC正規化後のUTF-8で16,384バイト。会話用の制御文を含む入力と生成上限の合計は4,096トークンまで。日本語1文字が複数トークンになる場合もある。
- `first` は入力処理から最初の出力までのPi内時間。`decode` は2番目以降の予測数をその区間の秒数で割った値。終了記号を含む。初回の転送とGPU照合は別計測。

たとえば `Goで整数を2倍にする関数を書いて。コードのみ。` と入力する。質問を送るときのオプションは質問文の前に書く。`--trace` で入力ID、出力ごとのIDとスコア、クロック、経過時間を記録できる。質問の内容を復元できるので、ログの取り扱いに注意する。

1回だけ質問する場合や、改行を含むソースコードを渡す場合は `ask` を使う。生成したプログラムは自動実行しない。

```sh
./build/pillm dev ask --qwen --length 64 'Write a C function that squares an int. Code only.'
./build/pillm dev ask --qwen --length 32 '次の関数の戻り値は？ 数字だけで答えて。
int f(void) {
    return 7 * 6;
}'
```

転送の見積もり、RAMへの転送、状態表示を個別に行う場合は次の通り。更新中に通信が切れても、Piが通電したままなら同じビルドで同じコマンドを再実行すると確認済みの位置から再開できる。

```sh
./build/pillm dev plan --qwen --if-changed
./build/pillm dev run --qwen --if-changed
./build/pillm dev status
```

Sarashinaの高速版へ戻す場合はUSB経由で次のコマンドを使う。元モデルはSDから読み取り、SDへの書き込みは行わない。

```sh
./build/pillm dev chat --kv-fast --ram --keep-open --reuse --length 128
```

## 変換とビルド

リポジトリ直下から実行する。Go、Apple Command Line Tools、LLVM、LLD、Rust nightly と rust-src の準備は[開発環境](DEVELOPMENT.md)と共通。CLIはCGO無効。変換時の較正にGoからMacのAccelerateを用いる。Piの計算はMacのBLASに依存しない。

```sh
export DEVELOPER_DIR=/Library/Developer/CommandLineTools
export PATH="/opt/homebrew/opt/llvm/bin:$PATH"
make qwen-fetch
make qwen-zero
make qwen-test
make qwen-sim-test
./build/pillm dev sim --qwen --trace --length 4 '1+1は？ 数字だけで答えて。'
```

`make qwen-sim-test` には qemu-system-arm が必要。SDやUSBを開かずに、ARM起動、重みの検査、長すぎる入力の拒否と再質問、終了記号、プレフィックスの再利用を確認する。QEMUの速度はPiの速度とは別に扱う。

手元にないファイルだけを[配布元](https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct/tree/ea3f2471cf1b1f0db85067f1ef93848e38e88c25)から取得する。0.5Bの重み・辞書・設定・ライセンス計6点のサイズとSHA-256を検査する。検査に失敗した既存ファイルは自動で上書きしない。すでにMacの比較で取得した場合は同じディレクトリを利用する。変換時にもモデルとトークナイザーのSHA-256を照合する。取得先は `build/asm-comparison/qwen-0.5b`、変換先は `build/qwen`。重みの再配布は行わない。原配布物のライセンスは取得先のLICENSEを参照。

`make qwen-compare` は独自の3方式を比較し、選択用のKLが一番小さい方式を出力する。`make qwen-zero` の標準は今回選んだC。比較後に別の方式を選んだ場合や `model.sfm` を作り直したときは、対応するヘッダーを含むよう `make qwen-kernel` を実行する。`make qwen-refine` は追加の2方式を比較し、`build/qwen/refinement` に記録する。起動するモデルは変わらない。照合方法と限界は[実験記録](../../experiments/2026-12-24-qwen-coder-zero.md)に記した。

## 実機で測った時間

Pi Zero W 1台で、上の英語の二乗関数を41トークンの入力として処理し、冒頭8トークンを生成。入力を使い回さず3回測り、初回と継続それぞれの中央値を取った。標準のCPU＋GPU版で最初まで6.09秒、続きが2.79トークン/秒だった。長さや内容でも変わる。実験用の `make qwen-kernel QW_FOLD=1` では続きが2.80だったが、短縮率が採用基準の1%に届かなかった。

標準では、同じ入力で複数の行列を計算するときにGPU用の入力を再利用する。1層ごとにgateの行列積を終えたあと、GPUがupの射影を計算する間にARMがgateのSiLUを計算する。ARM単独で計算する場合は2位置ずつ同じ4bitの重みを使う。

## 計算とメモリ

|項目|実装|
|---|---|
|重み|493,961,216個の行列要素を4bit、32個ごとにFP32倍率を1つ。正規化とbiasの71,552要素は元のBF16をFP32に拡張|
|ファイル|64バイトのヘッダー込み309,012,032 B。入出力を共有して1度だけ保存。USBローダーの先頭5バイトに続くQW41で専用配置を識別|
|推論|隠れ幅896、FFN 4864、24層、GQA 14対2、ヘッド幅64。Q/K/Vのbiasを加えた後にQ/Kを回転。入力は最大16位置ずつ、生成中は1位置ずつ進める|
|行列積|16行の各8係数を1本の64 Bラインに並べ、VideoCore IVの12基のQPUで読む。ARMも同じ配置で積和。Qwenの重みの全体展開は不要|
|KV|頭ごとにBF16で保持。24層 × 4,096位置 × KとV × 2ヘッド × 64要素 × 2 B = 48 MiB|
|USB|質問はUTF-8を16進表記で送る。語彙と結合表は起動イメージに内蔵。Pi側でBPEと復号を行い、分割されたUTF-8をMacでつないで表示。特殊トークン風の入力も本文として処理|
|生成|greedyまたは任意のサンプリング。151643または151645で終了。出力しないパディング行を除く|
|サンプリング|配布元の設定に合わせ、履歴全体の各IDに一度だけ反復ペナルティ1.05を適用。温度0.7、上位20個の中で累積確率0.8に達するまでを残す。乱数生成はPi独自。`TOKEN`行には選ばれたIDとそれ以外の最高候補を記録する|

本モデルはコード向けの小型モデルで、正しくないコードや事実と異なる回答も生成する。トークン一致の試験は実装の照合に使う。
