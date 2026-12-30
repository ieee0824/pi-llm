# 通常のターミナルで2問を交互に6件ずつ処理

NUC11PAHi3、Qwen4-35B-A3B Q4_K_M、版 p、nt-ar-bc-du16-tvfast、4論理CPU、mix4、共通16位置を再利用。各組の最初にだけ60秒間リクエストを止める。各問で先頭の受信後に表示したトークン数を、最後の予測受信までの秒数で割った。停止は時間だけに含める。

[事前照合](results/audit/wire.log)は両方式で得点・経路が一致。CPU保護最長 165.165 μs。C（Python）は 94 入力、128 予測、B（日本語）は 94 入力、128 予測。通常の対話では得点全件の送信を要求せず、全予測の上位2件のIDと得点ビット、停止、CPU状態を検査した。

## 組の中での変化

表示 tok/s の中央値 [最小, 最大]。各問につき各区間4件。

|質問|1〜2件目|3〜4件目|5〜6件目|最初と最後の差|最初の勝数|
|---|---:|---:|---:|---:|---:|
|counts|10.516 [10.502, 10.550]|10.519 [10.512, 10.547]|10.526 [10.499, 10.550]|-0.10%|2/4|
|books|10.531 [10.509, 10.545]|10.520 [10.486, 10.549]|10.522 [10.512, 10.547]|+0.09%|2/4|

各問2%以上かつ3勝以上の事前基準で、直前の負荷に関する仮説の判定は保留。

1〜2件目で両問10表示 tok/s は達成。10以上の回数はcounts 4/4、books 4/4。

5〜6件目で両問10表示 tok/s は達成。10以上の回数はcounts 4/4、books 4/4。

## 全24件の実測

各欄は質問と表示 tok/s。リンク先は得点要求を切った実際の通信記録。所要秒は1件目開始から6件目の後処理終了までで、入力処理と毎回の接続を含む。

|組|直前休止 秒|1|2|3|4|5|6|所要秒|
|---|---:|---:|---:|---:|---:|---:|---:|---:|
|1|60.008|[C 10.502](results/terminal/block1-1.log)|[B 10.509](results/terminal/block1-2.log)|[C 10.515](results/terminal/block1-3.log)|[B 10.486](results/terminal/block1-4.log)|[C 10.499](results/terminal/block1-5.log)|[B 10.512](results/terminal/block1-6.log)|111.307|
|2|60.005|[B 10.524](results/terminal/block2-1.log)|[C 10.513](results/terminal/block2-2.log)|[B 10.515](results/terminal/block2-3.log)|[C 10.523](results/terminal/block2-4.log)|[B 10.521](results/terminal/block2-5.log)|[C 10.529](results/terminal/block2-6.log)|111.209|
|3|60.005|[B 10.545](results/terminal/block3-1.log)|[C 10.518](results/terminal/block3-2.log)|[B 10.524](results/terminal/block3-3.log)|[C 10.512](results/terminal/block3-4.log)|[B 10.522](results/terminal/block3-5.log)|[C 10.524](results/terminal/block3-6.log)|111.208|
|4|60.001|[C 10.550](results/terminal/block4-1.log)|[B 10.538](results/terminal/block4-2.log)|[C 10.547](results/terminal/block4-3.log)|[B 10.549](results/terminal/block4-4.log)|[C 10.550](results/terminal/block4-5.log)|[B 10.547](results/terminal/block4-6.log)|110.807|

全24件の継続生成は 10.522 [10.486, 10.550] 表示 tok/s、10以上は24件。生成要求から先頭予測の受信までは 4.372 [4.340, 4.413] 秒。先頭予測までの時間に質問文の符号化や接続、設定確認は含まない。

各処理の間隔は組の先頭で 60.005 [60.001, 60.008] 秒、組内で 0.0129 [0.0033, 0.0230] 秒。4組の処理時間は計444.531秒で 6.911 表示 tok/s。4回の休止計240.019秒を含め、全3,072表示に684.551秒、全時間あたり 4.488 表示 tok/s。この値には入力や接続を含む。待ち時間は実験の条件であり対話の既定には加えない。

[各予測の受信時刻とID](results/terminal/runs.jsonl)。組0は共通部の作成用で除外。
