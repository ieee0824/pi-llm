# 二文字の名前を使った授受問題の再現

[主実験と判定基準](../2026-12-21-yamanote-names.md)・[初字のマスク](../2026-12-21-yamanote-name-history.md)・[継続学習](../2026-12-21-yamanote-name-epochs.md)・[Wikipediaの本文を追加する実験](../2026-12-21-yamanote-names-wiki.md)・[文献メモ](../2026-12-21-yamanote-names-literature.md)

[人名辞書JMnedictの点検](../2026-12-21-yamanote-name-dictionary.md)は学習と独立した資料調査。教材の生成や採点には辞書を使っていない。

## 記録済みの点数を再集計する

リポジトリの直下から実行する。Goの標準のテストだけで教材の生成・分割検査・誤答の集計・HTMLの再生成ができる。Apple GPUもコーパス本体も不要。作成したページは外部通信なしで開ける。

```sh
go test -count=1 -buildvcs=false -v ./internal/train -run '^TestRail(Names(Material|Split|Quality|Boundary|Scoring|Support|Summary|Report|ParitySummary)|WikiSummary)$'
open build/yamanote-names/report.html
```

- [試行ごとの成績](summary.csv)・[試行平均とばらつき](overview.csv)の `seen` は学習した組の一部、`test` は初めて一緒に出す二人。Eでは一人ずつの名前も学習していない。A〜Dは人名の学習をした条件での定義。W2と前の一文字専用版には当てはまらない。
- [文字を入れ替える前後](paired.csv)は同じ文字を使ったBとEを1問ごとに対応付ける。[カバーした人数とペア](coverage.csv)では品物2種類、語順2通り、向き2通り、質問2通りを1対16問で集計した。
- [確率と誤り](support.csv)では、問題文を与えたときに出力が候補の名前で始まる確率を集計した。終端を含めず、二候補で正規化しない。最初に間違えた位置の3列と完全一致数を足すと問題数になる。[初字の共用と末尾交換の内訳](strata.csv)は主実験の成績を見た後の補助分析。
- `*-scores.csv` は生成した文字列と、正解と相手の名前の各文字を正しい履歴で採点した負の対数確率（底2）を保存している。一文字名では二文字目の確率欄は集計用の0。短い誤答もそのまま記録。`*-dev.csv` は開発用の推移。末尾の試験得点とは区別する。
- [追加実験の集計](../2026-12-21-yamanote-names-wiki/overview.csv)では `reserve` を主判定に用いた。[地の文](../2026-12-21-yamanote-names-wiki/prose-overview.csv)は1記事または1作品の8字の文脈の後、正しい直前までの文を入力し11字分を採点する。本文は配布せず、出典ID・開始位置と点数を保存した。集計対象のデータセットと学習条件は別の列。
- [追加実験の対応比較](../2026-12-21-yamanote-names-wiki/comparisons.csv)の各行は、同じ初期重みから出発した `arm` と `reference` の比較。`gained` は前者だけ、`lost` は後者だけが正解した問数。率の差も地の文の損失の減少量も、正なら前者が良い。`lower_loss` は正解11文字の損失の合計が小さくなった断片数。同じ問題や同じ作品の繰り返しを独立な観測として数えた統計検定には使わない。
- 各行の `all_four` は4問を全問正解した組数。割合の分母は `n/4`。`same_on_question_flip` は質問だけ反転しても同じ回答を書いた回数で、分母は `n/2`。平均表の分母は延べ数。標準偏差は訓練3回の標本標準偏差で、単一のBaseは0を表示。単一試行は試行間の再現性を確認できない。
- [追加学習の資料](../2026-12-21-yamanote-names-wiki/sources.csv)・[ラベルの独立点検](../2026-12-21-yamanote-names-wiki/quality.csv)・[原文中の一致箇所数](../2026-12-21-yamanote-names-wiki/surface-forms.csv)・[字ごとの頻度](../2026-12-21-yamanote-names-wiki/letters.csv)はモデルの評価を伴わない。原文中の2字の一致は固有名詞の同定とは異なる。字ごとの頻度では各断片を最初の8字と予測対象の11字に分けた。

