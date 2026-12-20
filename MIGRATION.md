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

- ja/wm/validation.u16 と ja/ten/validation.u16 は既存の ja/score_data.py と同スクリプトの --ten 出力。各256話、EOS込みで18,499および6,430トークン。
- ja/hundred/validation.u16 は100Mと45Mで共用する128区間。既存の ja/pair_data.py と Go の `build/pillm pair-data` の出力一致を確認した。元の build/hundred/dataset.json がある場合は `make score-merged PAIR_EVAL=build/hundred/pair.u16` で区間を再抽出できる。
- `make score-fold` は追加学習前の build/merged/fold/weights.bin が必要。これは過去の学習生成物で、クローンには含まれない。

### 互換性

移行時に同じ LLVM で作った8種類の kernel.img と6種類の frame.h の SHA-256 を旧版と照合した。Go テストは macOS の疑似端末で通信を検査する。実際の USB 列挙と転送速度は実機で別途確認する。短文の一致検査は seed 41 の time_shift の通常順960件を使う。

## 残りの移行範囲

旧スクリプトは再現・比較用に残している。Go で利用できる経路と、Python で再学習する経路を区別する。

1. 実機検査と評価。check_wm、check_ten、check_widen、pair_report、context、relations、identity、multi、recurrent、kin、mix4、phrase の各評価・集計・可視化を移す。正解ラベルの独立検証、未学習ペアの分離、予測とログの照合を残す。
2. 教材と変換。合成コーパス、青空文庫の取得・整形、語彙学習、評価区間生成、モデル拡張・統合、量子化とエクスポートを移す。作品分割・語彙ID・既存の固定入力を照合する。
3. 学習。通常の Transformer、WhiteMatter、再帰モデルと専門モデルの訓練を Python/MLX から移す。順伝播、損失、勾配、更新、保存と再開を小さいモデルから確認し、1M〜100Mへ広げる。今回の Go 推論は学習機能を含まない。

各経路で再現できることを確認してから、対応する旧スクリプトとその依存を整理する。
