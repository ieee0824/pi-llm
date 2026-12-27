# NUCで高速化と倍率圧縮が短い回答の正誤に与える影響を切り分ける

2026-12-27 JST、Codex。[LAN・速度・容量](2026-12-27-nuc-lan.md)および[Pi手法の移植と長文探索](2026-12-27-nuc-pi-speed.md)の後続。実機のEFIはLAN初版。

## 1. 仮説

15:32。観察。6予測の未使用3問では4条件で選択IDが一致したが、答えに至らない例があった。最大256予測の既存問題では最初に選択の差が現れた後、後続が異なる例がある。この差だけからどちらの答えが正しいかは分からない。

仮説。短い確定答えを求める独立問題では誤差の累積が小さいため、QW41のFP64からFP32への変更と、同じFP32のまま倍率をBF16にする変更は、それぞれ正解から不正解になる件数を少数にとどめる。Piから移した新内積の入力丸めについても同じ傾向を予想する。逆に僅差の候補で分岐し、短文でも複数の正解を失えば反例となる。全条件がほとんど解けなければ判断を保留する。

## 2. 先行研究の調査

15:32。検索語「LLM quantization flips correct wrong」「CRUXEval output prediction」で原論文の要旨と前者の付録A.4を確認した。

| 原典 | 参考にした点と限界 |
|---|---|
| [Duttaら、NeurIPS 2024](https://proceedings.neurips.cc/paper_files/paper/2024/file/e0e956681b04ac126679e8c7dd706b2e-Paper-Conference.pdf) | 圧縮後の正答率が近くても、正解を失った問題と新たに解けた問題が相殺されることがある。今回も双方向の変化を個別に数える。元論文のLLMと大規模な問題集による変化率は小規模な本確認へ外挿しない。 |
| [Guら、CRUXEval 2024](https://arxiv.org/abs/2401.03065) | Python関数の入出力の予測では、コード生成成績が良いモデルにも単純な失敗がある。本試験は独自の短い式の出力、算数、転記のみ。CRUXEvalの問題や得点を使わない。 |

仮説は維持する。合計正答数に加え、正解を失う方向と得る方向の両方、ID列、出力上限による不正解を記録する。

## 3. 実験

### 実行前の計画

15:33 JST。実験者が作った未実行の[24問と正解](2026-12-27-nuc-short-answers/cases.tsv)を固定した。英語でPythonの出力を尋ねる12問、日本語の計算8問、日本語の転記4問。追跡済みの実験・コードと全プロンプトの完全一致がないことを検索した。短い式や正解の既出、事前学習との重複は否定できない。データによる最適化なし。過去の開発問題は混ぜない。各条件で同じ順、1問当たり1回、greedy、上限8予測、EOSで停止。毎回文脈をリセットし、入力IDを照合する。実機は1台、1接続、20分以内。切断・異常は欠測。実機での新しいEFIの代用となる速度推計は行わない。

| 条件 | 装置と実行順 |
|---|---|
| A QW41 tile、B QW41 fast、C QW4B fast | NUC11PAHi3のLAN初版。3条件の開始位置を1問ごとに1つ巡回。 |
| D QW41 fast、E QW41 pi、F QW4B pi | Macのx86-64ホスト試験、Rosetta。1スレッド。元の入力ファイルとパネルのメモリ節約のために、QW41でDとEを交互に実行した後、QW4Bに替えて全問Fを実行。 |

主指標。出力はコードとして実行せず、EOSがあり、両端の空白のみを取り除いたUTF-8が表の正答と等しい場合にのみ正解。上限停止は不正解。A→B、B→C、D→E、E→Fの各ペアで、変更前に12問以上正解し、そのうち失う問題が1問以内ならこの集合で仮説を支持。2問以上なら不支持。基準が12問未満、または欠測があるペアは保留。併せて改善した問題、全文の選択ID一致、終了理由、種類別正解数、BとDの上位2候補と点数の一致を報告する。実機では初回秒数の中央値・範囲、入力込の予測/秒も記録する。少数の固定された問題であり、母集団の正答率や統計的な同等性は主張しない。

### 実行記録

15:34〜15:38 JST。実機72試行、226.37秒。3条件とも9/24正解、7件が上限停止。日本語計算は0/8だった。正しい計算でも問15のように「8×9 = 72」と式を併記して不正解になる例があり、上限で「19+17 = 3」と途中で止まる例もあった。

15:38、結果を見た後の追加探索。切断と書式の影響を切り分けるため、同じ計算8問を条件A〜Cの同じ巡回順、上限32で各1回実機に送る。先の8予測までの入力と選択・点数の一致を確かめる。主試験の正解数を変更しない。探索用にはEOSを必須として、前後の空白を除いた正答そのもの、または元の式と等号と正答だけが並ぶ場合を区別する。式の内部では半角スペースのみを無視する。自動採点では生成された式を評価しない。追加データを未使用問題として扱わない。

15:38〜15:40。Macで[同じ問題を解くx86-64試験](../nuc/src/host.rs)を単一スレッドで実行した。入力IDは全条件で一致。Dの全115予測でNUC実機のBと選択ID・次点ID・点数のビットまで一致した。P1のpiでは点数が変わった。各条件で、上限停止7件は全て計算問題。初回はINPUTから先頭TOKENまで、入力込速度はEOSを含む全115予測を各INPUTから最終TOKENまでの合計秒数で割った。

| 条件 | Python | 計算 | 転記 | 合計 | 初回中央値（範囲・秒） | 入力込予測/秒 |
|---|---:|---:|---:|---:|---:|---:|
| A 実機 QW41 tile | 5/12 | 0/8 | 4/4 | 9/24 | 3.946（3.677〜4.812） | 0.971 |
| B 実機 QW41 fast | 5/12 | 0/8 | 4/4 | 9/24 | 1.595（1.471〜1.919） | 2.142 |
| C 実機 QW4B fast | 5/12 | 0/8 | 4/4 | 9/24 | 1.592（1.468〜1.915） | 2.152 |
| D Mac QW41 fast | 5/12 | 0/8 | 4/4 | 9/24 | — | — |
| E Mac QW41 pi | 5/12 | 0/8 | 4/4 | 9/24 | — | — |
| F Mac QW4B pi | 5/12 | 0/8 | 4/4 | 9/24 | — | — |

[実機ログ](2026-12-27-nuc-short-answers/board.log)と[ホストログ](2026-12-27-nuc-short-answers/host.log)を[採点](2026-12-27-nuc-short-answers/score.py)した[問別出力](2026-12-27-nuc-short-answers/scores.txt)。A→B、B→C、D→E、E→Fは各ペアで正解の喪失0、改善0、ID列の一致24/24、上位2件の点数までの一致0/115。例えばPythonの問1は全条件が `31 - 13` に対して `28` と答えた。出力が揃っていても誤答を含む。

15:39〜15:40。追加の[実機ログ](2026-12-27-nuc-short-answers/math.log)と[探索結果](2026-12-27-nuc-short-answers/math.txt)。24試行、93.84秒。A、B、Cはそれぞれ8問で合計78予測、上限停止0。各条件で8予測までの64件は元の回答と点数・ID・出力バイトが全件一致した。全条件とも正しい式と答えが8/8、指定どおり答えの数字のみを返したのは0/8。長さを変えた同じ問いであり、主試験の判定を変更しない。ログは途中のPROGRESSを省き全INPUT、TOKEN、DONEを残した。

15:44追記。実機の主試験72件と追加24件の全てで、CLI側の `--timing` と外側の `stamp.py` で予測数・入力数を照合した。初回の秒数と最初から最後の予測までの秒数は、両時計測の差がそれぞれ最大0.000582秒、0.000581秒。いずれもMacでの計測であり、NUC側の演算だけの所要時間は分離できない。

### 再現

[LAN版の準備](../nuc/README.md#lan経由でモデルを交換する)に従い、QW41 tileを選び、QW4Bを前のモデルとして保持する。ファイルのSHA-256は[LAN実験](2026-12-27-nuc-lan.md)と同じ。cases.tsvは `ad8f6a38827741f9817018d687286aa2d0e888651314c25535cef0f6a4fc9ba5`。保存済み結果の再計算は最初の3行だけで済む。

```sh
q=experiments/2026-12-27-nuc-short-answers
python3 -B "$q/score.py"
python3 -B "$q/arithmetic.py"

set -o pipefail
out=build/nuc/short-answers
mkdir -p "$out"
python3 -B "$q/cases.py" |
  ./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --length 8 --timing --trace --timeout 20m 2>&1 >/dev/null |
  python3 -B experiments/2026-12-27-nuc-lan/stamp.py "$out/board-repeat.log"
python3 -B "$q/score.py" "$out/board-repeat.log"
python3 -B "$q/cases.py" --math |
  ./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --length 32 --timing --trace --timeout 20m 2>&1 >/dev/null |
  python3 -B experiments/2026-12-27-nuc-lan/stamp.py "$out/math-repeat.log"
python3 -B "$q/arithmetic.py" "$out/board-repeat.log" "$out/math-repeat.log"

export SARA_ASSETS="$PWD/build/qwen/assets" NUC_QW4B="$PWD/build/nuc/lan-tests/compact.sfm"
CARGO_PROFILE_RELEASE_PANIC=unwind cargo +nightly-2026-02-12 test --locked --release --lib -Zbuild-std \
  --target x86_64-apple-darwin --manifest-path nuc/Cargo.toml --target-dir build/nuc/x86-test \
  -- host::short_answers --ignored --nocapture --test-threads=1 |
  sed -e 's/^test host::short_answers \.\.\. //' |
  grep -E '^(CASE |COUNTS |[0-9]+\.[0-9]+ (INPUT|TOKEN|DONE) )' > "$out/host-repeat.log"
python3 -B "$q/score.py" "$out/board-repeat.log" "$out/host-repeat.log"
```

## 4. まとめ

全ペアを保留とする。正解を失った問題は0件だが、全基準条件が12問未満のため、品質維持の判定に必要な正解数に届かなかった。問題の種類が偏っており、1問1試行。短答で観察したID一致を[長文](2026-12-27-nuc-pi-speed.md)に一般化できない。

次の仮説。形式を指示する短い例を一つ見せ、EOSに到達できる上限にすれば、算数で書式違反が減る可能性がある。別の未使用問題で答えそのものと書式遵守を別々に評価する。
