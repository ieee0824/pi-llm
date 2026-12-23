# 2,048 位置での KV 比較を再現する

[研究記録](../2026-12-23-sarashina-kv2048.md)の QEMU 用実験。Pi Zero W の CPU 経路上で、全層の KV を実際に詰めて読み出す。モデルは 290,107,570 B の同一ファイルを全条件で使う。USB、SD、QPU は使わない。QEMU の `kernel.img` は評価専用であり、実機起動用のファイルにコピーしない。

## 記録済みの結果

主比較は [Mac 16作品](results/mac-summary.csv) と [QEMU 1作品](results/qemu-summary.csv) で、それぞれ `range=late`、`ref=bf16` の行を見る。K8V7 の後半の正解数は Mac で 5,140 / 16,384、QEMU で 391 / 1,024。両方とも同じ環境の BF16 と同数。QEMU の区間推定欄は 1 作品のため空欄。[容量と照合用ハッシュ](results/qemu-manifest.csv)の `kv_total` は行の倍率と全層の管理情報を含む。60 MiB から差し引いた残りは `bytes_spare`。実際に読む層は [校正順位](results/sensitivity.csv) の `sel5` と `sel8` を参照する。

## 入力

- Apple Silicon Mac、Go と Accelerate、リポジトリの [Sarashina ビルド環境](../../ja/sarashina/README.md)を使う。FMatrix のリポジトリが隣の `../fmatrix` に必要。ビルド時にコミット `b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77` を参照する。ローカルの変更は取り込まない。
- [SFM2 と設定の用意](../../ja/sarashina/README.md) の通り `build/sarashina/mixed/iso-direct-vocab.sfm` と `build/sarashina/0.5b/{config.json,tokenizer.model}` を置く。3 ファイルの SHA-256 を検査する。推論は SFM2 の重みだけを使う。
- 青空文庫の [元の台帳](../../ja/hundred/manifest.json)を使う。手元に抽出済み本文があれば `build/hundred/books`、次に `build/prepare/hundred/books` を読む。用意する場合は [既存の手順](../../MIGRATION.md) で `make prepare-books`、ZIP が足りなければ `build/pillm prepare books --fetch`。台帳と異なる改訂版では同じ入力にならない。テキストの改行は残す。
- 以降はリポジトリのルートから実行する。生成物の保存先は `build/sarashina/kv2048`。生の ID、正解 ID、文脈、重みはそこにのみ置く。

## ビルド、単体試験、短い照合

```sh
e=experiments/2026-12-23-sarashina-kv2048
d="$PWD/build/sarashina/kv2048"
export VECLIB_MAXIMUM_THREADS=3
bash experiments/2026-12-22-sarashina-mixed/build.sh ../fmatrix kv2048
"$d/mix" kv-prep
cmp "$e/results/split.csv" "$d/split.csv"
bash "$e/arm.sh"
SARA_ASSETS="$d/assets" cargo test --locked --features kv-eval \
  --manifest-path ja/sarashina/Cargo.toml --target-dir "$d/target"
"$d/mix" kv-qemu cal0 16 k8v7
"$d/mix" kv-cal-check
KV_LOG="$d/qemu/cal0-0016-k8v7" \
  KV_MODEL="$PWD/build/sarashina/mixed/iso-direct-vocab.sfm" \
  SARA_ASSETS="$d/assets" cargo test --locked --release --features kv-eval \
  --manifest-path ja/sarashina/Cargo.toml --target-dir "$d/target" \
  exact_guest_log -- --ignored
```

`kv-prep` は台帳からの分割、トークナイズ、2,048 行の RoPE、SFM2 内の 339 タイルの検査用インデックスを作る。元の 1,024 用テーブルは上書きしない。`exact_guest_log` は同じ Rust の演算を Mac 上で再生し、予測 ID、上位と正解の FP32 ロジット、分母の FP64 ビット列まで検査する。Go の比較は Accelerate による別の演算経路。

## 校正

```sh
"$d/mix" kv-calibrate
cmp "$e/results/rank.json" "$d/rank.json"
"$d/mix" kv-sanity
```

1 層だけ V4 に替える 24 通りを、4 作品に対して独立に走らせる。変化しない手前の層だけを共有し、変更箇所から最終層まで再計算する。平均 NLL の差で昇順、同値は層番号順。環境差で順位が変わる場合、記録済みの組み合わせは [rank.json](results/rank.json) を参照する。

## QEMU 本試験

```sh
"$d/mix" kv-qemu eval0 2048 bf16 k8v7 k8v4 even8
"$d/mix" kv-qemu eval0 2048 sel8 k7v8 sel5 k8v8
```

上は直列。異なる方式を 1 つずつ別プロセスでも実行できる。1 回が時間単位になるため、対象だけを指定してもよい。同じ組み合わせを重ねて起動しない。測定中のログは `$d/qemu/*.log.part`。異常時はエラーで止め、成功時のみ `DONE n=2048 guards=ok` を確認して `.log` に確定する。新しい QEMU プロセスごとに重み・ビット数・トークン列をロードし、空のキャッシュから始める。

