# Qwen2.5-Coder-3B の CPU 高速版

対象は NUC11PAHi3、4論理CPU、RAMに常駐する QW41 C（1,929,527,360バイト、CRC32 `1ef377ed`）。生成中の行列、先読み、検証はすべてCPUで行う。通常起動と過去の実験用GPU設定はそのまま使える。

## 実機での生成速度

同じNUCで Mac の `--code` を使い、各8問を4周ずつ交互に測定した。数値は表示トークン/秒。後ろ2組は学習・既出の評価と入力ID列が重ならない。

| 問題 | 従来の継続 | CPU高速の継続 | 改善 | 初回込みの従来 → CPU高速 |
|---|---:|---:|---:|---:|
| 既出の関数生成 | 24.04 | 28.18 | +17.23% | 16.31 → 18.40 |
| 未使用の関数生成 | 25.01 | 28.27 | +13.03% | 17.10 → 18.87 |
| 未使用の自由形式 | 24.19 | 26.24 | +8.49% | 18.68 → 20.10 |

192回答で表示と全予測の上位2候補のID・得点ビットが一致。Goの1問は両方式で上限に達した。生成コードの実行や正答率の評価は行っていない。[測定条件・生ログ・限界](../experiments/2026-12-29-nuc-3b-cpu-fast.md) に周ごと、問題ごとの比較を示した。

## Mac から使う

[LAN起動](README.md) と同じ直結、後述の補助重み入りEFI、現行のMacクライアントを使う。ほかのクライアントで待受中なら、そちらで `/detach` してから切り替える。

```sh
make cli
./nuc/NUC-3B-Fast.command --cpu-fast --check
./nuc/NUC-3B-Fast.command --cpu-fast --code
```

- `--check` は Mac 上のクライアントとモデルの検査。NUCに接続しない。一般の質問は `--code` を外す。1行ずつ独立した入力、上限192予測。モデルを保持して終了するときは `/detach`。
- 従来の設定は `./nuc/NUC-3B-Fast.command --code`。同時に2つを起動しない。CPU 高速版は `--gpu4` と併用できない。古いEFIで新しい設定が拒否されたら、計測条件を変えず明示的に停止する。
- LAN は平文でモデルと質問を運ぶ。専用の直結を使う。学習済みの提案器はEFIのビルド時に取り込み、モデルそのものは従来と同じ。すべての提案は3Bで検証する。生成されたコードを自動で実行しない。

## 有効になる処理

- 行列は起動CPUを含む4スレッドで処理する。各層の Attention では、別の物理コアにいる2スレッドが K/V を1グループずつ担当する。
- コード生成用の混合ヘッドと、指示中の関数宣言を使って次の候補を提案する。3Bが採択した候補だけを表示し、採択できなかった位置は3Bの選択に戻る。拡張閾値は従来の 80 / 70 / 70 を使う。
- 計算中に短いトークン応答の確認を待てる場合は処理を重ねる。応答の終了や診断に進む前に、保留中の送信を完了する。通信の速さは接続先やACKのタイミングにも左右される。

## ビルドに使う重み

[従来の3B教師・複数段の作成手順](../experiments/2026-12-28-nuc-3b-multistep.md) に従い `NUC_GUIDE3` と `NUC_STEP_HEADS`（旧320問の `records.bin` と既存各段）を絶対パスで設定しておく。Mac のMLX環境と3Bのトークナイザ・QW41本体が必要。以下はリポジトリのルートで実行する。外部ストレージ上に未使用の保存先を使う。

```bash
p=experiments/2026-12-29-nuc-3b-python-guide
w=build/nuc/3b-body-pair/python-guide
mkdir -p "$w"
export NUC_PYTRAIN="$(dirname "$NUC_STEP_HEADS")/python-guide-20261229"
python3 -I -B "$p/prompts.py" "$w/questions.json"
go run "$p/tokenize.go" "$w"
python3 -B "$p/teacher_python.py" "$w" "$NUC_PYTRAIN"
bash "$p/build.sh"
GOMAXPROCS=2 VECLIB_MAXIMUM_THREADS=1 "$w/trainer/fit" mix "$w/mix.bin"
export NUC_MIX_GUIDE="$PWD/$w/mix.bin"
shasum -a 256 "$NUC_MIX_GUIDE"
```

混合ヘッドは 823,296 バイト、SHA-256 は `1ee1b2ed02f9969f73698c289d67e0cda85011a179b1584f336eee9e41cf13b9`。[教師の記録](../experiments/2026-12-29-nuc-3b-python-guide/teacher.log) も照合する。

実験用EFI 30と同じ5本の検査には以下も行う。混合2段目のSHA-256は `b52e24115990870b465d7b73601a4d7d08686f54416b2c2844ab73115c7bc2ac`。訓練ログを書き出すため再現は別の作業コピーで行う。

```bash
bash experiments/2026-12-29-nuc-3b-depth/train.sh
export NUC_MIX_DEP2="$PWD/build/nuc/3b-body-pair/depth/dep2.bin"
shasum -a 256 "$NUC_MIX_DEP2"
make nuc-gpu-generate
```

最後のターゲットは署名付き再起動に対応したEFIを作る。名前にGPUを含むが、CPU版ではGPUセッションを初期化しない。マシンごとの公開鍵を埋め込むためEFI全体のハッシュは環境ごとに異なる。

## 検証

[実測条件と比較](../experiments/2026-12-29-nuc-3b-cpu-fast.md) を参照。保存済みの各試行はインターネット、NUC、モデル重みなしで再検査できる。Pythonのアサーションを有効にして実行する。

```sh
python3 -I -B experiments/2026-12-29-nuc-3b-cpu-rivals/test_receipts.py
python3 -I -B experiments/2026-12-29-nuc-3b-cpu-rivals/verify.py
python3 -I -B experiments/2026-12-29-nuc-3b-cpu-fast/test_terminal.py
for suite in warm coding final free; do
    python3 -I -B experiments/2026-12-29-nuc-3b-cpu-fast/terminal.py "$suite"
done
```

継続表示速度の分子からは先頭と終了用の予測を除く。最初の予測到着から最後の予測到着までを分母にする。質問送信から応答終了までを分母にした速度は別に報告する。転送や起動時間は含まない。
