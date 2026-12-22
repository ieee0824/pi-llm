# Pi Zero W のRAM開発版で変更を組み合わせたときの速度と復元性

2026年12月23日。[開発用ファームウェア](2026-12-22-usb-dev.md)の総合確認。Sarashina2.2 0.5B Instruct、FMatrix、同じPi Zero Wを使う。

## 1. 仮説

4:12。個別に試した[Attention](2026-12-23-sarashina-time-tile.md)、[ゲート](2026-12-23-sarashina-silu.md)、[倍率の保存](2026-12-23-sarashina-banks.md)はそれぞれ一部の処理を短縮した。変更前のYはRAM版として実機で動いている。過去の[CPU、GPUの処理方法の比較](2026-12-22-sarashina-qpu.md)と開発中の実測値は探索結果として扱う。

未使用の複数の長さの質問でも、採用案を合わせたYは変更前のYより最初の生成までとその後の両方を速くできると予想する。アクセス競合や命令キャッシュの圧迫で相殺される可能性もある。計算結果の変化、検査の不合格、どちらかの時間の悪化はこの予測に反する。重みやコードを入れ替えた後に同じ結果へ戻せることも開発を続ける条件とする。

## 2. 先行研究の調査

4:12。NVIDIAとvLLMの一次資料で TTFT、inter-token latency、automatic prefix caching を確認した。サーバーの絶対速度をこの1台に当てはめない。

