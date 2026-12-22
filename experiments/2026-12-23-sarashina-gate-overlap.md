# GPUで上方向の射影を計算している間にARMでSiLUを先に求める

2026年12月23日。Sarashina2.2 0.5B、Pi Zero W、[ゲートの計算](2026-12-23-sarashina-silu.md)の続き。

## 1. 仮説

4:22。[Yの個別試験](2026-12-23-usb-crc/final.log)では2個目の生成にかかるゲート処理が24.9 ms、GPU完了待ちが233.3 msあった。各層で先にgate_projを計算し、独立のup_projが完成するまで待ってからSiLUと積を計算している。up_projの前半は4,096行、後半は384行。SiLUはgate_projしか読まない。

予測。up_projの先頭のGPUジョブを送ってから完了を待つまでの間に、CPUでSiLUを先に計算すれば、同じ重みと数値で初回も続きも短縮できる。ARMとVideoCore IVのメモリ競合、先読みとの競合、乗算を別のループにする分の読み直しが大きければ逆に遅くなり得る。SiLUを計算している時間帯に本当にGPUも動いていたかは、送信後にCPUで処理した時間だけでは判別できない。出力、呼び出し回数、計算の順序も確認する。

## 2. 先行研究の調査

4:22〜4:23。SwiGLU の式、著者側の実装の依存関係、CPUとGPUの仕事を重ねる場合と結合する場合を確認した。

