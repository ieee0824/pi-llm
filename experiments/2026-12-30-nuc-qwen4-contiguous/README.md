# 単位置のQ8読み出し、逐次演算、再帰状態の比較

[計画](../2026-12-30-nuc-qwen4-contiguous.md)・[状態の保存](../2026-12-30-nuc-qwen4-state-stores.md)・[測定表](tables.md)・[確認問題](questions.json)

## 保存した測定の検査

リポジトリ直下で実行。引数のない `--stages` では、合成値でのQ8内積、読出しだけの比較、GDNの検査を再生する。実機転送は[前の比較](../2026-12-30-nuc-qwen4-stream/README.md)と共通。両方の保存記録での対照選抜から再計算する。

```bash
set -euo pipefail
r=experiments/2026-12-30-nuc-qwen4-contiguous
python3 -I -B "$r/test_line.py"
python3 -I -B "$r/line_report.py" --stages
python3 -I -B "$r/line_report.py" | cmp - "$r/tables.md"
```

## 実機での比較

前の比較で構築したRAMと新しい作業用フォルダ `d`、Mac参照 `ref` をそのまま使う。起動し直すとモデルとRAM上の配置が消える。下記の前に前段の `develop` から `library` までを完了する。同じデータを使った再現は新たな確認とは区別する。

```bash
set -euo pipefail
for kind in prepare develop edge dedup long2032; do
  caffeinate -i python3 -I -B -u "$r/line_study.py" "$d/next" "$kind" --run --raw
done
for kind in moving tour; do
  caffeinate -i python3 -I -B -u "$r/line_study.py" "$d/next" "$kind" --run --raw --reference "$ref"
done
python3 -I -B "$r/line_report.py" "$d" --raw
```

外付けSSDの取り外し後に常駐中のNUCで動かす場合は `moving` と `tour` で `--reference "$ref"` を `--defer-reference` に替える。NUCでの照合とMacでの独立照合の記録は別々に残す。モデルが再び利用できる時は、同じフォルダの2問を `--raw --reference "$ref"` で再生する。ここでは `--run` を付けず、最初の実測を保つ。[照合の条件と再開手順](../2026-12-30-nuc-qwen4-stream/README.md)を参照。

`prepare` がQ8の別配置2,233,794,560バイトを追加し、元のパネルは保持する。4位置で処理できる入力は従来の方式のまま。以下の3変更の全組合せを同じ候補に対して測定する。

|指定|変更点|
|---|---|
|co|Q8の8行2組のスケールと本体を64バイトの倍数に連続配置|
|ar|逐次順を維持したHCの4系列正規化、非有限値検査、同点順を保つ上位2件探索|
|car|coとarの両方|
|nt|1位置処理で次のGDN状態を非一時ストアで書き、各ヘッドでフェンスを実行|
|nt-co、nt-ar、nt-car|対応する変更とntを併用|

`Q4 LINE` で対応の有無を調べ、`Q4 LINE INFO` で配置済みのバイト数を照合する。`co` と `car` を使う場合だけ `Q4 LINE PACK` で構築する。`nt` は状態更新の直後に同じ層を再利用する入力のまとめ処理では使わない。
