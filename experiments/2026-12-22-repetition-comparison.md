# 反復と人物の実験を手元で比較する

2026-12-22。Macで生成した結果を後で読み直すための手引き。実験ごとの計画と判定は各リンク先にある。追加学習の比較は、特に記さない限り999,492パラメータのWhiteMatter。幅96、5層を2周、2周目のQとVにLoRA。訓練と評価は日本語Wikipediaと青空文庫。数字が同じでも試験に使う書き出しが異なる表同士をそのまま引き算しない。

## 最初に見てほしい3例

手元で比較画面を作成済みなら、`open build/repetition-learning/index.html` で開く。[画面を作る手順](#保存した出力を並べる)も下にまとめた。

1. **短い反復が減った後、長い反復が残った。** [失敗例も学習した Fixed](2026-12-21-repetition-learning.md) で、48字以内に短い周期が出る文章は通常学習の578本から203本に減った（各768本）。[別の書き出しで128字まで](2026-12-22-long-repetition.md)延ばすと、Fixed でも同じ12字以上を書き直したものが750/768本あった。
2. **名前が合っていても、役割を逆にすると間違えた。** [傘の貸し借り](2026-12-22-return-story.md)で本文から名前を写せるようにすると、初見の人物で二文とも正しい出力が253本から875本に増えた（各2,304本）。ただし、貸す人と借りる人を交換しても、1,152組中554組は出力が一字も変わらなかった。試行123の「康志」と「智司」がその例。
3. **抑えすぎると、原文どおりに書けない。** [生成した部分だけを抑制](2026-12-22-input-output-repeat.md)した Calm では、128字の中で同じ12字以上を再び書いた例が370本から0本に減った（各384本）。一方、原文を読み進めて同じ4字をもう一度書くべき927か所では、最後の1字の正解が361個から215個に減った。

各行で使ったのは同じ書き出しを3試行に与えた延べ数。原文を与える採点と、自分が書いた字だけで続きを生成する試験を分けて読む。数値は文章の意味が通るかを直接測ってはいない。

## 好きな書き出しを送る

生成するものは応答ではなく文章の続き。手元の重みを使うのでPiの接続や外部サービスへの送信は不要。コマンドはリポジトリ直下。例の重みは[反復対策](2026-12-21-repetition-learning/README.md)で作る。学習用の入力、重み、生成した全文はGitに入れない。

```sh
make cli
prompt='小さな駅で二人は別れた。その翌朝、'
for model in Plain Fixed Refresh
do
    printf '\n%s\n%s' "$model" "$prompt"
    ./build/pillm pixel --chars 128 "build/repetition-learning/${model}-42" "$prompt"
done
```

`--chars` は正の整数を取る。入力を除く文字数で、出力の最後には表示用の改行が付く。入力で辞書にない記号はUTF-8の各バイトを使う。出力は辞書の文字だけを候補にして最高得点の1文字を選び、同点なら辞書で先の文字を優先。推論中の反復ペナルティやサンプリングは使わない。48字の短い試験なら128を48にする。学習で見た長さは64ステップまで。長く出力できることと正しく続くことは違う。

### モデルの場所

`-42` のほかに `-77` と `-123` がある。試行を変える場合は比較する両方で同じ番号にする。

| どの違いを見るか | 拡張子を除いたパス | 条件 |
|---|---|---|
| [学習中に削りながら広げる](2026-12-21-prune-grow.md) | `build/prune-grow/Target-42` | 以下の出発点。最初から幅を固定し12,288更新。比較ではBaseと表記 |
| [反復だけを負の例にする](2026-12-21-repetition-learning.md) | `build/repetition-learning/Fixed-42` | Plainは通常文だけ、Fixedは追加学習前の重みで失敗例を採り、Refreshは採る重みを更新 |
| [人物の正しい再利用](2026-12-22-context-reuse.md) | `build/context-reuse/Joint-42` | Roleは人物の問題を足した条件。Jointは反復の負例も使う |
| [離れた4字の重複](2026-12-22-repeated-spans.md) | `build/repeated-spans/Span-42` | Spanは重複4字、Replayは過去の失敗例も使用、SpanReplayは両方 |
| [128字まで延長](2026-12-22-long-repetition.md) | `build/repetition-learning/Fixed-42` | 最初の反復対策と同じ重みを、初めて使う書き出しで採点 |
| [名前の文字と参照位置](2026-12-22-answer-position.md) | `build/answer-position/Point-42` | Writeは名前と句点、Pointは正しい位置も教えた条件 |
| [同じ文章と新しい文章](2026-12-22-more-prose.md) | `build/more-prose/New-42` | Againは既読の文章、Newは新しい箇所を同じ文字数だけ追加 |
| [文型の組み替え](2026-12-22-recombination.md) | `build/recombination/Cross-42` | Crossは前提と問いの表現を片方ずつ変更した教材も学ぶ。Bothはその出力と本文を混ぜる |
| [傘を返す二文](2026-12-22-return-story.md) | `build/return-story/Locate-42` | Newを出発点に、Calmは反復対策、Scriptは物語も追加し、Locateは位置も学習。Relayは本文からも文字を出す |

## 本文に出てきた名前を正しく書けるか

[名前の組み替え実験](2026-12-22-recombination.md)では、PointとCrossにそれぞれ専用の97個の係数を加える。先頭からの計999,589個で、本文中のどの文字をどれくらい直接出力に回すかを決める。使う係数は `--gate` で指定する。重みや語彙が違うモデルには使えない。

```sh
prompt='康彦が剛太に傘を渡した。それは、ずっと昔の出来事だ。傘を渡したのは'
model=build/answer-position/Point-42
./build/pillm pixel --chars 3 "$model" "$prompt"
./build/pillm pixel --chars 3 --gate build/recombination/Copy-42-gate.json "$model" "$prompt"
```

試行42の480番。1行目は「康太。」、2行目は「康彦。」。名前の1字目が正しくても、次に見慣れた組み合わせを出すことがある。481番の「孝也が健樹から傘を受け取った。それは、ずっと昔の出来事だ。傘を渡したのは」には両方とも「健也。」と答えた。

```sh
./build/pillm pixel --chars 3 --gate build/recombination/Both-42-gate.json build/recombination/Cross-42 "$prompt"
```

2行目に対応する条件がCopy、後の例がBoth。各モデルは個別に訓練・評価する。人名を含めて任意の書き出しが使える。辞書外の漢字をそのまま写す機能はない。実験では3字の手前で句点を出した場合はそこまでを採点した。コマンドは常に指定の文字数まで続きを書く。

## 答えが読点一つで変わった例

[挿入文の長さ](2026-12-22-gap-length.md)の試行77。人物も問いもそのままで、間に入れた文の「この話は」の直後に読点を一つ足す。

```sh
for gap in 'この話は古い日記に残っている。' 'この話は、古い日記に残っている。'
do
    prompt="康彦が剛太に傘を渡した。${gap}傘を受け取ったのは"
    printf '%s\n' "$prompt"
    ./build/pillm pixel --chars 3 --gate build/recombination/Copy-77-gate.json build/answer-position/Point-77 "$prompt"
done
```

手元の結果は「剛彦。」から「剛太。」に変わった。1本目では登場した二人の名前を1字ずつ組み合わせてしまった。この2例だけから、読点の一般的な効果は判断できない。

## 二文目で誰が出てくるか

[貸し借りの物語](2026-12-22-return-story.md)で使う初見の名前の例。二人の役割を固定したまま、返却日を過ぎているかだけを変える。

```sh
for when in '返す日が来た。' '返す日を過ぎた。'
do
    prompt="康志は智司に傘を貸した。二人は家へ帰った。${when}その時、"
    printf '\n%s\n' "$prompt"
    for model in Script Locate
    do
        ./build/pillm pixel --chars 32 "build/return-story/${model}-42" "$prompt"
    done
    ./build/pillm pixel --chars 32 --gate build/return-story/Relay-42-gate.json build/return-story/Locate-42 "$prompt"
done
```

手本の1本目は「智司は康志に傘を返した。康志はそれを受け取った。」、2本目は「康志は智司に傘を返すように言った。智司はうなずいた。」。実験では生成した二つ目の句点までを比較する。句点が二つなければ32字で止める。上のコマンドは32字を出すので、もし三文目があれば採点から除く。

## 書き出しだけを参照する

[原文とキャッシュの検査](2026-12-22-prompt-cache.md)のBase、試行42の例。次の順でRaw、Count、Keyに対応する。

```sh
model=build/prune-grow/Target-42
prompt='小さな駅で二人は別れた。その翌朝、'
./build/pillm pixel --chars 64 "$model" "$prompt"
./build/pillm pixel --chars 64 --recall 0.03,0 "$model" "$prompt"
./build/pillm pixel --chars 64 --recall 0.06,12 "$model" "$prompt"
```

最初の数は書き出しから混ぜる確率の割合で0〜1。後ろは状態の似具合を何倍にしてsoftmaxを取るかで、0なら頻度だけを見る。Keyの例では元のモデル94%、書き出し6%。[開発用の表](2026-12-22-prompt-cache/development.csv)で、各モデルの `selected=true` の行を使う。この値は手元のモデルと試行に合わせたもので、他のモデルに適する保証はない。

最初の一字にはその前の状態がない。2トークン目以降の最後の31か所だけを使い、バイトで表した未知の文字は写す候補に加えない。使える文字がなければ元の予測だけを使う。入力中の数字や記号も文字表に含まれていれば対象。後で自分が書いた字は記憶に追加しない。試験の入力は32字で辞書外の文字を含まない。上の短い書き出しは手動確認用。生成された出来事や年号は正しいとは限らず、反復も起こる。

### 書き出しを参照する割合を1字ずつ変える

[7個の係数](2026-12-22-recall-weight/README.md)を出力してから、同じ書き出しで固定6%の Key と、割合を学習した Switch を比較する。混合率の上限は50%。同じ試行の学習済みの重みと文字表だけが使える。

```sh
model=build/more-prose/New-42
prompt='小さな駅で二人は別れた。その翌朝、'
./build/pillm pixel --chars 64 --recall 0.06,12 "$model" "$prompt"
./build/pillm pixel --chars 64 --recall-weights build/recall-weight/New-42-weights.json "$model" "$prompt"
```

[Newの試験](2026-12-22-recall-weight.md)では、原文に沿った正解が151字増えた。内訳は、書き出しにあって記憶した字が262字増、記憶にない字が111字減。自力で書いたときには、入力と同じ4字の並びが出力中の2.64%から23.53%に増えた。入力を思い出すことと、話を先へ進められることを分けて観察したい。`--recall-weights` は `--dampen` や `--gate`、`--recall` と組み合わせない。

上の手動例では、Key が「その後、その後、その後、」と始めるのに対し、Switch は「その翌日、その翌日の日本左衛門の方へ、その翌日の日本左衛門の方へ、」と続けた。「翌」は拾えても、なぜそこに日本左衛門が現れたのかは分からない。これは別の短い入力での動作確認で、集計には含めていない。

## 入力の文字を使い、自分で書いた並びの反復を抑える

[128字の比較](2026-12-22-input-output-repeat.md)に使った `--dampen` を足すと、既に生成した並びを続けようとしたときだけ、候補の確率を下げる。入力は罰則の対象に入らない。入力を参照する `--recall` との組み合わせも試せる。

```sh
model=build/more-prose/New-42
prompt='小さな駅で二人は別れた。その翌朝、'
./build/pillm pixel --chars 128 --recall 0.06,12 "$model" "$prompt"
./build/pillm pixel --chars 128 --recall 0.06,12 --dampen "$model" "$prompt"
```

この2行はKeyとMixの比較。どちらも抽選をしない。必要な語の繰り返しまで抑えることがあるので、指定しない限り無効にしている。

## 保存した出力を並べる

3試行をまとめて見たいときは `build/repetition-learning/index.html` をブラウザで開く。[実験ノートの集計](../internal/train/repinspect_index_darwin_test.go)は保存した数値の表だけを読み込み、分母と件数を照合する。文章、人物、生成方法、またはすべてで絞り込める。個別の試行に切り替え、ばらつきが大きいところは「実際の出力を比べる」から該当する試行を見る。合計欄は同じ試験の3回分を足した延べ数である。

生成をやり直さず、試行と条件を選んで同じ書き出しを見比べる。[集計用Goコード](../internal/train/repinspect_darwin_test.go)は保存した入力・生成文とハッシュを照合して、[表示用のひな形](../internal/train/testdata/repinspect.html)に必要な分だけ埋め込む。出力はブラウザで直接開ける。テキストを含むので配布用にはしない。

```sh
show_repetition_cases() {
    REP_REPORT="$1" go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionReader$'
}
show_repetition_cases ul
show_repetition_cases all
show_repetition_cases prose
show_repetition_cases position
show_repetition_cases recombination
show_repetition_cases long
show_repetition_cases story
show_repetition_cases cache
REP_GAPS=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionGapReader$'
FR_READER=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionOutputReader$'
RP_READER=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionReuseReader$'
RD_READER=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionDistanceReader$'
AW_READER=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionWeightReader$'
REP_INDEX=all go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionIndex$'
```

- `ul` は最初の反復対策だけ。出力は `build/repetition-learning/first-comparison.html`。
- `all` はそこに予備の通常文、重複4字の試験、人物教材の試験を加えて `build/repetition-learning/compare.html` を作る。`prose` はさらに地の文の2分割も加え、同じ場所へ上書きする。
- `position` は参照位置を教えた試験とその正解位置に割り当てた確率を `build/repetition-learning/position.html` に出す。文字の出力に正解は渡さない。2文字目の位置を診断するときだけは、1文字目を正しく書いたと仮定する。
- `recombination` は同じ漢字で作った既知名Kと初見名Uの比較を `build/repetition-learning/recombination.html` に出す。2つの数字は前提と問いの文型を表す。コピーの割合は正しい名前を与えた場合に、それぞれの文字で過去の出力候補に回す合計確率。
- `long` は128字まで生成した追試を `build/repetition-learning/long.html` に出す。冒頭、中盤、後半、全文を切り替えるとハイライトと集計値が変わる。「全文での反復」だけは128字のどこかに反復があった本数を示す。
- `story` は貸し借りの二文、通常文からの128字、無関係な文章に「。その時、」を足した後の32字を `build/repetition-learning/story.html` に出す。最後の試験では貸し借りの教材で使った表現が新たに出た例、逆に消えた例を選べる。
- `cache` は[普通の書き出しを参照する実験](2026-12-22-prompt-cache.md)での64字を `build/repetition-learning/cache.html` に出す。入力だけを参照する場合と自分の書いた字も含む場合で、出力と反復がどう変わるかを見る。上の3番目の数字は、出力中の4字窓が入力にも存在する割合。
- `REP_GAPS=all` は挿入の長さを変えた質問と回答を `build/repetition-learning/gap.html` に出す。探索の「記録」で試行77と15字・16字を選ぶと、上の二人の例を含め、4問のどこが変わったかを確認できる。最初の3試行だけを使う `REP_GAPS=pilot` の出力は `gap-pilot.html`。
- `FR_READER=all` は入力の参照と出力の罰則を比べた128字の試験を `build/repetition-learning/output.html` に出す。Goldを選ぶと実際の原文と並べられる。
- `RP_READER=all` は[短い言葉を一度だけ再使用できるようにした試験](2026-12-22-short-reuse.md)を `build/repetition-learning/reuse.html` に出す。下線は同じ4字の2回目以降の末尾。初期表示では3回目以降に色が付く。MixとOnceを選ぶと、原文の続きを与えた場合に正解・不正解が変わった最初の字を各方向に一つずつ、該当する例の下に出す。自力で書いた2本とは別の試験である。
- `RD_READER=all` は[語句が再登場するまでの距離](2026-12-22-reuse-distance.md)を `build/repetition-learning/distance.html` に出す。2回目が前回から16字以内か17字以上かで、次の字の正解数を分ける。MixとFarを選ぶと正誤が変わった最初の字も読める。
- `AW_READER=all` は[記憶の割合を学ぶ実験](2026-12-22-recall-weight.md)を `build/repetition-learning/memory-weight.html` に出す。常に6%に固定する Key、同じ学習用の文から一定割合を選ぶ Fit、文字ごとに変える Switch を同じ入力で比べる。

上の集計は選択された試行と資料の全件。下の絞り込みでは、同じ入力での改善と悪化をどちらも探せる。周期が消えても別の言い回しで同じ内容を繰り返すことがある。BPCは原文を与えて採点するため、表示されている生成文そのものに対する採点ではない。

## 3連続にはならなかった長い反復も探す

2026-12-22 07:01 JST。New-42で「体の下には、体の下にある。」が何度も出た。間に「そのため、」が入るため、短周期で3連続した箇所はない。[負例の単位を変えた時の調査](2026-12-22-repeated-spans.md)でも、連続回数と出力内の同じ並びの出現回数を分けている。ここではこの例を見た**後**の探索として、短周期の検出から漏れた文を読むために絞り込みを追加する。訓練・主判定・選んだ重みには影響させない。

生成部分の選択区間で、互いに重ならない2か所に現れた最長の連続文字列を探す。12字以上を目印にする。1字の24連続でも12字が2か所あると数えるので、短い周期もあったかを別に出す。句読点・漢字も各1字。引用、固有名詞、意図した繰り返しも数える。「12字」は例を探す便宜上の区切りで、日本語の良さの基準でも事前計画の閾値でもない。

07:02〜07:04 JST。総当たりの別実装と長さ0〜10の2文字種の全列、23・24・25・128字の同一字列、上の例で位置と長さを照合した。画面上部の「反復の見方」で「短い周期」「同じ12字以上が2か所」「短い周期なしで12字以上が2か所」を選べる。表示中の条件で両方の一致位置を確認できる。各HTMLと同じ場所の `*-phrases.csv` に数値も出力する。

| 既存の評価データ | 方式 | 生成長 | 短い周期 | 同じ12字以上 | そのうち短い周期なし | どちらか一方以上 |
|---|---|---:|---:|---:|---:|---:|
| [最初の試験](2026-12-21-repetition-learning.md) | Plain | 48 | 578 | 602 | 92 | 670 |
| 同上 | Fixed | 48 | 203 | 371 | 227 | 430 |
| [重複4字の試験](2026-12-22-repeated-spans.md) | Plain | 48 | 600 | 615 | 71 | 671 |
| 同上 | Span | 48 | 158 | 332 | 232 | 390 |
| 同上 | SpanReplay | 48 | 184 | 299 | 189 | 373 |
| [長文での追試](2026-12-22-long-repetition.md) | Plain | 128 | 687 | 766 | 80 | 767 |
| 同上 | Fixed | 128 | 484 | 750 | 274 | 758 |
| 同上 | Refresh | 128 | 482 | 758 | 278 | 760 |

各行は256本×同じ3試行。128字のFixedで短い周期が出なかった284本のうち274本には、同じ12字以上が2か所あった。PlainからFixedにしたとき、短い周期を含む出力は203本減ったが、両方を避けられた出力は1本から10本にとどまった。短い周期を減らしても長文が重複だらけになる問題が残る。48字と128字では比較できる箇所の数も違う。文字数の違う行を直接比較して改善量としない。

## このモデルの行列はどれくらい大きいか

2026-12-22 07:43〜07:45 JST。学習済みの `New-42.safetensors` と `Cross-42.safetensors` のヘッダーを確認した。両方とも名前・形・精度が同一の66テンソル、FP32で999,492要素。重みだけで3,997,968バイト、約3.81 MiB。学習時の勾配、AdamWの状態、途中の出力は別に必要になる。

1文字は96次元。1行1文字、重みは出力次元×入力次元で保存し、右から掛ける時は転置する。行数をRとすると、学習の主な積は次のようになる。文字を1つずつ読み進めるときはRが1になり、行列とベクトルの積になる。

| 使う場所 | 保存した重み | 入力 → 出力 | 重みの個数 |
|---|---:|---|---:|
| 注意の問い合わせ、出力投影 | 96×96 | R×96 → R×96 | 各5枚、計92,160 |
| 中間層のupとgate | 320×96 | R×96 → R×320 | 各5枚、計307,200 |
| 中間層のdown | 96×320 | R×320 → R×96 | 5枚、153,600 |
| 入力と出力で共有する文字表 | 4,352×96 | 出力では全行×96 → 全行×4,352 | 1枚、417,792 |
| 鍵・値の混合、2周目のLoRA、正規化など | 48×96、10×288など | 経路による | 計28,740 |

文章の追加学習は8系列×64位置。人物の訓練は通常文6、人物4、反復の負例2の12系列×最大64位置。長さが違う例は埋めて、正解のない位置を損失に入れない。偶数・奇数で処理を分けるため各回の中間層はそれぞれR=256、384。注意は12ヘッド、各8次元。1回のスコア計算で1系列1ヘッドに確保するのは32行×64列で、未来は参照しない。最後に全位置を戻し、出力の積だけは512行または768行。出力の一時領域だけで8.50 MiBと12.75 MiB。これは最大の**重み**の1.59 MiBより大きい。

出力では辞書4,096文字と入力用バイト256種類をまとめて計算し、貪欲生成は文字部分から選ぶ。5層の同じ行列を何度も使うので、モデルの要素数と、1文字を出すまでの積和回数は一致しない。行列全体の大きさと、[実験用Metalのカーネル](../internal/train/testdata/prune_tile.metal)が1スレッドでまとめて出す4×4という単位も別のもの。

[モデルの定義](../internal/train/pixel.go)・[偶数・奇数の計算](../internal/train/graph_darwin.go)・[Metalの出力層](../internal/train/pixel_darwin.go)・[人物のバッチ](../internal/train/answer_position_loss_darwin_test.go)・[逐次生成](../internal/train/pixel_generate.go)。

### いちばん大きな行列が、いちばんたくさん計算する場所なのか

09:54〜09:55 JST。New-42、Cross-42、Locate-77の各保存ファイルから[Metalの実行計画を列挙](../internal/train/repinspect_matrices_darwin_test.go)し、次元を照合した。最初はコンパイル済みの検査をリポジトリ直下から直接実行してパスを誤った。Goのテストと同じディレクトリで実行し直し、3ファイルとも以下の値になった。ここで数えるのは**学習の順伝播の線形層に必要な積和**だけ。1回掛けて足す操作を1回とし、注意スコアと値の合成、正規化、要素ごとの演算、逆伝播、重み更新は含めない。実行時間の内訳ではない。

| 計算 | 8系列×64位置で実際に掛ける形 | 呼び出し数 | 積和 | 比率 |
|---|---|---:|---:|---:|
| 中間層で広げる2本 | (256×96) × (96×320) | 72 | 566,231,040 | 43.61% |
| 中間層で戻す | (256×320) × (320×96) | 36 | 283,115,520 | 21.81% |
| 全文字の得点 | (512×96) × (96×4,352) | 1 | 213,909,504 | 16.48% |
| 注意の問い合わせ・出力 | (256×96) × (96×96) | 72 | 169,869,312 | 13.08% |
| 鍵・値の混合とLoRA | 幅48、10、6、2、1を含む積 | 100 | 65,126,400 | 5.02% |

合計1,298,251,776回。12系列×64位置では左側の行数が256→384、512→768に増え、合計1,947,377,664回。文字表は重みだけで約42%を占める。一方、線形層の積和の約65%は幅96と320を往復する中間層が使う。1周で偶・奇・偶・奇の4回を処理し、最初の2回だけ最後の層の出力が不要なので、2周で (4＋4＋5＋5)×2 = 36 回分の層を計算するためである。各回の行数は全位置の半分。1文字ずつ生成する経路にはこの回数を当てはめられない。

```sh
# 実際の重みと照合。REP_MATRICESを省けば、同じ形のダミーの重みで確認できる。
REP_MATRICES=build/more-prose/New-42 go test -buildvcs=false -tags metal,pixelsampler -count=1 -v ./internal/train -run '^TestRepetitionMatrixPlan$'
```

### 実際の重みで積をどの程度省けるか

[FMatrix の検算](2026-12-22-fmatrix-review.md)では、同じ New-42 に対する初代 Zero の計測を集計し直した。FP32の重みをそのまま、行全体の差分と密な入力だけで扱うと、対象989,184要素のうち消せた積は28個。行別4ビット整数なら、元のゼロを除いた後で出力表はさらに19.42%、up・gate は6.96%、down は1.06%減った。これらは各配列を1回ずつ使ったときの計算量。上の表は Metal 学習時の実際の呼び出し回数を含む。