- `bf16` と `k8v8` は 60 MiB 超の比較用。全層同じ精度の `k8v7`、`k7v8`、`k8v4` と、K8 固定・一部 V4・残り V8 の `even8`、`sel8`、`sel5` を比較する。
- `raspi0` の ARM1176 で PL011 を使用。評価データは 20 MiB 番地、重みは 24 MiB 番地、KV は 304 MiB 番地から。比較用 BF16 に限り KV の終端が 384 MiB を超えるため、評価用イメージでは 432 MiB まで同一番地でマップする。候補の KV は 364 MiB 未満で終わる。アドレス空間の空きは消費量に含めない。
- 層ごとに K、V の順に配置し、各面の行は KV ヘッド → 時刻 → 80 成分。整数の 1 行には FP32 倍率 4 B と、リトルエンディアンで隙間なく詰めたコードを置く。復号値は (コード − 符号付き正上限) × 倍率。7 bit 行は 74 B で非整列の読み出しに対応。ARM の管理情報は 16 B × 24。バッファ両端の番兵は各 4 B の検査器具。全履歴の展開コピーは持たない。
- 16 入力ごとに全層を通し、102,400 語の全ロジットをまとめて計算する。バッチ内の未来位置はマスクし、正解は採点時に参照する。出力行 `P` は読んだ長さ、正解 ID、Top-1 ID、最大値と正解値の FP32 ビット、最大値を引いた指数の和の FP64 ビット。自然対数で NLL を復元する。`TIME` は Mac 上の経過秒。

## 作品を増やした比較と再集計

```sh
"$d/mix" kv-eval
"$d/mix" kv-probe check
"$d/mix" kv-probe
"$d/mix" kv-probe-report
"$d/mix" kv-cloze check
"$d/mix" kv-cloze
"$d/mix" kv-cloze-report
"$d/mix" kv-report all
```

- `kv-eval 0 2` のように作品の添字の半開区間も指定できる。`kv-report mac` は QEMU の実行中でも Mac 全作品の集計が可能。集計に必要なデータがない場合は停止する。計算結果は `$d/results`。本文と ID を含まない集計 CSV、校正記録、順位、分割とハッシュを [results](results/) に残す。
- Mac では SFM2 の重みを展開して FP32 行列演算を行う。KV も全要素に BF16 丸めと指定精度の量子化・復元を施し、復元後の値を次の層まで伝播させる。この実装の RSS は Pi の消費量に換算しない。
- `late` は 1,025〜2,048、`early` は 1〜1,024、`last256` は最後の 256 予測、`last1` は 2,048 個を読み終えた直後。いずれも teacher forcing。PPL 比は作品別 PPL の平均ではなく、全対象の平均 NLL の差を指数変換する。正解率の差はパーセントポイント。信頼区間は作品を対応付きで 10,000 回再抽出した昇順の 250 番目と 9,750 番目。QEMU 単独は 1 作品のため区間なし。
- `reset1024` は BF16 で前半を破棄し、後半の 1,024 入力を初期位置から読み直した対照。各時刻で 1,024 トークンを常に見られるスライディング窓とは異なる。補助の合言葉課題はチャット記号込みで 2,048 ID。答えだけを変えた 4 件の入力を位置ごとに作り、候補間での一致と自由な次トークン予測の一致を別に採点する。
- `kv-cloze` は「野菊の墓」を使う探索。数字は 1、2、3、4、姓は山田、佐藤、鈴木、田中の順で 1〜4 番。直答と書き出し指定の両方を測る。両方の課題で、集計時に各プロンプトを再生成して SHA-256 を照合し、選択肢間の全 6 ペアで記録と同じ方向に得点差が動いたかも数える。記録が切り捨てられたときは同一入力を 1 回だけ計算する。差が全て 0 であることも検査する。

## 照合と保存

集計時には短い検査と各 2,048 位置のログに記録されたイメージの SHA-256 を、手元の `kernel.img` と照合する。再ビルドした場合は計測時のバイナリを残しておく。入力の全バイト、全位置の正解、16 入力ごとの進捗、両端の番兵、行ごとの採点値と JSON の一致も検査する。長い列で Rust と ARM の演算を照合するには、短い照合の `KV_LOG` を次のように変える。

```sh
for plan in bf16 k8v7; do
  KV_LOG="$d/qemu/eval0-2048-$plan" \
    KV_MODEL="$PWD/build/sarashina/mixed/iso-direct-vocab.sfm" \
    SARA_ASSETS="$d/assets" cargo test --locked --release --features kv-eval \
    --manifest-path ja/sarashina/Cargo.toml --target-dir "$d/target" \
    exact_guest_log -- --ignored || break
done
```

本文のトークン列や ARM の生ログは `build` にだけ残す。補助課題の `probes.csv`、`digit-*.csv`、`surname-*.csv` には記録位置、正解・予測の選択肢番号、全語彙での 1 位の ID、候補のロジットと入力のハッシュを残す。最初の数字課題では 1〜4 の数字がそのまま選択肢番号で、保存時の列名 `answer_digit` と `top_digit` は現行の `answer_index` と `top_index` に対応する。
