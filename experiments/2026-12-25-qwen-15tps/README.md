# Qwen 0.5BのFFNと先読みをPi Zero Wで比較する

[研究記録](../2026-12-25-qwen-15tps.md)に仮説、参考にした実装、試行順、失敗、判定を残した。ここでは計測ログとビルド名の対応、MacとQEMUでの再現手順をまとめる。すべてリポジトリのルートから実行する。

## どの数字を比較するか

- [実機の全58条件](development.txt)は同じ開発用の5問、各1回。CとGoを最大64個、以前の3問を最大48個、greedyで入力再利用なし。全回答で268個のID、各質問の最初を除くと263個。機器内の経過時間に基づく。最速の `read2` は12.03424個/秒、うちCの1問は14.07273個/秒。初回を含む5問合算は6.33910個/秒。5問を見て選んだので、未使用の入力で同じ速度や出力を得られるとは限らない。
- [最初の4案](direct.txt)、[有力候補の内訳](leaders.txt)、[先読みが通った場合と残りの内訳](latency.txt)。`-pair.log` はCとGoの2問、`-prior.log` は以前の3問、`-long.log` はLRU 256個、`-cross.log` は以前の12問。`cross-pair.log` の `cross` は実装名。`widths-*.txt` は別ビルドでの2問の計数。`low` と `high` はGPUの完了を観測できた時間の下限と上限で、CPUとの重複を含む。`qkv+o` は出力投影の主部を含み、`o+misc` はその端数を含む。
- [Macの未使用32問](mac-check.log)は実行方針を固定してから各回答を生成した。`predicted_tps` は1回の処理時間を仮定した推定値。`-sim.log` はQEMUの機能検査。実機の速度表にはどちらも含めない。ここで保留した実機確認用の4問は[続くFFN実験](../2026-12-25-qwen-ffn-redesign/README.md)で測定した。

|[全条件の表](development.txt)の列|意味|
|---|---|
|n、decode|初回を除くトークン数、総数をPiの継続生成の合計秒で割った速度|
|equal|trioと全ID・長さ・EOSの扱いが同じ回答数|
|common、top1、top2、bits|各回答で履歴がまだ一致している位置数、そのうち1位ID、2位ID、両点数のFP32ビットの各一致数。最初に異なる位置までを含め、分岐後の別文脈を比較しない|
|min、max|5問それぞれの継続生成速度の最小、最大。試行を繰り返したばらつきではない|
|first_s、overall、host|Piでの先頭までの平均秒、入力を含むPiでの全体速度、Macでの初回受信以降の速度|
|peak_C、verified|観測した最高温度、先読みの受理数と提案数|

### 同じ設定でも質問ごとに速さが変わる

[read2の内訳](read2-cadence.txt) は実測の連続出力を1回分にまとめて、ファームウェアの受理数と照合した。残りには最初から1個だけを処理した回、提案の棄却、回答末尾を含む。

|順|質問の概要|受理したペア／試みたペア|ペアの平均ms|残りの回数|継続生成（個/秒）|
|---|---|---:|---:|---:|---:|
|1|Cで整数を二乗|28/28|134.94|7|14.07|
|2|Goで整数を2倍|17/25|133.15|25|11.67|
|3|Pythonで最初の重複しない文字|14/19|136.27|19|11.66|
|4|Rustで昇順判定|17/18|137.89|13|12.51|
|5|ハッシュ表の探索時間を英語で説明|8/13|141.48|31|10.37|

`to15_pair_ms` は他の回の実測を固定し、ペア1回が何ms以下ならその質問で15個/秒になるか。負ならペアの時間をゼロにしても届かない。`to15_other_ms` は逆にペアの時間を固定した場合。英語の入力が最速と最遅の両方にある。言語の効果だけを測れる比較ではない。

## ログ名と実装の対応

|ログ名・ビルドキー|内容|
|---|---|
|trio|前回の対照。入力に応じて候補を検索。Attentionの7ヘッドを3、2、2本に分割|
|twin、ff1/2/3、twin-cross|gateとupの主部をまとめる。分割して処理するパネル数、端数処理との併用を変更|
|issue、late、stage-late|QPUの展開・乗算・加算・次の読出しの順序を変える|
|three、six、eight1/2|同時に進める独立な部分和やパネル数を変える|
|cross、overlap、stage|端数256行ずつを合同で処理。後ろ2つは主部の計算と重ね、stageは出力先を2つに分ける|
|padded、mixed、end1/2、split、split-o、short、short2|downの端数128行などを行の追加や内積の分割で処理|
|mul、poly、vec、vec-stage|ARMでの有限値検査と積、VFPでのSiLU、両方、さらに出力先の分割|
|setup1/2/3|CPU側の入力準備、GPUの制御語、両方を短縮|
|tight|overlap、発行順、準備短縮、VFPと積。`make qwen-trio-overlap` に対応|
|qkv、qkvo、plain、fast|QKVと出力投影をまとめて読む。fastはtightと両投影の組合せ。浮動小数点の加算順に差|
|read2|fastに読み取り専用のモデル重みを0x8のバス別名で読む変更を追加。`make qwen-trio-stream` に対応|
|try3、depth3|3位置を積極的に試す方式と、既出の連続列に限定する方式|
|packed、pack-vfp、pack-up/down/all|2位置の整数を1語に詰めた内積。変換方法・適用する射影を変更|
|signed-up、limit-up/all、l1-up/down/all、low-up|符号の処理、入力の縮尺、絶対値和の制限、片側だけの量子化を変更|
|spread、carry、scatter、channel3、factors|メモリ要求の間隔、部分和の引き継ぎ、TMUの分担、倍率の配置|
|prices、price-route|各幅の時間の計測と、その時間を反映して調整した先読み選択器|
|gate-run、gate-bank、zip|追加検査用。8個ずつのSiLU、受け取りとSiLUの融合、2位置の出力転送の一括化。実機スコアはない|

