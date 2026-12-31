# NUC Qwen4 の計算を固定Mac参照に合わせる

2026-12-31 JST、Codex。[原因調査](2026-12-31-nuc-qwen4-scores.md)の続き。

## 1. 仮説

既知の4,096入力では参照側の演算順を合わせると全得点が一致した。逆にUEFI側で回転係数、同点時の専門家と群の順序、索引スコアのFMA、最終ミキサーの個別丸めを合わせれば、未変更の参照と一致するはず。全得点の1ビットでも違えばこの条件では不成立。

## 2. 先行研究の調査

13:00 JST。固定版 [GGML CPU](https://github.com/ggml-org/llama.cpp/blob/e7cf044795a45a80a7882f2399a462ab7135e521/ggml/src/ggml-cpu/ops.cpp#L8828-L8944)、[Qwen4実装](https://github.com/ggml-org/llama.cpp/blob/e7cf044795a45a80a7882f2399a462ab7135e521/src/models/qwen4exp.cpp)、Mac SDK の libc++ __algorithm/{sort,partial_sort,sift_down}.h を確認した。専門家は降順sort、索引はpartial_sort。C++規格は同点順を固定しないため対象は現行のMac版のみ。[以前の短い例](2026-12-30-nuc-qwen4-serving.md)では最終ミキサーのFMAだけでも不一致が発生した。

## 3. 実験

### 実行前の計画

開発用は既知の4,096 IDの1予測と以前のPython 77 IDの128予測。確認用は初出のPython関数列の末尾でコードを求める2,112 ID、4予測。各1回。新しい学習や選抜はしない。Q4_K_M、1系列、貪欲、Mac CPU 1本の通常版、NUCは4論理CPU mix4。全語彙をFP32のまま照合し、生成の全位置はハッシュも比較する。ホスト単体、同点の合成データとSDKの比較、署名切替の仮想機検査後に実機を試す。速度比較は行わない。

### 実行記録

13:08 JST。Macのsin/cosと全4,096×32組を比較し、portable_angleからずれる68組を係数表にした。再生成してcmpで一致。専門家は上位8件に同点が関わる場合だけ降順sortの置換を再現し、QSAはFMAとpartial_sortのヒープ選択を使用。最終HCは4積を個別に丸めて順に加え、中間層は従来のFMAを維持した。

同点を含む合成試験では、実装途中に1,124件の不一致。右側の分割状態の扱いを修正後、Homebrew側のC++環境では群の選択に2件の不一致が残った。参照をビルドしたApple側の /usr/bin/clang++ で専門家24,000件の上位8件の順序と群1,000件の上位512件の集合が全件一致。C++ライブラリの異なる環境には外挿しない。

最初のARM試験は6件失敗。旧版の同点時のID順と、最終HCも並列に数えた仕事量を検査していた。全同点での先頭IDは128、先頭8個の平均IDは19.5。試験用の値と仕事量を更新した。ARM 217件、x86 252件に合格、各18件は対象外。Python 267件合格。Bochs 2構成とQEMUでの署名、転送中断、破損拒否、再開、旧版からの切替に合格。EFI SHA-256 は `76c168bfe66f7987933b90da647c3fa9f1286f3b004520829efa4092ef3f5799`。13:07にNUCを署名付きで切替。旧版と同じ491ページをRAMへ再転送開始。

13:44 JST。回転係数の回帰テストを追加した後の再検査は ARM 218件、x86 253件、Python 267件合格。Rustの各18件は引き続き対象外。モデル32,897,838,496バイトは全491ページを1,869.294秒で転送した。

Macでの補助検査は[前の実験](2026-12-31-nuc-qwen4-scores.md)の host.sh の出力先を parity に変更して同じ4,096 IDで実施。経過の比較用に前回の tie.log（QSA同点時に小さい番号を優先させた検査用の参照）を使うと、予想通り位置3,604の層11から異なる。合否判定には標準の参照を使用し、Mac上の再現版と実機の両方が標準の全得点993,280バイトに一致した。過去の77入力でも128予測全体のSHA-256が一致した。

### 再現手順

[前回の上限検査](2026-12-31-nuc-qwen4-long.md)のビルド手順と同じ数学関数表と固定版の参照実行ファイルを使用する。以前の short の ids.txt、mac.txt、all.f32 は [serving](2026-12-30-nuc-qwen4-serving.md) の diagnose、edge は long4096/ref-edge のデータを使用。新規出力先を用意する。最後のコマンドだけ、修正版の署名と仮想機での確認後、モデル全体が常駐している直結実機で実行する。

```sh
set -eu
f=experiments/2026-12-31-nuc-qwen4-parity
root=build/nuc/qwen-moe/smp
o="$root/parity"
mkdir -p "$o"
python3 -I -B "$f/coefficients.py" > "$o/coefficients.rs"
cmp "$o/coefficients.rs" nuc/src/qwen4/math/coefficients.rs
/usr/bin/clang++ -std=c++17 -O3 -DNDEBUG "$f/oracle.cpp" -o "$o/oracle"
rustc +stable --edition 2021 -O "$f/rank_test.rs" -o "$o/rank"
"$o/rank" "$o/oracle"
python3 -I -B "$f/reference.py" "$o/held"
python3 -I -B "$f/board.py" "$root" "$o/compare"
```

13:46 JST。未使用の2,112入力でも4予測が一致した。[条件別の照合結果](2026-12-31-nuc-qwen4-parity/results.json)。各例とも初回は生バイト比較、全位置で上位2件のIDと得点を直接比較し、全語彙のFP32列を予測順に連結したSHA-256を照合した。詳細検査を解除し、4スレッド、mix4、491/491、生成可能を確認した。

## 4. まとめ

3例の計133予測、33,026,560得点で差を検出せず、この範囲で仮説を支持する。全条件各1回の決定的な比較で、速度や出力の正しさは評価していない。固定版以外のライブラリ、任意の入力での同一性は未確認。次は同点が多い別の長文を用い、専門家の選択と索引の選択に分けて異なるCPU環境でも再検査する。
