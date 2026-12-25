# Pi Zero Wで先読みと反復ペナルティを併用する

Qwen2.5-Coder-0.5B-Instruct、4bitのQW41 C、CPU＋GPUのY、BF16のKVキャッシュを使った。重みを変更せず、生成中の選び方を切り替える。[研究ノート](../2026-12-25-qwen-trio-penalty.md)に仮説、文献、実施順と判定を記録した。[手元の対話コマンド](../../ja/sarashina/QWEN.md#先読み付きの反復ペナルティ)も参照。

|条件|オプション|対象|
|---|---|---|
|A|なし|元の先読み付きgreedy|
|B|`--repeat-penalty=1.05`|この回答で出た全ID|
|C|`--repeat-penalty=1.10`|この回答で出た全ID|
|D|`--repeat-penalty=1.20 --repeat-ngram=4`|この回答の中で直前3個と同じ並びの直後に出たID|

例えば「甲 乙 丙 丁 甲 乙 丙」まで出た場合、Dで次に減点するのは「丁」。ここでは1文字が1トークンと仮定している。1回の選択で同じIDには1回だけ掛ける。上位の候補が入れ替わらなければ繰り返しも出る。DはBやCと係数も違う。

## 結果

確認用8問を順序を反転して2巡。7,339位置で候補2件とその点数が再現した。時間は2巡の合計で算出し、反復率は各問を一度だけ数えた。

|条件|継続生成|反復率|長さを揃えた反復率|先読み採用率|平均応答時間|
|---|---:|---:|---:|---:|---:|
|A|12.93個/秒|35.74%|26.12%|85.22%|21.95秒|
|B|12.43個/秒|28.34%|19.31%|82.37%|23.02秒|
|C|12.18個/秒|25.56%|17.99%|79.85%|22.28秒|
|D|12.17個/秒|15.82%|10.91%|78.84%|22.59秒|

8問全てでDはAより反復率が下がった。説明の言い換えによる反復や誤答は残る。別に測った元のGoの例ではAが256個の上限、Dが128個の出力と終了記号1個で止まった。[対話での出力](device/probe/chat.txt)も同じ。

## 記録を読み直す

リポジトリのルートで次を実行すると、保存したログをGoで再集計して同梱のTSVと照合する。実機、重み、QEMUは不要。HTMLは1ファイルで、生成文はエスケープしたテキストとして表示する。通信やスクリプトは使わない。

```sh
p=experiments/2026-12-25-qwen-trio-penalty
bash "$p/verify.sh"
open build/qwen-trio-penalty/tables/report.html
```

オリジナルのトークナイザが手元にある場合は `bash "$p/verify.sh" --tokenizer build/asm-comparison/qwen-0.5b` とすると質問の符号化と出力の復号も独立に検査する。入力ファイルは[開発4問](dev.txt)と[確認8問](heldout.txt)。

|ファイル|読み方|
|---|---|
|[summary.tsv](summary.tsv)|条件別の合計。`old` は変更前の4問、`dev` は同じ4問、`check1` と `check2` は別の8問を2巡。`combined` は確認2巡の実測総量なので、内容の件数は `check1` の8問で読む|
|[questions.tsv](questions.tsv)|質問・巡・条件ごとの生の分子と分母。反復の周期と完全な連続部分の長さは出力ID単位|
|[segments.tsv](segments.tsv)|長い周期反復で終わる例の事後分析。発行間隔が10 ms未満の数と実機が数えた採用数が一致するか検査した。先頭の1個は除外|
|[diagnostics.tsv](diagnostics.tsv)|コードと説明の内訳、Aより重複率が下がった・同じ・上がった問題数、1問除外時のAとの差の範囲（ポイント）、Aと同じ出力が続いた区間の速さ、16個単位で見た重複率。確認の各巡を分けた追加分析|
|[score-differences.tsv](score-differences.tsv)|Aと同じ生成履歴で両条件とも上位2候補に残ったIDのうち、Aの点数をMacで補正してもビット一致しなかった全件。開発例の3件を残し、確認用8問は完全一致を検査|
|[device](device/)|RAM転送の記録、各巡の測定前後の状態、実行順、各質問のUSB記録。例として[Goの補正なし](device/dev/4-A.log)と[条件D](device/dev/4-D.log)。[probe](device/probe/)は採点経路の検査専用|
|[sim](sim/)|QEMU上の2問の補正あり・なしと、同じ質問を入力キャッシュ有効で2回送る対話。実機の速度集計には含めない|

継続生成の速度は最初の1個を除く総生成数を機器の継続時間の合計で割る。終了記号も1個に数える。`mean_first_s` は入力から1個目までの平均、`total_s` は全回答の機器内時間の和、`wall_s` はMacで要求を送ってから完了までの和。実験の合間の冷却は含まない。

ログの `TEXT` 行は元のバイト列を含む。上限がUTF-8文字の途中に来る場合があるので、表示時は `RESULT` 行を読む。Macのawkで直接抽出する際は `LC_ALL=C` を使う。各位置の元のバイトは `PIECE` 行の16進数からも読める。

`rep4_pct` は出力から終了記号を除き、1個ずつずらした4個の窓が同じ回答で2回目以降だった数を全窓数で割った百分率。`common_rep4_pct` では質問ごとに最短の回答の長さで打ち切る。各条件の文章は異なり得る。`identical_*` はAと比較条件で最初に異なるIDが出る直前まで。初回と終了記号を除く。境界をまたぐ先読みの影響は残る。

`accepted_pct` は採用数÷提案数。`second_pct` は採用数÷継続出力数。2位置を同時に処理し、採用できた2個目だけ次の全層計算を省くため、`forwards` は継続出力数から採用数を引いた値。処理の内訳や文章、長さが変わるため、`us_per_forward` は補正関数単独の時間にはならない。

## どう実装したか

1. [ルールとビット集合](../../ja/sarashina/src/qwen/penalty.rs)を要求ごとに切り替える。通常位置と先読み位置にそれぞれ151,665ビット分（32ビット切り上げ）の表を確保した。係数込みで両方の合計は37,928バイト。履歴は出力済みのIDを参照する。質問と前の要求は含めない。
2. [先読み側](../../ja/sarashina/src/qwen/twin.rs)は1個目の候補を仮に加えた履歴で2個目を採点する。補正後の本体が1個目を退けたら2個目も捨てる。仮の履歴は確定列に書き込まない。
3. [語彙候補](../../ja/sarashina/src/qwen/hot.rs)と[候補の再計算・末尾の語彙](../../ja/sarashina/src/qwen/rescue.rs)で順位を選ぶ前に減点する。GPUの全語彙探索で上位2件しか残っていないときは、どちらかを減点するなら全点数を取り直す。元の語彙の絞り込みは近似で、元モデルと同じ出力を保証しない。
4. [USB](../../ja/sarashina/src/usb.rs)は `qwen-dev3` で機能を区別。モードと長さの間の `%4120` は4個の並びで係数1.20を示す。指定を省略すると補正なし。Macは旧版への補正要求を送らず、`--sample` との併用を拒否する。QEMUのCPU経路でも同じ規則を通す。

## 再測定

[QW41のビルド手順](../../ja/sarashina/QWEN.md#変換とビルド)でモデルを用意してから実行する。QEMUはCPUだけで検査する。`sim.sh` の出力先は存在しないディレクトリを指定する。

```sh
make qwen-trio-penalty
p=experiments/2026-12-25-qwen-trio-penalty
b=build/qwen-trio-penalty
bash "$p/sim.sh" "$b/sim-replay"
```

実機を使う以下の手順はUSBを占有する。他の対話を閉じ、動作中のRAMを切り替えてよい場合に実行する。SDへの書き込みは行わない。電源を切るとSDの起動版に戻る。温度・クロック・機器のエラーを検査して中断するため、異常時はログを残し、状態を確認してから別の出力先でやり直す。

```sh
./build/pillm dev plan --if-changed "$b/boot/kernel.img" build/qwen/boot/model.sfm
./build/pillm dev run --if-changed "$b/boot/kernel.img" build/qwen/boot/model.sfm
./build/pillm dev ask --qwen --length 1 '1'
./build/pillm dev status
# 実際の image_crc が違う場合は、バイナリの差を確認する
bash "$p/run.sh" dev    616d01b8 "$b/replay-dev"
bash "$p/run.sh" check1 616d01b8 "$b/replay-check1"
bash "$p/run.sh" check2 616d01b8 "$b/replay-check2"
# 集計対象外の数字列と対話コマンドの確認
bash "$p/probe.sh" "$b/replay-probe"
```

`run.sh` は転送や再起動をしない。対象のUSB機器が1台で、事前のGPU照合を終えている必要がある。開発用の最初の4問で[旧版の記録](device/old/)と出力ID、次点、両点数を比較する。確認用は各問で順序を回し、2巡目は同じ問の条件順を反転する。質問順は共通。実機での旧版の再測定には以前の `ce4a11c` の `qwen-trio-ffn-span`（5e665404）が必要。新しいログを既存のログと混ぜない。

- 旧版のSHA-256は `d6f95ea4bf3166dd6b8436acd9cd90aaeca73047663d1a678a4eb88e2fdc1038`。
- 実験版は[7,194,332バイト](device/image.txt)。SHA-256は `3ca221d677d151b4799661b774d074a028d51b2ed8021bc0bcc73d15ab958926`。
- 重みのCRCは `be34a60c`、309,012,032バイト。[ビルド用スクリプト](../2026-12-25-qwen-10tps/prepare.sh)でQW41と先読み器のSHA-256を確認する。