`read3` は完全にキャッシュを迂回して[タイムアウト](read3-fault.log)。[次の転送の起動拒否](zip-handoff-blocked.log)も記録した。`zip` の性能は判断できない。タイムアウトする設定はビルドで拒否する。実機の待機判定・保護処理は維持した。

## 実機ログをオフラインで検算

Go、bash、awkを使う。モデルと接続機器は不要。`check.sh` はログを再集計して保存した表と照合し、実際のQPU命令列を扱うGoテストを実行する。

```sh
t=experiments/2026-12-25-qwen-15tps
bash "$t/check.sh"
bash "$t/summary.sh"
bash "$t/report.sh" trio tight
bash "$t/report.sh" --ids trio tight fast read2
```

`report.sh` は既定で2順位のIDと点数の全一致を要求する。`--ids` で採用ID・長さ・EOSを要求する。`summary.sh` は分岐した案も掲載する。全件を連結した検算の詳細は `build/qwen-15tps/all-strict.txt`、`all-ids.txt`、`read-vs-fast.txt`。試行を再集計するだけでモデルは変更しない。

## MacでのビルドとQEMU

[通常の準備手順](../../ja/sarashina/QWEN.md#変換とビルド)で `build/qwen/boot/model.sfm`、語彙、`build/pillm` を用意する。重みはQW41 Cの309,012,032バイト、SHA-256 `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`。前回の[補助データ](../2026-12-25-qwen-10tps/assets/)はビルド時に検査する。SDやUSBへの書き込みは行わない。

```sh
t=experiments/2026-12-25-qwen-15tps
make qwen-trio-overlap qwen-trio-stream
bash "$t/smoke.sh" qwen-zero
bash "$t/smoke.sh" qwen-trio-overlap
bash "$t/smoke.sh" qwen-trio-stream
bash "$t/build.sh" gate-run
bash "$t/build.sh" gate-bank
bash "$t/smoke.sh" gate-bank
bash "$t/arm-check.sh"
bash "$t/arm-check.sh" --gate
bash "$t/arm-check.sh" --gate-replay
bash "$t/arm-check.sh" --ff-replay
```

- `build.sh` は表のキーを1つ取り、`build/qwen-15tps/<キー>/boot/kernel.img` を作る。作業場所を共有するため順に実行する。`price-route` だけは下の `schedule.sh` を引数なしで先に実行する。
- `smoke.sh` は個別の作業ディレクトリで、CPUによる日本語の計算問題、4,096上限の内外、短いCの回答、入力再利用を試す。標準版は `make qwen-zero` で用意する。今回の [標準版のログ](standard-sim.log) は同じソースから独立した場所にビルドしたもの。`boost_error=1` は[実機のクロック制御が使えない](../../qpu/boost.h)という印で、QEMUの速度や時刻を実機比較に使わない。
- `arm-check.sh` は先に `build.sh` を1度実行して作ったARMのcoreとbuiltinsを使う。`--gate` はARM1176のVFP命令とFPSCR、境界値、非有限値を検査する。`-icount shift=4` でゲスト命令1個を仮想16 nsとして数えた。実機での遅延、キャッシュ、GPU待ちは含めない。
- [--gate-replay](gate-replay.log) は開発5問の既出の履歴からMacでgate・up射影を取り直し、ARMで3,502,080組を検査する。データは `build/qwen-15tps/arm-test/gate.bin` にだけ置く。[--ff-replay](ff-check.log) は同じ値を返すテスト用HALで、実装本体の `joint_ff` と `gpu_op` を通す。計算完了まで出力を無効値にして受け取り順を検査する。QPUの演算、実機のキャッシュ整合性やDMAの進み方は対象外。
- 組立済みのQPUバイナリを検算する場合は `bash "$t/verify-asm.sh"`。前の実験と同じ `build/qwen-5tps/vc4asm`、または `VC4ASM_DIR` 以下に `vc4asm` と `share/vc4inc/vc4.qinc` が必要。

## Macの感度検査と先読みの料金試算

`act.sh` はGo・Accelerateの全語彙参照に、既出の実機の履歴を入力して各位置の選択が変わるかを数える。循環的に回答を作り直す実機のログと区別する。`--columns` と `schedule.sh` には前回の[Macでのデータ生成](../2026-12-25-qwen-10tps/README.md#mac-の教師索引と先読み器)で作る `build/qwen-10tps` のキャッシュが必要。`schedule.sh` は前回の提案器と選択器を収録ファイルと照合する。`--hint-train` で作る予測用の重みは補助実験専用。QW41本体と上の起動ファイルには組み込まない。

```sh
t=experiments/2026-12-25-qwen-15tps
bash "$t/act.sh"
for op in --bounds --factors --sparse --columns --three; do bash "$t/act.sh" "$op"; done
bash "$t/oracle.sh"
bash "$t/schedule.sh"
for op in --depth --causal --frozen --hint-train --hint --mac-check; do bash "$t/schedule.sh" "$op"; done
```

`--depth`、`--frozen` と `oracle.sh` は、正解をあらかじめ知る場合の上限。`--causal` と `--hint` は確定済みの情報から先を予測し、正解と一致した分だけ進める。`--mac-check` は英語16問・日本語16問を固定した[別の質問群](mac-check.txt)。訓練や方式選択には使わない。評価単位と時間の仮定は[研究記録のW](../2026-12-25-qwen-15tps.md)を参照。