| 資料 | 測り方への反映 |
|---|---|
| [NVIDIA NIM Benchmarking, Metrics](https://docs.nvidia.com/nim/benchmarking/llm/latest/metrics.html) | 初回は入力の長さに左右され、2個目以降の平均時間は先頭を除いた個数で割る。サーバーのTTFTと異なり、主指標のPi内のタイマーはMacでの入力準備やUSBの往復を含まない。受信側の時間も別欄に残す。 |
| [vLLM, Automatic Prefix Caching](https://docs.vllm.ai/en/latest/features/automatic_prefix_caching/) | 共通する文書は再利用できるが、生成全体を早くできるとは限らない。再利用による偏りを避けるため比較では毎回入力を処理し直す。同一質問の再送は別に確認する。 |

## 3. 実験

### 実行前の計画

4:13。学習なし。Pi Zero W 1台、290,107,570 Bの同一のSFM2。RAMにある同じ重みを再利用し、`pack_us=0` と変換済みCRC `e6d9b407` を要求する。実機ではその前に仮想SDのCPUで同じファームウェアを試験する。異常が起きれば実機を中止しQEMUに移る。

- Aは[並べ替え実験のA](2026-12-23-sarashina-repack/images.sha256)、Yの旧版。Bは個別試験の採択基準を満たした変更をすべて使う既定Y。両者とも同じMac側CLIを使う。各回更新してGPU・CPU比較、339枚の監査、CRC、動作と待機のクロック各±10 ppm、異常フラグ0を確認。更新、監査、GPUの検査時間は推論時間に算入しない。
- [新規の6問](2026-12-23-sarashina-integration/prompts.txt)は5、7、15、29、41、101入力。既存の実機ログと質問の完全一致がないことを確認。ABBAの順で前半2回は上から、後半2回は下から。出力は最大16個で終端まで。入力と出力の完全一致、各生成位置での上位2件のIDとスコアのビット一致を必須とする。終端で短くなった場合も両条件同じ位置で終わる必要がある。乱数なし。
- 主指標は条件ごとの12件合算の初回まで、及び2個目から最後までのPi内部の時間。両方3%以上短縮し、両順序とも全体短縮かついずれの問も全体の悪化2%以内で支持。どちらかが遅くなるか、結果の不一致があれば反証。その他は保留。問ごとの値、2回の変動幅と合算値、続きの個数を対応する秒数で割った生成速度を示す。
- 過去のEとの比較は参考。旧版の[実測ログ](2026-12-22-sarashina-qpu/pi.log)と同じ3問をBで各6個生成し、同じ入力、文章、スコアを照合する。先に実施した機能維持のための旧版のQEMU回帰試験も併記する。Eの結果は既知のため新しい仮説の合否には使わない。
- 別途、QEMUで初期の起動版からの移行、転送中断、差分転送、SDからのRAM復元を確認。実機で別の298,149,068 Bのモデルに差分更新して同じ質問を過去ログと照合し、Macの通常設定から元のモデルを復元。変更なしでの再起動回避、1問と対話、2回目の入力再利用を検査。SDへの書き込みや電源の抜き差しはしない。

### 実行記録

4:31。最初に作ったSD上の版を仮想SDで起動し、[同じBへ2回切り替え](2026-12-23-sarashina-integration/qemu-v1-to-y.log)て元のモデルをUSBに送らず6位置の出力を確認。[B単体](2026-12-23-sarashina-integration/qemu-normal.log)も仮想SDで起動し、破損検査・途中再開・文脈長の超過後の再入力・共通の冒頭の再利用に合格した。[Macでの対話](2026-12-23-sarashina-integration/sim-tests.log)でも6位置ずつ2回一致。QEMUではエラー処理を意図的に実行している。ゲストの時間やGPUの性能を実機の結果に含めない。旧来の[CPU](2026-12-23-sarashina-integration/testzero.log)、[USB](2026-12-23-sarashina-integration/legacy-usb.log)、[GPU用](2026-12-23-sarashina-integration/legacy-qpu.log)、[SD単体測定用](2026-12-23-sarashina-integration/legacy-qpu-sd.log)の回帰試験も通過。Mac上では[290 MB](2026-12-23-sarashina-integration/test-y.log)と[298 MB](2026-12-23-sarashina-integration/test-alt.log)で各33件。

### 変更前のYと組み合わせ後のY

4:19〜4:29。実機では全試行が出力16個まで進んだ。各方式192位置、上位2件で384組のIDとスコアが2方式間・反復間とも一致。各更新のモデル送信は0 Bで、監査とGPU検査を通過した。各回6問を合算した。

| 実行順 | 入力から最初の生成まで | 続き90個 | 合計 | 続きのトークン/秒 |
|---|---:|---:|---:|---:|
| [A 1巡目](2026-12-23-sarashina-integration/baseline1.log) | 46.059 s | 37.291 s | 83.350 s | 2.4135 |
| [B 1巡目](2026-12-23-sarashina-integration/combined1.log) | 39.260 s | 33.270 s | 72.530 s | 2.7052 |
| [B 2巡目](2026-12-23-sarashina-integration/combined2.log) | 39.260 s | 33.273 s | 72.533 s | 2.7049 |
| [A 2巡目](2026-12-23-sarashina-integration/baseline2.log) | 46.056 s | 37.295 s | 83.350 s | 2.4132 |

[1巡目](2026-12-23-sarashina-integration/ab1-summary.txt)・[2巡目](2026-12-23-sarashina-integration/ab2-summary.txt)・[各回の時間](2026-12-23-sarashina-integration/timings.csv)・[集計](2026-12-23-sarashina-integration/summary.txt)。両順とも総時間が12.98%短縮。初回まで合算92.115→78.520秒、14.76%短縮。続き180個74.585→66.543秒、10.78%短縮。個別の総時間は6.47〜17.87%短縮し、最長の入力で大きかった。Macでの受信までを測っても合計で12.97%短縮した。Aが計時していない `attention` と `gate` の欄は集計上の0で、処理時間ゼロを表さない。冬の朝についての文に外国語の断片が混じるなど、元からある文章の不自然さもそのまま残った。

### 以前のEとの参考比較

4:29〜4:30。[旧EとBの3問](2026-12-23-sarashina-integration/ey.csv)の各6トークン、[上位2件36組](2026-12-23-sarashina-integration/ey-summary.txt)が一致。続き15個に限ると0.04998→2.85817トークン/秒で約57.2倍。初回を含めた3問の合計は413.21→10.43秒で約39.6倍。Eは過去の測定で、モデルの変換・読み出し・GPU検査を含めていない。Eの時間に現在のYの結果をそのまま外挿できない。

4:30。[変更の見積もり](2026-12-23-sarashina-integration/interactive-plan.log)、[1問](2026-12-23-sarashina-integration/interactive-ask.log)、[対話2回](2026-12-23-sarashina-integration/interactive-chat.log)を実機で確認した。手元と同じ版でRAM更新量は0 B。首都の質問の最初の出力は1.352秒、冒頭の6個を再利用すると0.352秒だった。どちらも「日本の首都は東京です。」。ここでの再利用は同一の質問であり、新しい質問での速度比較に加えない。

### 仮想SDとRAM版の往復

4:47 完了。[SDと同じ受信版からYに2度更新](2026-12-23-sarashina-integration/qemu-v1-to-y.log)し、両方ともモデル転送は0 B、全6トークンが一致した。[Yの更新とエラー復旧](2026-12-23-sarashina-integration/qemu-normal.log)、[対話の再利用](2026-12-23-sarashina-integration/sim-tests.log)も成功。[別モデルへの切替試験](2026-12-23-sarashina-integration/qemu-delta.log)では仮想SD上の重みに一致する先頭32 KiBを読み込んだ後に中断。再開後は298,149,068 Bのうち176,852,959 Bを仮想SDで、121,296,109 Bを仮想回線経由で構成した。変換後のCRCは `7072c0e8`。元の重みへ戻すときは `--if-changed` で元の290,107,570 Bを仮想SDから再度読み、重みの転送0 B、変換後 `e6d9b407` で6個とも同じIDと「日本の首都は東京です。」を得た。モデルを再度RAMに並べ直す時間は必要。QEMUはこの試験で物理USBやV3Dを使っていない。この組み合わせの298 MB版は実機では確認していない。

## 4. まとめ

採用した変更を組み合わせた計算部分には、当初の仮説を支持する結果が得られた。実機での先頭と続きはどちらも3%を超えて短縮し、各条件192位置で先頭候補と次点が一致した。6問を繰り返した結果であり、言語能力の向上を測ったものではない。既定Yはこの計算手順を使う。[次の実験](2026-12-23-sarashina-gate-overlap.md)は実機のUSB異常で中断したので入れない。後から加えた[EP0対策](2026-12-23-usb-ep0.md)込みのバイナリの実機時間もまだ分からない。

[原本とイメージのSHA256](2026-12-23-sarashina-integration/images.sha256)、[操作とビルド](../ja/sarashina/DEVELOPMENT.md)参照。測定時の計算手順と旧USB処理は `make SARA_EP0=0 sarashina-dev`。元のログの照合はリポジトリ直下で次のように行う。

```sh
d=experiments/2026-12-23-sarashina-integration
for i in 1 2; do
  go run ./experiments/2026-12-22-sarashina-stride/pairs --builds Y AB 16 \
    "$d/baseline$i.log" "$d/combined$i.log" --measured --allow-eos
done
```

次に確かめたいのは、計算の重ね合わせの利点が、ポートの繰り返し開閉なしで両順とも得られるかどうか。
