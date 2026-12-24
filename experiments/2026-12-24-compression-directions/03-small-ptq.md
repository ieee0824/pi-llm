# 3　小型LLMを再学習せず、重みを約3ビットにすると何が残るか

2026年12月24日　｜　[5分野の総覧](../2026-12-24-compression-directions.md)　｜　[今回の文献一覧](papers.csv)　｜　[前回の調査](../2026-12-24-accuracy-preserving-compression.md)　｜　[前回の80件](../2026-12-24-accuracy-preserving-compression/papers.csv)

**0.5〜3B級では、量子化による低下をかなり抑えても、元モデルとの開きが残る例が多い。** [SchurQuantの表1・2](https://arxiv.org/pdf/2608.15567#page=9)では、Qwen3-0.6Bの3ビット版の6課題平均が、同論文で評価したGPTQの44.43%から49.82%に改善した。FP16は54.19%。さらに、この3ビットに入力・出力表は含まれない。Sarashina2.2-0.5Bの全体を290 MB前後に収め、日本語の成績や予測がBF16から低下しないと示した資料は今回の範囲では見つからなかった。

ここでの学習後量子化（PTQ）は、LLM本体に追加の訓練を施さずに保存する数値を選び直す処理。校正用の文章を通す方法、勾配を計算する方法、補助モデルを別途訓練する方法は区別した。W3A16は重み3ビット・活性16ビット。PPL（パープレキシティ）は低いほど、正解率は高いほど良い。PPLはコーパス、区切り方やモデルに左右されるため、同じ論文の同じ条件で比較した。

## 1　公称3ビットと290 MB版の関係

[既存集計](../2026-12-22-sarashina-fmatrix.md#重複と疎性の結果)では、行列は計792,985,600要素、正規化は62,720要素。[配布版の説明](../../ja/sarashina/README.md#290-mbにした方法)によると、現行版は4ビットの整数と倍率の元となる最大値を、出現頻度に応じてrANSで短く保存する。290,107,570バイトを全793,048,320要素で割り、ビットに直した実効幅は約2.927。

次の表は**算術換算**。すべての行列を固定長の整数にし、正規化はBF16で保存すると仮定する。Gは1個のBF16倍率を共有する重み数で、倍率込みの幅は整数幅＋16/G。ゼロ点・索引・ヘッダ・詰め物・群の端数を含めないため、この特定の表現での下限となる。1 MB＝1,000,000バイト。

| 行列の持ち方 | 行列要素当たりのビット数 | 正規化も含む容量 |
|---|---:|---:|
| 3ビット符号のみ、倍率未計上 | 3.000 | 297.50 MB |
| 3ビット、G＝512 | 3.03125 | 300.59 MB |
| 3ビット、G＝128 | 3.125 | 309.89 MB |
| 3ビット、G＝32 | 3.500 | 347.06 MB |
| 2ビット、G＝16 | 3.000 | 297.50 MB |

**固定長3ビットでは倍率を加える前に現行版より大きい。** 2ビットでもG＝16なら倍率だけで1ビット分を使う。符号をさらに可逆圧縮する場合や、行列ごとに精度を変える場合はこの計算から外れる。

### 配布物の形式名が実際のビット数とずれた事例

[Choosing Quantized Code LLMs、2ページ](https://arxiv.org/pdf/2611.17605#page=2)では、Ollama配布のQwen2.5-Coder-Instruct 0.5Bの `q3_K_M` に3ビットのテンソルが一つもなく、ロードログの実効幅は5.66ビットだった。1.5Bでは同じ形式名で4.24ビット。以下のGBはOllama表示値、合格率はHumanEval+とMBPP+の計542問を合わせた値。[表I](https://arxiv.org/pdf/2611.17605#page=5)・[表III](https://arxiv.org/pdf/2611.17605#page=6)

| 規模 | FP16合格率 | q3_K_MのGB・合格率 | q4_K_MのGB・合格率 |
|---|---:|---:|---:|
| 0.5B | 45.6% | 0.36 GB・40.6% | 0.40 GB・42.3% |
| 1.5B | 58.1% | 0.82 GB・55.9% | 0.99 GB・58.3% |
| 3B | 66.2% | 1.60 GB・1.3% | 1.90 GB・67.5% |

0.5Bの `q3_K_M` ではFP16との差が−5.0ポイント、95%区間は−8.1〜−1.8。1.5Bの `q4_K_M` はFP16に近いが、著者が同等性に用いた3ポイントの幅は事後に設定された。3Bの異常な低下には次の報告が関係する。

[Broken on Arrival、v3の抄録](https://arxiv.org/abs/2609.05881)と[著者の検査データ・集計](https://github.com/aditi-p31/quantcheck)によると、Qwen2.5-Coder-3Bの配布版4種類は、校正なしで作ったものと全434テンソルが一致。元の重み・変換ツール・テンソル型の組み合わせを固定し、重要度を表す行列を追加すると、**HumanEval+の164問だけ**で、正解0問から `Q2_K` は106〜113問、`Q3_K_M` は76〜89問、`Q3_K_L` は80〜86問に戻った。`Q3_K_S` は13〜30問に留まった。WikiText-2とPythonコードでそれぞれ校正したとき、両者のPPL差は4%以内でも、コードを使った側は6〜13問多く解けた。上の542問での合格率とは評価範囲が違う。

## 2　どの部分の誤差が減ったか

### 倍率の決め方を変える

[PiSO、図2と表2](https://arxiv.org/pdf/2606.10890#page=8)は、倍率を動かしても丸め先が変わらない区間ごとに、層の出力誤差を二次式として最小化する。Llama-3.2-1B、チャネルごとにBF16の倍率を与える条件。校正はWikiText-2訓練部分の2,048トークン×512系列。PPLは同データセットの検証部分、平均正解率はARC-Easy、ARC-Challenge、HellaSwagの3課題。

| 設定 | 3ビットのPPL | 3ビットの平均正解率 | 4ビットのPPL | 4ビットの平均正解率 |
|---|---:|---:|---:|---:|
| BF16基準 | 8.97 | 52.6% | 8.97 | 52.6% |
| GPTQ、絶対値の最大から倍率を選択 | 19.6 | 39.6% | 10.4 | 49.3% |
| GPTQ＋PiSO | 12.9 | 47.5% | 9.94 | 52.0% |
| Qronos＋PiSO | 11.6 | 48.6% | 9.61 | 51.5% |

4ビットで下2行を比べると、PPLと正解率で良い方が逆になる。[校正データ量の比較](https://arxiv.org/pdf/2606.10890#page=9)では、単純丸め＋PiSOは4系列程度、最大値基準のGPTQは約64系列でPPLが安定した。各方式のPPLの頭打ちを指す。同じ精度に達するまでの件数とは違う。

### 倍率とゼロ点を固定して整数だけを変える

[DRQ、第3〜4節・表1](https://arxiv.org/pdf/2610.11226#page=7)は校正時と実際の入力のずれを考慮して、既存の量子化結果の整数だけを修正する。G＝128、校正はWikiText-2の2,048トークン×128系列、設定の選択にPileの64例。Llama-3.2-3B-Instructでは、高精度版のC4 PPLは16.19、7課題平均は66.48%。GPTQの3ビット版にDRQを加えると、PPLは30.34→22.11、正解率は55.83→60.24%。同じモデルのAWQ 4ビット版では66.18→66.70%と高精度版を点推定で上回ったが、PPLは16.81で元より高かった。

[ReRound、表1・2](https://arxiv.org/pdf/2608.11045#page=5)は、丸めの境目に近い重みの割り当てを見直す。**LLM本体を再学習せず、校正用の文章も使わないが、[別の拡散モデル](https://arxiv.org/pdf/2608.11045#page=2)を元の重みと量子化済みの重みの組で訓練する。** 全方式で出力層も量子化。WinoGrande・PIQA・BoolQ・SIQAの平均正解率。

| モデル | 16ビット | 3ビット単純丸め、チャネル別 | 同G＝128 | 3ビットReRound、G＝128 | 4ビットReRound、G＝128 |
|---|---:|---:|---:|---:|---:|
| Gemma 2 2B | 68.1% | 50.6% | 61.9% | 62.0% | 67.4% |
| Gemma 3 1B | 60.8% | 46.0% | 55.3% | 55.5% | 59.3% |
| Qwen3 1.7B | 64.1% | 44.5% | 54.1% | 54.2% | 62.6% |
| SmolLM2 1.7B | 65.1% | 45.5% | 56.0% | 56.9% | 62.9% |

Qwen3 1.7Bでは、3ビットで倍率を共有する範囲を変えたときの差が＋9.6ポイント。同じ倍率・ゼロ点のまま丸め先を変えた追加分は＋0.1ポイント。グループ数を増やすと保存する倍率とゼロ点も増えるため、この二つの改善の費用は異なる。

### 後段で吸収できる誤差を考慮する

[SchurQuant、表1・2](https://arxiv.org/pdf/2608.15567#page=9)は、丸めていない後続の重みがどこまで誤差を吸収できるかを数式で取り込み、倍率・ゼロ点と整数を交互に更新する。[付録D](https://arxiv.org/pdf/2608.15567#page=14)によると、C4から2,048トークン×128区間で校正し、G＝128、非対称量子化を採用。対象はTransformer内部の注意とMLPの射影で、入力表・出力層・正規化は元の精度で保持する。以下はWikiText-2テスト部分のPPLと、英語の常識・知識など6課題の平均正解率。

| モデル | 方式 | PPL ↓ | 平均正解率 ↑ | FP16からの正解率差 |
|---|---|---:|---:|---:|
| Qwen3-0.6B | FP16 | 20.96 | 54.19% | 0 |
| 同上 | 2ビット SchurQuant | 74.72 | 44.19% | −10.00ポイント |
| 同上 | 3ビット GPTQ | 50.53 | 44.43% | −9.76ポイント |
| 同上 | 3ビット SchurQuant | 26.90 | 49.82% | −4.37ポイント |
| 同上 | 4ビット SchurQuant | 22.63 | 52.43% | −1.76ポイント |
| Qwen3-8B | FP16 | 9.72 | 74.09% | 0 |
| 同上 | 3ビット GPTQ | 10.92 | 69.56% | −4.53ポイント |
| 同上 | 3ビット SchurQuant | 11.16 | 71.89% | −2.20ポイント |

8Bの3ビットではGPTQから正解率が上がってもPPLは悪化している。PPLだけを見た手法の順位には限界がある。

別の誤差補償法も、小型での改善と基準との差を両方報告している。

- [G²PTQ、表1](https://arxiv.org/pdf/2609.31009#page=8) は量子化の進行に合わせ、勾配と二次の情報を更新する。[設定](https://arxiv.org/pdf/2609.31009#page=24)はチャネル別の対称量子化、回転あり、密なモデルの校正は2,048トークン×1,024系列。Qwen3-0.6Bで、BF16・GPTQ 3ビット・4段階で更新するG²PTQ（論文の星印付き） 3ビットの順に、7課題平均は49.28・33.09・39.83%。PPLは11.28・55.60・16.12で、[WikiText-2、UltraChat、NuminaMathの平均](https://arxiv.org/pdf/2609.31009#page=23)。[著者実装](https://github.com/G2PTQ/G2PTQ)も確認した。
- [MPQ、表1](https://arxiv.org/pdf/2610.32127#page=8) は丸め先を最初から一つに決めず、周囲の影響を反復して候補を絞る。C4の2,048トークン×128系列、活性に応じた尺度調整と回転、G＝128。Llama-3.2-1BのWikiText-2 PPLはBF16が9.75、GPTQ 3ビットが15.45、MPQ 3ビットが13.65。[校正文を引き直した3回の表10](https://arxiv.org/pdf/2610.32127#page=21)ではMPQが13.776±0.091、GPTQに座標降下法を3巡加えた比較対象が15.352±0.202（平均±標本標準偏差）。[公開実装](https://github.com/poseidonchan/MPQ)は符号・ゼロ点・倍率に加え、推論時に必要な回転情報も保存する。

## 3　感度の高い部分だけを保護する方法と符号帳

### 例外を選ぶだけでどこまで変わるか

[HADVQ、第4.1節](https://arxiv.org/pdf/2611.22721#page=5)は8要素のまとまりを向きと大きさに分け、向きを格子上の代表ベクトルの番号で表す。Pile由来の1,024トークン×256系列から、丸めの影響が大きいチャネルを選ぶ。追加学習なし。論文でいう3.41ビットは、8要素で向き24ビット＋大きさ2ビット、さらに1%を16ビットで別に持つ費用を足した (24＋2)÷8＋0.01×16。式に符号帳本体や例外の位置情報の項はなく、ファイル全長の実測とは異なる。

[表4](https://arxiv.org/pdf/2611.22721#page=8)のQwen3-0.6B。5課題平均はBoolQ・WinoGrande・ARC-Easy・ARC-Challenge・PIQA。

| 保護するチャネル | 公称ビット数 | WikiText-2 PPL ↓ | 5課題平均 ↑ |
|---|---:|---:|---:|
| FP16基準 | 16 | 20.90 | 56.05% |
| 保護なし | 2.25 | 107.71 | 45.47% |
| 無作為な1% | 2.41 | 249.04 | 43.90% |
| 高感度の0.5% | 2.33 | 56.74 | 46.11% |
| 高感度の1% | 2.41 | 49.39 | 45.73% |

同じ2.41ビットでも選択方法で差が出た。高感度の保護率を0.5%から1%へ上げるとPPLは改善したが、正解率の点推定は0.38ポイント下がった。選んだ集合の一致率を報告した[表3](https://arxiv.org/pdf/2611.22721#page=8)ではQwen3-1.7Bの上位1%のうち、Pile対C4では91.7%、Pile対BoolQでは78.7%が共通だった。[表6](https://arxiv.org/pdf/2611.22721#page=16)でFP16→3.41ビットにしたときのWikiText-2 PPLは、Qwen3-0.6Bで20.90→24.57、1.7Bで16.70→17.55、8Bで9.71→10.18。

[HAS-VQ、第3節・表1](https://arxiv.org/pdf/2601.06959#page=3)は符号帳・番号・倍率・疎な残差を合算してビット数を出した。SmolLM2-1.7B-InstructのWikiText-2 PPLはFP16で10.04、整数4ビットの単純丸め（実効4.71ビット）で20.03、HAS-VQの4.23ビットで14.23。著者が高い再現性の根拠にした10.12は**7.03ビット**の条件。表にばらつきや同等性判定の幅は示されていない。

### 層とチャネル群への精度配分

- [LieQ、表1と第4節](https://arxiv.org/pdf/2508.03332#page=6) は感度に応じて層を選び、同じ層の中ではビット幅を揃える。Qwen3-0.6BのWikiText-2 PPLは16ビット20.90、3ビット欄26.02、2ビット欄36.19。1.7Bは順に16.70、20.25、23.48。論文の層ごとの幅を要素数で重み付けした値と、管理情報込みのファイル幅は区別が必要。
- [MixFold、付録D.8・図13](https://arxiv.org/pdf/2611.26976#page=26) は出力チャネルをまとめ、群ごとにビット数を変える。重みだけをGPTQで処理した平均3.0ビットの比較では、Qwen3-4B・8Bで有利だった選択肢の追加が、0.6Bで常識課題・MMLU・IFEvalの平均を30.9→29.8に下げた。
- 同論文の[表17](https://arxiv.org/pdf/2611.26976#page=27)はFlexRoundとPrefixQuantを使う別条件。Qwen3-0.6Bの2.95ビットでMixFoldが平均47.7、GGUF Q2_Kが37.3。[付録C.3](https://arxiv.org/pdf/2611.26976#page=17)によると、両方とも入力表・出力層を除き、さらにGGUFはブロック倍率込み、MixFoldは重み符号だけを計上。MixFold側の追加情報は0.6Bで最大約0.3ビット分になる。比較相手は別の量子化モデルで、元のモデルへの到達度や同じファイル容量での差はここから求められない。

## 4　小型と大型で精度維持の意味はどう違うか

[GPTQ原論文、表3・4](https://arxiv.org/pdf/2210.17323#page=7)に戻ると、16ビットから3ビットへのWikiText-2 PPLはOPT-350Mの22.00→33.79に対し、175Bは8.34→8.68。BLOOMでも560Mは22.42→32.31、176Bは8.11→8.64だった。

[Quantization Degradation、表1b](https://arxiv.org/pdf/2608.08188#page=3)では、GPTQで重みを3ビットにしたQwen3の成績保持率は、0.6B・1.7B・4B・8B・14Bの順に30.6%、44.2%、72.4%、81.2%、87.9%。[式3](https://arxiv.org/pdf/2608.08188#page=11)の保持率は（量子化後の正解率−無作為回答の正解率）÷（元の正解率−無作為回答の正解率）。[付録A.2](https://arxiv.org/pdf/2608.08188#page=18)で9課題を常識・知識・推論に分け、分類ごとに平均してから3分類を均等に集計している。0.6Bの30.6%は絶対正解率や、BF16と同じ出力になった割合とは異なる。

小型モデルで差が開く傾向がある一方、第1節の配布物では1.5Bで動いた設定が3Bで大きく崩れた。同じビット名でも、倍率や例外の費用、元の精度で残した部位、校正データ、指標の基準が違う。ここに挙げた数値は英語の評価やコード課題が中心で、日本語の自由生成やPi Zero Wの実測を含まない。今回の作業は既存の資料の確認と容量の算術換算に限る。

## 参照文献

14件中、[前回の80件](../2026-12-24-accuracy-preserving-compression/papers.csv)に対する追加は12件。分類はこの一覧だけを基準とした。プレプリントを含み、著者報告を独立に再測定した値はない。

| 文献（原題を一次資料にリンク） | 前回80件との関係 | 確認箇所 |
|---|---|---|
| [GPTQ: Accurate Post-Training Quantization for Generative Pre-trained Transformers](https://arxiv.org/abs/2210.17323) | 既出 | 表3・4 |
| [Exploring Layer-wise Information Effectiveness for Post-Training Quantization in Small Language Models](https://arxiv.org/abs/2508.03332) | 既出 | 表1、第3〜4節 |
| [HAS-VQ: Hessian-Adaptive Sparse Vector Quantization for High-Fidelity LLM Compression](https://arxiv.org/abs/2601.06959) | 追加 | 第3節、表1 |
| [Optimal Post-Training Quantization Scales and Where to Find Them](https://arxiv.org/abs/2606.10890) | 追加 | 図2、表2・3、校正量の比較 |
| [Quantization Degradation in Large Language Models: A Signal-Noise Perspective](https://arxiv.org/abs/2608.08188) | 追加 | 表1b、式3、付録A.2 |
| [ReRound: Reconstructive Rounding to Resolve Midpoint Ambiguity in Calibration-Free LLM Quantization](https://arxiv.org/abs/2608.11045) | 追加 | 第1節、表1・2 |
| [SchurQuant: Groupwise Discrete Optimization for Layer-Wise LLM Quantization](https://arxiv.org/abs/2608.15567) | 追加 | 表1・2、付録D |
| [Broken on Arrival: Non-Functional Quantized LLM Artifacts in Public Model Registries and How to Catch Them](https://arxiv.org/abs/2609.05881) | 追加 | v3抄録、著者のquantcheck集計 |
| [G²PTQ: Improving LLM Post-Training Quantization with Generalized Gradient Compensation](https://arxiv.org/abs/2609.31009) | 追加 | 表1、付録D.3・D.4、著者実装 |
| [When Lower Reconstruction Loss Hurts: Distributionally Robust Refinement for Low-Bit LLM Quantization](https://arxiv.org/abs/2610.11226) | 追加 | 第3〜4節、表1 |
| [MPQ: A Message-Passing View of Post-Training Quantization](https://arxiv.org/abs/2610.32127) | 追加 | 表1・10、第6.1節、著者実装 |
| [Choosing Quantized Code LLMs by File Size and Energy per Solved Task](https://arxiv.org/abs/2611.17605) | 追加 | 第2・3節、表I・III |
| [HADVQ: Hessian Aware Directional Vector Quantization](https://arxiv.org/abs/2611.22721) | 追加 | 第4.1節、表3・4・6 |
| [MixFold: Sub-4-Bit Mixed-Precision LLM Inference via Output-Channel Grouping on Mobile NPUs](https://arxiv.org/abs/2611.26976) | 追加 | 付録C.3、D.8〜9、図13、表17 |
