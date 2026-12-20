# Python 依存の段階移行

既存の Pi 向け C とアセンブリは維持する。今後 Pi 向けに新しい処理を書く場合はベアメタル Rust を、Mac の実行ツールには Go を使う。今回の変更はホスト側だけで、Rust ツールチェーンは不要。

## 第1段階　学習済みモデルを使う

リポジトリ直下で実行する。Go 1.25 以上が必要。USB は macOS 専用。モデルの語彙や重みはリポジトリ内の相対パスから読み込む。

|作業|コマンド|
|---|---|
|Mac 用 CLI・テスト| `make cli test-go` |
|英語の起動、入力試験| `make test test-prompt` |
|日本語の起動、入力試験| `make test-ja test-wm test-fast test-ten test-hundred test-merged` |
|4K 関係モデルの起動と全問検査| `make test-kin` |
|USB のモデル識別と再表示| `build/pillm usb --ping`、`build/pillm usb --replay` |
|関係モデルの計測| `build/pillm usb --kin-bench` |
|高速化4条件の計測（bench-v1）| `build/pillm usb --arm-bench` で3回。生の1回分は `--bench` |
|Mac 上の短文生成、保存済み MLX 出力との照合| `build/pillm phrase '…'`、`build/pillm phrase --check` |
|固定教材での採点| `make score-wm score-ten score-original score-merged` |
|QEMU で100M・45Mの固定長生成を比較| `make fixed-pair` |

Makefile から Python を呼ぶ箇所はない。コンパイル用の LLVM、テスト用の QEMU、英語モデルと起動ファームウェアの取得手順は [README](README.md) に記載。Mac 向け採点は既存の C 実装と Command Line Tools の SDK を使用する。Xcode の起動用ラッパーでエラーになる場合、この Mac では以下の設定でビルドを確認した。

```sh
export PATH="/opt/homebrew/opt/llvm/bin:/Library/Developer/CommandLineTools/usr/bin:$PATH"
make cli test-go
```

### 評価データ

従来と同じ評価入力を固定した。形式はリトルエンディアンの uint16。教材や語彙を変更する場合は古い評価入力をそのまま流用しない。

- ja/wm/validation.u16 と ja/ten/validation.u16 は `build/pillm prepare corpus` で再生成できる。各256話、EOS込みで18,499および6,430トークン。
- ja/hundred/validation.u16 は100Mと45Mで共用する128区間。`make prepare-books` で再生成できる。元の build/hundred/dataset.json がある場合は `make score-merged PAIR_EVAL=build/hundred/pair.u16` で区間を再抽出できる。
- `make score-fold` は追加学習前の build/merged/fold/weights.bin が必要。これは過去の学習生成物で、クローンには含まれない。

### 互換性

移行時に同じ LLVM で作った8種類の kernel.img と6種類の frame.h の SHA-256 を旧版と照合した。Go テストは macOS の疑似端末で通信を検査する。実際の USB 列挙と転送速度は実機で別途確認する。短文の一致検査は seed 41 の time_shift の通常順960件を使う。

## 第2段階　過去の実験の再評価・集計・可視化

`make report` で [10系統の比較画面と集計ファイル](ja/replay/README.md) を生成する。関係モデル4条件と混合モデル10方式の計72,576件、短文生成3条件の2,880件を Go で再実行し、移行時点では MLX の保存出力と全件一致した。その他は保存した予測、観測値、集計を使用する。

実機の起動直後に `build/pillm usb --check` を使うと、1M WhiteMatter、10M、45M、100M の機種識別、初回の文章、指定プロンプトと再表示の一致を確認できる。既存の QEMU ログがある場合は起動文も照合する。応答は各モデルの build/ 以下の check-* に保存。新しい Go コマンドの通信試験は模擬応答で実施し、実機確認は未実施。

## 第3段階　教材生成・モデル変換・量子化

リポジトリ直下で `make cli` を実行する。以下のコマンドはGoで動き、結果を `build/prepare/` 以下に保存する。再実行すると同じ出力先を更新する。公開済みの `ja/`、過去の学習結果、SDカードには書き込まない。

### 教材の再生成

|操作|内容|
|---|---|
|`make prepare`|下の exercises と corpus を実行。外部データの取得は不要|
|`build/pillm prepare exercises`|人物・色の固定分割から2人の交換と同一性を生成。3〜6人の交換、所有・位置・家族関係、混合モデル用の別問題、日記の学習・ゲート調整・テストも生成|
|`build/pillm prepare corpus`|埋め込み済みの物語テンプレートから通常版18,381話、WM版33,024話、10M版49,408話を生成。先頭256話を評価用とする|
|`make prepare-books`|corpus に続いて青空文庫、100Mの語彙と学習・評価データ、45Mの追加学習用2組、文脈評価用26条件を生成|
|`build/pillm prepare books --fetch`|上と同じ処理で、不足するZIPのみ青空文庫から取得|

青空文庫は [収録作品と分割](ja/hundred/manifest.json) を固定し、97作品を学習、5作品を評価に使う。ZIPを `build/hundred/books/`、次に `build/prepare/hundred/books/` から探す。SHA-256、整形後の文字数、抽出区間が異なる場合は停止する。取得先でZIPが更新された場合、旧版を再現するには元のZIPが必要になる。作品カタログの再選定は行わない。

