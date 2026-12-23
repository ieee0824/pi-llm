# 生成文の再出現を数える

[記録と判定](../2026-12-23-sarashina-repeat.md)。入力は実機回答の冒頭10段落。段落内の空白と句読点はそのまま、1段落1行で末尾にも LF を付けた。入力ファイルは手元の `build/sarashina/repeat-20261223/paragraphs.txt` に置く。利用者の対話の原文は公開用の結果に含めない。SHA-256 は `2c952e1a30b41e54508d61d692f25f2b82ff900a76a51c15295801a5187212c6`。トークン化には `build/sarashina/0.5b/tokenizer.model` を使う。

- [paragraphs.csv](paragraphs.csv) は、改行を除く文字位置、改行2通りの再分割位置、同じ文の数、最初に同じ段落が出た段落番号、過去に無い4・8・16文字の窓の数。文字はUnicode符号位置単位。
- [history.csv](history.csv) は繰り返しの有無を変えたときの再分割した53トークンの予測。A は第8段落、B と C は校正用2作品の抜粋。空欄は第7段落まで、Aは第8段落まで、AAは第9段落までの履歴に相当する。full では第1〜7段落を残し、short ではその7段落を省いた。
- [order.csv](order.csv) は A の2文を入れ替えた R と A を比較した追加解析。`slots` は過去2段落の順序、`order` はその直後に採点する53トークンの並びを表す。各ペアは同一の履歴を与えた上で、続きとして A または R を1トークンずつ入力し、条件付き確率を比較した。
- `prefix_ids` は入力のチャット用IDと改行を含む。`prefix_sha256_le32` はその ID 列をリトルエンディアンの u32 列にしたハッシュ。`top1_same` は固定した続きと各位置の最大得点が一致した数で、内容の正誤を示さない。NLL は自然対数、エントロピーは各位置の全語彙の予測分布を底2で計算し、いずれも段落内の53位置で平均した。`p_eos_after` は句点の直後に終了トークンを選ぶ確率。続く改行の入力前に測った。

## 手元の記録から再計算

[KV評価器](../2026-12-23-sarashina-kv2048/README.md)のビルド、`kv-prep` と入力の照合までを済ませておく。QEMU、USB、推論の再生成は不要。以下のテスト用ファイルは、既存の Go 版トークナイザーとMacの演算を共有するため、ビルドされたソースのコピーに入れる。作業中のバイナリや重みは上書きしない。

```sh
export PI_LLM_ROOT="$PWD" VECLIB_MAXIMUM_THREADS=1 GOMAXPROCS=1
d="$PWD/build/sarashina/kv2048"
r="$PWD/experiments/2026-12-23-sarashina-repeat"
work=$(ls -dt "$d"/fmatrix.*/ | head -n 1)
test -f "$work/cmd/mix/kv_host_darwin.go" &&
  cp "$r"/*_test.go "$work/cmd/mix/" &&
  (cd "$work" && go test -tags sarafm -buildvcs=false -p 1 -count=1 \
    -timeout 8m -v -run '^(TestNewWindows|TestReportParagraphs|TestHistoryMatch)$' ./cmd/mix)
```

出力は `build/sarashina/repeat-20261223`。原文が手元にない場合は、CSVの分子と分母、位置、対照の長さ、集計値を検算できる。MacとPiの演算順や精度、再分割によって得点や順位は変わり得る。
