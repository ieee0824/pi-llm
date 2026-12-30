# Qwen4 単一系列の後続1位置を測る

[計画と結論](../2026-12-30-nuc-qwen4-decode10.md)・[事前推定](prior.md)・[固定した確認用の入力](questions.json)・[事前の履歴のみからの先読みの検討](../2026-12-30-nuc-qwen4-lookahead.md)。

## 記録の照合

リポジトリ直下で実行する。実機、モデル、鍵へのアクセスは不要。新規実行には明示的な `--run` が必要。生の先頭得点の再照合には作業用フォルダの `.f32` と元のトークナイザが必要なので、保存版は受信時のハッシュと監査のダイジェストを照合する。

```sh
t=experiments/2026-12-30-nuc-qwen4-decode10
python3 -I -B "$t/test_decode.py"
python3 -I -B "$t/check_images.py"
python3 -I -B "$t/prior.py" | cmp - "$t/prior.md"
python3 -I -B "$t/micro_decode.py" "$t/results/micro" | cmp - "$t/results/micro/summary.json"
```

## 条件

|指定|4行の新しい内積|単位置の区間上限|HCのまとめ処理|
|---|---|---:|---|
|kp-tvfast|なし|128 KiB|なし|
|z-tvfast|あり|128 KiB|なし|
|b-tvfast|なし|512 KiB|なし|
|zb-tvfast|あり|512 KiB|なし|
|h-tvfast|なし|128 KiB|あり|
|zh-tvfast|あり|128 KiB|あり|
|bh-tvfast|なし|512 KiB|あり|
|x2-tvfast|あり|256 KiB|あり|
|x-tvfast|あり|512 KiB|あり|

区間上限は単位置のパネルと専門家内積の1スレッド当たり。対応する行数の上限も128、256、512行。複数位置を扱う場合は従来の上限を維持する。4行版で4行未満の端数が生じたら元の計算を使う。

`Q4 DECODE` は機能照会。生成後に `Q4 DECODE LAST` を照会すると先頭予測を除いたQ4、Q8、BF16、F32、専門家、GDN、AttentionのTSC差、同じ区間のジョブ数と保護回数、最後に要求全体で各CPUが観測した最大保護時間の4値が返る。最大値の計時は詳細照合時限定で、通常時は0。入力共有や画面表示の速度をこの最大値から推定しない。専門家は独立Q4の欄には含めない。

## [測定表](tables.md)の再生成

```sh
t=experiments/2026-12-30-nuc-qwen4-decode10
python3 -I -B "$t/decode_report.py" | cmp - "$t/tables.md"
```

## 再測定

[SMPの実機準備](../2026-12-29-nuc-qwen4-smp/README.md)に従い、検証した鍵と実機専用の接続、同一の丸め表、Q4_K_M の3分割を用意する。n は当時のバイナリの識別名。後続の統合版でも下記の設定を選べる。起動直後でモデルが空のとき、専用の新しい作業フォルダで行う。参照は run-all を含む現行の reference.cpp をビルドする。通信記録以外に作業用フォルダに保存する生データを公開しない。

```bash
set -euo pipefail
t=experiments/2026-12-30-nuc-qwen4-decode10
p=experiments/2026-12-29-nuc-qwen-moe
w=build/nuc/qwen-moe
d="$w/smp/new-decode"
mkdir "$d"
bash "$p/build-reference.sh"
cp "$w/reference" "$d/reference-all"
python3 -I -B -u "$t/micro_decode.py" "$d/micro" --run
python3 -I -B "$t/micro_decode.py" "$d/micro" > "$d/micro/summary.json"
python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B experiments/2026-12-29-nuc-qwen4-smp/analyze.py transfer "$d/transfer.log" > "$d/receipt.json"
for kind in develop edge dedup long2032; do
  python3 -I -B -u "$t/decode_study.py" "$d" "$kind" --run --raw
done
for kind in ranges courier; do
  python3 -I -B -u "$t/decode_study.py" "$d" "$kind" --run --raw --reference "$d/reference-all"
done
python3 -I -B "$t/decode_report.py" "$d" --raw
```

新しい実行ではこの機種でも数値が変わる。選抜基準を満たした候補がない場合や外部照合が失敗した場合は、その箇所で停止する。実機を再度使う際は新たに確認用の入力を固定する。