通常版とWMの `rows.json` はBOS・EOS・パディング込みで113列、10Mは可変長の本文ID、100Mの `dataset.json` は65列。45M用の `merged/rows.json` と `merged/authors/rows.json` は各2,560行。文脈評価の `context/cases.json` は各条件ごとに入力ID列、正解ID、対立候補ID（自由予測は0）を格納する。交換の `multi/` にはシード41〜43の direct、trace、step と、人数と交換回数を変えた24条件を出力する。

### FP32モデルからの変換

学習済みFP32の safetensors はローカルの学習生成物で、クローンには含まれない。各コマンドの末尾に入力ファイルを指定できる。モデル名は `ja` が通常版、`wm` が1M、`ten` が10M、`hundred` が100M、`merged` が45Mを表す。

|コマンド（先頭に `build/pillm prepare`）|既定入力|出力|
|---|---|---|
|`remap`|`build/ten/model.safetensors`|100M用の語彙に切り替えた幅384の `hundred/initial.safetensors`。特殊ID込み1,352行をコピー|
|`widen`|`build/hundred/base.safetensors`|幅384から1152へ拡大した `hundred/wide.safetensors`|
|`check-widen`|上と同じ入力と拡大後の重み|books で生成した評価行64について全語彙の最大絶対差と第1候補の一致数を表示。差が0.005以上なら失敗|
|`fold`|`build/hundred/model.safetensors`|FFNの重複チャネルを統合した `merged/fold.safetensors`|
|`quantize MODEL`|`build/MODEL/model.safetensors`。merged は `build/merged/authors/model.safetensors`|`MODEL/weights.bin`。行単位のINT8とFP32スケール、正規化・ルーターなどのFP32値をPi用の順序で保存|
|`reference MODEL`|quantize と同じ重み、生成済みの教材|WhiteMatter用の `MODEL/reference.h`。公開済みの入力に合わせてWMは行0、10Mは行35、100Mと45Mは行64を使用|

remap、widen、fold の間にはそれぞれ学習工程が入る。上の操作だけでは学習済みの100M・45Mモデルは得られない。新しい埋め込みの初期化と幅拡大の分配係数にはGoの固定シードの乱数を使うため、MLXの乱数列とは異なる。

### 照合

- `make test-go` で公開済みの教材、語彙、評価列、量子化の丸め、変換、異常入力を検査する。過去のZIPやFP32重みは不要。
- `make verify-prepare` は全ZIPと上記の既定のFP32重みを必要とする。教材と重みを再生成し、幅拡大前後を比較し、4モデルの重みと予測ヘッダー、3種類の評価列を公開ファイルとバイト単位で照合する。
- 移行時に旧版と別途照合した結果、青空文庫102作品の整形本文、10Mの49,408行、100Mの52,736行、文脈評価22,796件、関係・短文教材、統合後の52テンソルが一致した。幅拡大前後は63位置すべてで第1候補が一致し、最大絶対差は約0.0000162。比較はGoの逐次推論で行った。
- 通常版 `ja` は元のFP32重みが残っていないため、出力サイズと共通の量子化処理を検査した。実際の旧重みとのバイト照合は未実施。青空文庫は手元のZIPで検証し、ネットワーク取得は未実施。

## 第4段階　学習

[Go版の学習手順](TRAINING.md) に対象モデル、再開方法、移行検査の範囲をまとめた。CPU上で順伝播、逆伝播、AdamW更新、FP32保存を行う。専門モデルの混合と再帰制御の調整もGoで実行できる。4,484パラメータの関係モデルは初期化から学習してMacとQEMUで評価した。

## 第5段階　実行環境の整理

リポジトリから旧スクリプト98本を削除した。当時の実装は[移行前のコミット](https://github.com/ieee0824/pi-llm/tree/ebaca1e45664887bf5db00754f4183aed9db49cd)で参照できる。過去のMLXによる測定値や学習済み重みは比較のために保持する。現在の実行にPython・MLXのインストールや環境変数の設定は不要。

|用途|現在の操作|
|---|---|
|所有・位置・親をたどる|[demo kin](ja/kin/README.md)|
|3専門モデルと単一モデルを比べる|[demo mix4](ja/mix4/README.md)|
|箱の受け渡しを追う|[demo swaps](ja/recurrent/README.md)|
|マルコフ連鎖を再学習して採点する|`make prepare-books` の後に `build/pillm prepare ngram`。2・4・8-gramの予測結果を `build/prepare/context/` に出力|
|既存の実験を再評価・集計する|`make report`。各実験の[再実行と再採点の範囲](ja/replay/README.md)を参照|

移行時はPATHをGoとビルド・テストに必要なツールに限定し、モジュールと入力ファイルはローカルのキャッシュを使った。全Goテスト、教材と重みの照合、レポート生成、4K関係モデルの学習・再開、全機種のQEMU検査を実施した。2・4・8-gramは各26条件で旧版との最大絶対差が2×10⁻¹⁵未満だった。

## 検証が残る範囲

1. 保存済みの出力に依存する条件の重みからの再実行、旧版と同じ並列3反復・4系列の幅拡大検査、一部の追加分析や個別ページの再生成。従来の個別ページは引き続き利用できる。
2. 長時間学習の検証。1M〜100Mの全量再学習、旧版の検証損失による最良モデル選択と各派生条件の精度比較は未実施。CPU版の初期値と乱数列はMLX版と異なる。