| 原典 | 確認した点と限界 |
|---|---|
| [Shazeer 2020、GLU Variants Improve Transformer、2ページ](https://arxiv.org/pdf/2002.05202#page=2) | 2つの射影の一方だけにSwishを使う。学習精度の研究で、ここでの実装の待ち時間は扱わない。 |
| [Transformers v4.47.1 の LlamaMLP](https://github.com/huggingface/transformers/blob/v4.47.1/src/transformers/models/llama/modeling_llama.py#L215-L225) | 片方を活性化してから他方との積を取る。積の前までが独立。モデルと数値表現は今回と異なる。 |
| [Sheng ほか 2023、FlexGen、Algorithm 1](https://arxiv.org/pdf/2303.06865#page=5) | 独立した計算と転送を重ねて待ちを隠す。主に大バッチの処理量と転送を扱い、Piの共有メモリ上の2演算とは違う。 |
| [Tritonの演算結合の例](https://triton-lang.org/main/getting-started/tutorials/02-fused-softmax.html) | 帯域制約下では中間結果の読み書きを省く結合の方が有利な場合がある。今回は直列に分けるだけの対照も設ける。 |

## 3. 実験

### 実行前の計画

4:23。新たな重みや学習なし。Yの同じ290 MBを使う。[総合試験のB](2026-12-23-sarashina-integration.md)が基準。ゲートは4要素をまとめ、除算と積の丸め順を固定。ゲートとupの入力は独立した配列。GPUが使う入力・倍率・出力には計算中に触れない。

- AはSiLUと積を同じループで行う従来の処理。Bはup完了後にSiLUを計算したのち、別のループで積。Cは最初のupの送信と次の倍率の準備後、GPU完了待ちに入る前にSiLUを1回だけ計算し、upの全行がそろってから積。CPU単独モードとY以外の方式は従来の処理。CPUの処理を待ちに紛れ込ませず、GPU待ち、ゲートの時間、SiLUを重ねた区間の下限と上限を区別。GPUの完了検出は前後のポーリングで挟む。
- Macで境界値を含む131,088要素を1要素の処理とビット比較。実行順と重複防止もテスト。各方式をARM向けにビルドし、仮想SDで中断、再開、監査、CPU生成まで試す。元のAは同一バイナリなら総合試験での検査を利用。実機は全339枚の監査、GPU検査28件、行間隔7件、直接265件、全動作クロック±10 ppmと異常フラグ0。実機で失敗したらQEMUに切り替える。
- [新しい質問5件](2026-12-23-sarashina-gate-overlap/prompts.txt)。5、8、19、27、44入力。既存の実機ログとの完全一致なし。ABCとCBAの2順でそれぞれ上からと下から。各最大12個、終端なら同じ位置まで。入力・文章・各位置の上位2候補のIDとスコアのビット一致を要求。プレフィックスの再利用なし。
- 主指標は最初の1個を除いた続きの合算時間。CがAとBの両方を3%以上短縮し、両順でAより速く、最初までと総時間もAより短く、各問の総時間がAより2%を超えて遅くならなければ支持。出力の不一致、CがAより1%未満の改善、または合計の悪化で実用面の反証。残りは保留。Bは分割だけの影響を見る対照。実行ごとの値、範囲、総計を残す。

### 実行記録

4:52 集計。Mac 上の Rust の試験は [A](2026-12-23-sarashina-gate-overlap/test-a.log)、[B](2026-12-23-sarashina-gate-overlap/test-b.log)、[C](2026-12-23-sarashina-gate-overlap/test-c.log) とも33件合格。[QEMU A](2026-12-23-sarashina-gate-overlap/qemu-a.log)・[B](2026-12-23-sarashina-gate-overlap/qemu-b.log)・[C](2026-12-23-sarashina-gate-overlap/qemu-c.log) で更新、CPU推論、監査に合格。QPUでの並行動作を試せるのは実機だけ。

| 実機の順番 | 完了 | 初回の合計 | 続きの合計 | 総計 | 続きの個数/秒 |
|---|---:|---:|---:|---:|---:|
| [A1](2026-12-23-sarashina-gate-overlap/a1.log) | 5/5 | 19.033 | 19.801 | 38.834 | 2.778 |
| [B1](2026-12-23-sarashina-gate-overlap/b1.log) | 5/5 | 19.400 | 19.915 | 39.316 | 2.762 |
| [C1](2026-12-23-sarashina-gate-overlap/c1.log) | 5/5 | 17.047 | 18.742 | 35.789 | 2.935 |
| [C2](2026-12-23-sarashina-gate-overlap/c2.log) | 5/5 | 17.046 | 18.742 | 35.789 | 2.935 |
| [B2](2026-12-23-sarashina-gate-overlap/b2.log) | 3/5 | 16.738 | 12.154 | 28.893 | 2.715 |
| A2 | 0/5 | 未測定 | 未測定 | 未測定 | 未測定 |

各時間の単位は秒。B2の3問は5、4、3問目。集計にコマンド間の開閉待ちは入らない。4:37:31からMacのEP0で異常を記録し、4:40:42に測定を打ち切った。[制御転送の追試](2026-12-23-usb-ep0.md)以降はQEMUに限定。中断前の[B2の監査](2026-12-23-sarashina-gate-overlap/b2-audit.log)、[比較検査](2026-12-23-sarashina-gate-overlap/b2-check.log)、[状態確認](2026-12-23-sarashina-gate-overlap/b2-status.log)は成功。中断の原因と計算手順の因果関係は特定できていない。

[1巡目の時間](2026-12-23-sarashina-gate-overlap/timings.csv)と[全5問の集計](2026-12-23-sarashina-gate-overlap/summary.txt)。[A1とC1](2026-12-23-sarashina-gate-overlap/ac1-summary.txt)では60個の全位置で上位2件のIDとスコアが一致。続きが5.35%、初回が10.43%、総計が7.84%短縮し、問ごとの総計の短縮幅は6.04〜8.70%。[B1とC1](2026-12-23-sarashina-gate-overlap/bc1-summary.txt)で続きが5.89%短縮。B1はA1より総計1.24%長かった。C1の続きのゲート処理は平均29.96 msとA1の24.94 msより長い一方、GPU待ちは233.42→209.12 ms。計1,536回の非同期処理にかかった3.792秒のうち、計測境界による重なりの推定は3.747〜3.792秒。重なりの時間を短縮時間に直接加算してはいけない。

[同じ5問でA1とC2](2026-12-23-sarashina-gate-overlap/a1c2-summary.txt)は同じく全件一致し総計7.84%短縮。[共通3問のA1とB2](2026-12-23-sarashina-gate-overlap/a1b2-summary.txt)、[B2とC2](2026-12-23-sarashina-gate-overlap/b2c2-summary.txt)では各36位置で一致、C2の続きはB2より5.79%短縮。いずれも探索的な組み替えで、欠けた試行の補完には使わない。

## 4. まとめ

判定は保留。1巡目の短縮には再現の見込みがあるが、事前条件の2順を満たさない。既定はAのまま。再現用のビルドは `make sarashina-dev SARA_EP0=0 SARA_GATE_SCHEDULE=0`、BとCは末尾を1と2に変更。[イメージ一覧](2026-12-23-sarashina-gate-overlap/images.sha256) と比較する。既存ログは `go run ./experiments/2026-12-22-sarashina-stride/pairs --builds Y AC 12 a1.log c1.log --measured --allow-eos` で照合できる。今後は同じUSBセッションを維持して両順を別の問題で完走できるか確かめる。
