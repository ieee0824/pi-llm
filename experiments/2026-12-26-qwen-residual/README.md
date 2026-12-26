# Qwenの4bit重みを2〜3bitの基本行列と補正に分ける

[仮説、先行研究、検証結果](../2026-12-26-qwen-residual.md) ／ [全26条件の容量](sizes.csv) ／ [行列別の疎性](sparsity.csv) ／ [FMatrix側の記録](https://github.com/ieee0824/fmatrix/pull/7)

このディレクトリにはMacで動くGoの実験コードと集計結果がある。Qwen2.5-Coder-0.5B-Instruct の既存の4bit版 QW41 Cを完全に復元する条件で比べた。すべての容量はヘッダ、位置、タグ、倍率、バイアス、ハッシュを含む実ファイルのバイト数。トークナイザやKVキャッシュは含まない。QRS1はこの実験の保存形式で、Piのローダーには復元後のQW41を渡す。

| 名前 | バイト数 | 内容 |
|---|---:|---|
| 元のQW41 | 309,012,032 | 4bit整数と32個ごとの符号付きFP32倍率、ベクトルなど |
| 旧QFC1 | 276,739,223 | 比較用の前回の可逆版 |
| best | 276,524,346 | 全ページの係数を2bitか3bitの基本値と補正に分割 |
| bestMix | 276,522,311 | 28ページはQFC1の係数符号を使用 |
| same4 | 276,451,902 | bestと全く同じ端の値の位置と分類設定で、残りをまとめて符号化 |
| tune4 | 276,450,500 | 分割せず分類を再選択。今回の最小 |

## 数字を見る

リポジトリのルートから実行。`html` は記録したCSVだけで表示を復元する。レポートは外部サーバーやネット接続がなくても開ける。既に `build/qwen-residual/report.html` がある場合はビルド不要。

```bash
s=experiments/2026-12-26-qwen-residual
o=build/qwen-residual
bash "$s/run.sh" build
bash "$s/run.sh" html
open "$o/report.html"
```

- [sparsity.csv](sparsity.csv) の `scope` は行列・層・役割・全体。`center` は固定範囲、`upper` は上位ビット、`topMatrix`・`top128`・`top32` は各単位で最頻の4値または8値。頻出値は辞書の費用を除く疎性の上限。`fit16` は128係数のうち補正が16個以下だった区間数。`zero_groups32` は補正が一つも要らない32係数の組数。層番号は0から始まり、埋め込みは層別の値からは除く。
- [pages.csv](pages.csv) の各方式の列は係数部分のバイト数で、タグを含む。1ページは最大2,048行。`scale_refs_B` は別に必要な倍率と参照情報。`initial_holdout` は初回追加案の設計段階で分けた部分。後から追加した条件の独立検証には使えない。
- [sizes.csv](sizes.csv) の `delta_vs_QFC1_B` は負のとき前回より小さい。`base_B` は分割方式の基本値、4bit対照では端の値を除く整数。`position_B` は位置や切替に使ったデータで、方式によって値から暗黙に分かる位置は数えない。`old_payload_B` はQFC1のタグ以外の係数データ。ログの混在ファイルではこの値も基本値に含めている。
- [audit.csv](audit.csv) は符号化した実ファイルを読み直し、端の値の位置を全バイト照合して、基本値と補正の保存量の差を分解した。`split` はbest、`control` はsame4。[dots.csv](dots.csv) はFMatrixによる32要素ごとの整数積の検算。[probe.csv](probe.csv) は開発用37ページの追加探索。

## 保存形式と方式名

元の整数を `q`、基本値を `a`、補正を `d` として `q = a + d`。固定bビットの基本値は符号付きの連続範囲に入る。例えばb=3なら−4〜3。`q=6` はクリップすると `3 + 3`、剰余では `−2 + 8`。いずれも補正の非ゼロ位置は同じ。剰余の商は4ビット整数を法16で扱って記録し、復元時には元の範囲に戻す。

| 方式名 | 保存するもの |
|---|---|
| flat2/3 | 基本値と商を固定幅で保存。合計4bit |
| match2/3 | 補正16個以下の128列区間でFMatrixの3候補辞書を使い、それ以外はflat。識別は1bit/区間 |
| flag2/3 | matchの識別フラグをさらにrANS符号化 |
| direct2/3 | 固定幅の基本値ごとに補正の頻度を分けてrANS符号化。基本値の位置は直接求められる |
| wrap2/3 | 基本値、補正の有無、必要なら非ゼロの商を別々にrANS符号化 |
| clip2/3 | クリップした基本値が範囲の端なら、その差をゼロも含めて記録 |
| peak2/3 | −8の個数と位置を先に記録し、残りをclipで符号化 |
| ends2/3 | −8の有無で＋7の個数の頻度表を分け、両端の位置は組合せの順位、残りをclipで記録 |
| tune2/3 | endsの倍率による分類をページごとに選択。分類番号も格納 |
| split0 / hybrid0 | 事前指定10条件のページごとの最短。後者のみ従来のQFC1も選べる |
| split / hybrid | 追加6条件を加えて同様に選択 |
| best / bestMix | さらにtune2/3を加えて同様に選択 |
| same4 / tune4 | −8と＋7以外の14値を一つの列にした対照。どちらも分割側の選択には含めない |

[QRS1](container.go) の先頭はマジック・版・行数上限・元モデルのSHA-256・元の64 Bのヘッダ。各ページは倍率部と係数部の長さを各4 Bで持つ。係数部の先頭1 BはQFC1の方式番号か、32〜49の分割方式、50の対照。末尾は直前までの全バイトのSHA-256。全26条件の展開は各ファイルだけで行える。辞書や実験のCSVを復号時に必要としない。

## 再現する

Mac arm64、Go 1.27.5、Command Line Tools、両リポジトリの下記コミットを含むGit履歴が必要。FMatrixの既定の場所は `../fmatrix`。別の場所なら環境変数 `FMATRIX` を設定する。[run.sh](run.sh) は両リポジトリを一時ディレクトリに展開し、[前回のコード](../2026-12-24-qwen-fmatrix/)、FMatrixの読み出し用アダプターと今回のコードをそこでビルドする。通常のPiファームウェア、Goモジュール、FMatrix本体は変更しない。

- pi-llmの参照元は `1a87e72e3b56f46ce9a905fbb32d295fdf82e3a3`。研究開始時の `8f7c3b3` と対象ソースは同一。
- FMatrixの参照元は `146538b6e63db4ad1a26b4e37c10755fe4ebdee4`。
- 元の入力 `build/qwen/boot/model.sfm` は [Qwenの手順](../2026-12-24-qwen-coder-zero.md) で生成したC。SHA-256は `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`。初回はここから比較用の可逆版QFC1も作り、この実験の出力ディレクトリだけに置く。

```bash
s=experiments/2026-12-26-qwen-residual
o=build/qwen-residual

# 記録した選択に従い、分割版と旧方式併用版だけを再圧縮する
bash "$s/run.sh" winners
# その2ファイルのうちbestと条件をそろえた4bit対照も作る
bash "$s/run.sh" controlled
bash "$s/run.sh" audit

# 全候補を測り直す場合はこちらだけでもよい。一時的に約9 GiBを使う
bash "$s/run.sh" reproduce
```

`reproduce` はテスト、全数集計、26個の書き出しと復元、内積検査、レポート生成、採用ファイルの再作成を行う。保存済みCSVと再計算したCSVが異なれば失敗する。既存の実験出力は `build/qwen-residual/` 内で置き換える。

[再実行ログ](reproduce.log)と[初回の記録](logs/)を保存した。全条件を作成した直後なら、出力ディレクトリで `shasum -a 256 -c ../../experiments/2026-12-26-qwen-residual/archives.sha256` を実行し、26ファイルの内容を照合できる。今回のMacでは照合後に中間版を整理し、[単体で検査した5ファイル](logs/verify.log)（best、bestMix、same4、tune4、direct2）を残した。

## 展開だけを試す

検査と復元にはビルド済みの `study` と対象のQRS1があればよい。ローカルで生成した実験データ向け。`restore` は既存の出力を上書きしない。

```bash
o=build/qwen-residual
"$o/study" verify "$o/best.qrs"
"$o/study" restore "$o/best.qrs" "$o/recovered.sfm"
cmp "$o/recovered.sfm" build/qwen/boot/model.sfm
```

Macのファイル比較と整数内積の正しさを調べた。圧縮したままPiで直接推論する経路は未実装であり、展開後のモデルは309,012,032 Bに戻る。