## 学習と採点をやり直す

以下はMacのGo・cgo・Metal向け。実験に使ったモデルと自然文は各自のローカルに置く。再実行すると `build/` 以下の対応する出力が上書きされる。過去に作った [W2-42-2048](../2026-12-21-yamanote-loop.md#再現保存先) と [QVWideの3試行](../2026-12-21-yamanote-lora.md#再現手順と保存物)、青空文庫の `build/prepare/hundred/`、`build/long-ja/library/` を利用。Gitに含まれない重みの照合には [models.sha256](models.sha256) を使う。機器・ランタイムや並列実行の違いで再学習時の浮動小数点の結果が変わる可能性がある。

各ブロックは同じシェルで順に実行する。実験用の環境変数を対象とするテストだけに渡す。

```sh
run_name_experiment_cpu() {
  go test -count=1 -buildvcs=false -timeout 20h -v ./internal/train -run "$1"
}
run_name_experiment_metal() {
  go test -count=1 -buildvcs=false -timeout 20h -v -tags metal ./internal/train -run "$1"
}

run_name_experiment_cpu '^TestRailNames(Material|Split|Quality|Boundary|Support|Scoring)$'
shasum -a 256 -c experiments/2026-12-21-yamanote-names/materials.sha256
shasum -a 256 -c experiments/2026-12-21-yamanote-names/continuation.sha256
RN_CHECK=1 run_name_experiment_metal '^TestRailNames(Books|Check)$'
RN_FROZEN=1 run_name_experiment_metal '^TestRailNamesFrozen$'
RN_TRAIN=42,77,123 run_name_experiment_metal '^TestRailNamesTrain$'
RN_CONTINUE=42,77,123 RN_FAST=1 run_name_experiment_metal '^TestRailNamesTrain$'
```

### 日本語Wikipediaと青空文庫

日本語Wikipediaの文章は[Wikimediaの2023年11月1日版](https://huggingface.co/datasets/wikimedia/wikipedia/tree/main/20231101.ja)の第0シャード。記事の著者と履歴は記事IDから `https://ja.wikipedia.org/?curid=記事ID` の履歴で確認できる。[配布元の利用条件](https://huggingface.co/datasets/wikimedia/wikipedia#licensing-information)を参照。以前の頻度辞書を作る工程やMeCabは不要。この読み取り専用のGoモジュールにParquetの依存を留めている。

```sh
mkdir -p build/wiki build/yamanote-names-wiki
# 以前取得した同じファイルが手元にあれば再ダウンロードは不要
if [ ! -f build/wiki/ja.parquet ]; then
  curl -fL https://huggingface.co/datasets/wikimedia/wikipedia/resolve/main/20231101.ja/train-00000-of-00015.parquet -o build/wiki/ja.parquet
fi
(cd experiments/wikifreq && go run -buildvcs=false ./cmd/wikiarticles ../../build/wiki/ja.parquet) > build/yamanote-names-wiki/articles.jsonl
RN_MATERIAL=wiki run_name_experiment_metal '^TestRailWikiPrepare$'
shasum -a 256 -c experiments/2026-12-21-yamanote-names-wiki/materials.sha256
RN_SURFACE=wiki run_name_experiment_cpu '^TestRailWikiSurfaceForms$'
RN_CHECK=wiki run_name_experiment_metal '^TestRailWikiCheck$'
mixed='Wiki-42,Book-42,Wiki-77,Book-77,Wiki-123,Book-123'
RN_MIX="$mixed" run_name_experiment_metal '^TestRailWikiTrain$'
```

学習データの順序は3試行共通の決め方を使う。自然文の断片のインデックスは0始まり。各試行で一度ずつ現れる。出典の位置はUnicode文字数で、Wikipediaは記事先頭、青空は改行除去後の先頭からの位置。

### 評価

```sh
full='Full-42,Full-77,Full-123'
continued='Long-42,Long-77,Long-123'
primary="Base,QVWide-42,QVWide-77,QVWide-123,$full,$continued"
comparison="$full,$continued,$mixed"
RN_EVAL="$primary" RN_PART=seen run_name_experiment_cpu '^TestRailNamesEval$'
RN_EVAL="$primary,$mixed" RN_PART=test run_name_experiment_cpu '^TestRailNamesEval$'
RN_EVAL="$comparison" RN_PART=reserve run_name_experiment_cpu '^TestRailNamesEval$'
RN_PROSE="Base,$comparison" run_name_experiment_metal '^TestRailWikiScore$'

RN_PARITY="$primary,$mixed" RN_PART=test RN_PARITY_FLAGS=inspect run_name_experiment_metal '^TestRailNamesParity$'
RN_PARITY="$comparison" RN_PART=reserve RN_PARITY_FLAGS=inspect run_name_experiment_metal '^TestRailNamesParity$'
RN_PROSE_PARITY="Base,$comparison" run_name_experiment_metal '^TestRailWikiParity$'
RN_SUMMARY=build run_name_experiment_cpu '^TestRailNamesSummary$'
RN_WIKI_SUMMARY=build run_name_experiment_cpu '^TestRailWikiSummary$'
RN_PARITY_SUMMARY=build run_name_experiment_cpu '^TestRailNamesParitySummary$'
RN_REPORT=build run_name_experiment_cpu '^TestRailNamesReport$'
open build/yamanote-names/report.html
```

地の文の主採点はMacのCPUで行う。コーパスの読み取りにMac用のテストを使うためビルドにはMetalタグを付ける。Metal照合では正しい履歴を与え、各11文字の合計ビット数と正解数を比較する。人名は全語彙からの初字・句点までの完全一致・二択と各ラベルの損失を比較する。[人名の照合](../2026-12-21-yamanote-names-wiki/parity.csv)・[自然文の照合](../2026-12-21-yamanote-names-wiki/prose-parity.csv)。

人名の損失差が0.002 bit以上になると、通常の照合は失敗する。上のコマンドはこの差が出た場合の調査用。`RN_PARITY_FLAGS=inspect` は該当する全位置でCPUの全系列計算とMetalのロジットからの再採点を行い、[該当箇所](../2026-12-21-yamanote-names-wiki/flags.csv)を保存する。元の値との各差が0.0001 bit以上、該当位置の1位が不一致、またはCPUとMetalの差が0.01 bit以上なら調査用でも停止する。通常の照合で検知した差は `loss_flags` に残る。採用する成績は一貫してCPUのもの。

## 任意の二人で試す

リポジトリの直下で実行する。MacのCPUだけで重みを読み込める。比較に使った生成は `TestRailNamesProbe` と同じく、最初の句点か3トークンで打ち切る。

```sh
RN_PROBE=Wiki-42 RN_PAIR=健哉,浩太 go test -count=1 -buildvcs=false -v ./internal/train -run '^TestRailNamesProbe$'
RN_PROBE=Long-42 RN_PAIR=太郎,太一 go test -count=1 -buildvcs=false -v ./internal/train -run '^TestRailNamesProbe$'
```

人名は同じ文字数の異なる二人を指定する。各人は語彙内の一文字か二文字。品物は本。渡す向き・問う相手・語順を反転した8問を出す。太郎・太一・次郎は本試験の文字配置の制約外で、既存の学習文に登場し得る。

## 任意の文章から続ける

既存の `pixel` コマンドなら自由に書き出しを指定できる。`.json` と `.safetensors` の拡張子を外した共通部分を渡す。1行目では毎回1位を選び、2行目では固定乱数でサンプリングする。いずれも48バイト生成するので、人名回答後の句点で停止しない。地の文の損失・正解率はこの自由生成ではなく、正しい履歴を1字ずつ戻す採点で算出した。

```sh
go run -buildvcs=false ./cmd/pillm pixel build/yamanote-names/Wiki-42-24576 '日本の鉄道は、全国'
go run -buildvcs=false ./cmd/pillm pixel --sample build/yamanote-names/Wiki-42-24576 '日本の鉄道は、全国'
```
