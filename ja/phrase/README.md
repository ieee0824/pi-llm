# 4K専門モデルの日本語生成

[全方式の集計](summary.md) ・ [入力、正解、実際の生成文](generated_41.jsonl)

## Macで試す

学習済みの time_shift は Go 1.25 以上でリポジトリ直下から実行できる。生成部分だけを表示する。`--check` は保存済みの通常順960入力を再生成し、MLXの出力との一致と正解数を別々に数える。

```sh
make cli
build/pillm phrase '澪の姉は葵。凛の姉は結。夜は家、夕は浜、昼は山、朝は庭。凛の姉の予定（昼の前）：'
build/pillm phrase --check
```

[Go版の集計](../replay/README.md)では、保存済みの出力と照合し、順序変更の影響も検査する。
入力は例と同じ40文字の書式。凛澪杏結葵楓のうち異なる4名、森海山庭家浜のうち異なる4か所、朝昼夕夜を1度ずつ指定。末尾には1人目か3人目の姉の「日記」か「予定」を指定。朝の前と夜の次は教材外。任意の日本語は扱えない。

## 実験

- 共通の合成教材12,000件を使い、独立初期化の因果Transformerごとに異なる文字位置だけで損失を計算。文法は助詞、句読点、時制と終了、人物は姉の名前、時系列は時刻と場所、語彙は場所に対応する動作句を担当。全員が同じ文章を読む。役割は学習時に指定。前の関係推論実験のWhiteMatterや専用の状態遷移表は使用していない。
- 学習済みの4個を凍結し、別途抽出した1,024件で直前の文字ごとの配分表（52×4）を学習。推論では4分布の加重平均から最大確率の1文字を選び、自身の出力を次の入力にする。終了記号まで最大13トークン。正解、役割、語彙制約、文型補正は与えない。終了できない場合は未完と表示する。
- 人物・時刻・場所の番号の和が6の倍数の組を保留。学習と配分学習に出ていない24組×2時制を960入力で評価。全文一致には終了も必要。場所から動作は一意に決まり、書式も固定。seed 41の探索実験。試行間で深さ、更新数、教材が異なり方式一般の優劣は結論できない。
- gate は各3,900の2層版、equal は均等、soft は学習配分62.5%と均等配分37.5%の補間。person3 は人物を3層3,924に変更。person_aux は質問中でも人物を予測する補助損失を追加。joint、large、large3 は単一モデルで順に3,900、14,136、15,624。
- swap は冒頭の人物2組の順序を交換、reverse は時刻の列挙を反転。いずれも gate_person3 基準。large3_reverse は順方向で学んだ単一モデル。入力の変換は[集計コード](../../internal/replay/diary.go)を参照。JSONLのpromptは変換前。
- 追加検証の time3 は時刻をランダム順にした教材で学習した3層版。time_shift は同じ教材と規模で各層の1ヘッドだけ2文字前のキーと現在の値を対応させる。「朝は庭」の文字間隔に合わせた設計。両者とも gate_person3 の人物・文法・語彙・配分表を再利用。末尾の random は毎問ランダムな順、reverse は逆順。デモは time_shift（合計15,856）を使用。

## Goでの再学習

公開した試行の再集計には `make report` を使う。以下はリポジトリ直下での[Go版の学習例](../../TRAINING.md)。学習結果は `build/train/` に保存し、過去の成績や画面は更新しない。

```sh
make cli
build/pillm prepare exercises
for tag in grammar person time lex joint large; do
  build/pillm train "$tag" --batch 64 --steps 2500 --seed 41
done
build/pillm train person3 --batch 64 --steps 4000 --seed 41
build/pillm train person_aux --batch 64 --steps 3500 --seed 41
build/pillm train large3 --batch 64 --steps 4000 --seed 41
build/pillm train time3 --batch 64 --steps 5000 --seed 41
build/pillm train time_shift --batch 64 --steps 5000 --seed 41
build/pillm train fit-gate --time time gate41 build/train/grammar-tf-41/model.safetensors build/train/person3-tf-41/model.safetensors build/train/time-tf-41/model.safetensors build/train/lex-tf-41/model.safetensors
```
