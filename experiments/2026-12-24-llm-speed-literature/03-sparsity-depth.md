# 03　FFNの疎性、幅と深さの削減、条件付き計算、蒸留

2026-12-24 JST。対象はPi Zero W上のSarashina 0.5B。論文32本の年は原則として初出年。以下では既存の実機記録、論文の報告、そこからの試算を区別した。新しい実験はしていない。

**最初に調べたいのは、FFNの中間幅を4,480から4,096に固定して縮める方法。** 現在のフレーム境界に合い、予測器や不規則な読出しを本体に追加せずに済む。小さいモデルほど品質が落ちやすいという反例があり、まず日本語の品質確認が必要。重みファイルをそのまま使う前提なら、CATSのようにゲートを計算した後で残りを省く方法が候補。どちらも出力が変わり得る。

## この機体で省ける計算

[現行FFN](../../ja/sarashina/src/net.rs#L468-L543)は `z = SiLU(Wgate x) ⊙ (Wup x)`、出力が `Wdown z` のSwiGLU。SiLUは負入力でも通常は非ゼロで、ReLUの負側のように計算を丸ごと省けない。小さい値をゼロと扱うなら近似になる。原重みを固定できる手法でも、予測結果が一致する保証は別に要る。

[ビルドYのQPU処理量](../2026-12-24-sarashina-y-bottleneck/qpu.txt)では、生成1位置に線形層計661,913,600積和。うちFFNは24層 × 3射影 × 1,280 × 4,480 = 412,876,800積和、**62.38%**。以下はこの線形層合計に対する比率。ARMの注意計算、正規化、選別、パディング、同期などは含まない。

| 選別できる時点 | 積和を省ける場所 | 中間チャネルの半分を省けた場合の上限 | 主な負担 |
|---|---|---:|---|
| gateとupを計算してから積の大きさを見る | downの列のみ | 10.40% | 小さい列を飛ばせる格納形式とカーネルが必要 |
| SiLUを計算した段階で判定する | upの行、downの列 | 20.79% | upの開始がゲート判定待ちになる |
| 事前の固定選別、または入力から予測する | gate・upの行、downの列 | 31.19% | 予測の費用と誤り。固定選別なら再配置と品質低下 |

[同じYの実機記録](../2026-12-24-sarashina-y-bottleneck.md#L79-L86)では、短問の出力2〜6個目は平均381.72 msでGPU待ちが61.23%。入力2,041トークンの同区間では4,030.17 ms中、ARMの注意計算が91.57%。後者では注意時間が同じなら、それ以外の全処理をゼロにしたとしても約1.09倍が上限。FFNの利得を見たいときは短い文脈での生成と、長い文脈、入力処理を分ける。

[QPUの読出し](../../ja/sarashina/gemv4.qasm#L25-L51)は64 Bで16出力行 × 連続8係数を取得し、[ジョブ分割](../../ja/sarashina/src/prepack.rs#L1-L36)は16行ずつ、出力行数は128の倍数。個別の係数をゼロにしても読出しと積和は残る。仮に各チャネルが独立に50%消える場合、8連続の入力が全て消える確率は1/256、16出力行が全て消える確率は1/65,536。実際の相関と、複数入力位置に共通して消えるまとまりの比率が重要になる。

- [0.5Bの既存計測](../2026-12-22-sarashina-fmatrix.md#L62-L69)では全行列を一律Q4Pair32にしたとき、重みの14.879%がゼロでも全ゼロの32個組は0件。現在の混合量子化の活性値分布はここから推定できない。
- [別の100Mモデルの実機反例](../2026-12-22-hundred-pi.md#L50-L64)では、16トークン生成の中央値はW50が20.94秒、同じ重みを群差分で扱うW50-fmが8.83秒、さらにQ4-rowが4.91秒。W50-fmはQ4-rowより約0.8 MB小さい。後二者は係数と実装の両方が異なるので、枝刈りによる速度差は分離できない。

## 活性値から使うチャネルを選ぶ

表の「固定」は元のモデルに学習を加えずに使える設定を指す。しきい値の校正、格納形式の変換、近似による品質変化はあり得る。B=1は1系列、PPLは低いほどよい。

| 年 | 原典 | 必要な変更と報告された結果 | Piで見る点 |
|---|---|---|---|
| 2024 | [CATS: Contextually-Aware Thresholding for Sparsity in Large Language Models](https://arxiv.org/pdf/2404.08763#page=9) | 固定可。SiLU後のゲートの絶対値でupとdownを選別。§5.3、図3・4ではL40S 1枚の専用カーネル、50%疎でMLP単体は約1.4倍。B=1、ビーム幅1、RefinedWeb 50件、初回から最終トークンまでの生成速度はLlama 2-7Bで約18%、Mistral-7Bで約21%増。[実装](https://github.com/ScalingIntelligence/CATS) | ゲートだけで選ぶので、upの寄与が大きいチャネルの見落としがある。表3ではMistral-7Bの再学習なしのPPLが2.234から2.261に上がる |
| 2024 | [Training-Free Activation Sparsity in Large Language Models（TEAL）](https://arxiv.org/pdf/2408.14690#page=7) | 固定。各射影への入力の小さい成分を省く。§5.2、表3、GPT-Fast、B=1、約5トークン入力、最大200生成。Llama 3-8B、一律50%疎でA6000は45.32→73.94、A100は100.79→134.29 tok/s。[実装](https://github.com/FasterDecoding/TEAL) | 注意の射影も含む。A100の疎カーネルを削減率0%で使うと92.13 tok/sまで下がる。Piでも選別の固定費を切り分ける |
| 2024 | [Efficient LLM Inference using Dynamic Input Pruning and Cache-Aware Masking（DIP）](https://arxiv.org/abs/2412.01380) | 固定可。入力と中間層を別々に間引き、メモリにある重みを再利用。Phi-3-Mediumでフラッシュから読み込む構成のシミュレーションではメモリ46%減、スループット40%増。LoRA併用も評価。[実装](https://github.com/Qualcomm-AI-research/dynamic-sparsity) | 重みをDRAMに置けるPiでの実測効果は不明。節約できるのがストレージI/Oか、DRAM読出しか、積和かを分ける |
| 2025 | [Practical activation sparsity for quantized LLMs on personal devices（SpQt）](https://arxiv.org/pdf/2511.04477#page=11) | 固定、量子化重みを再配置。§6、図11。iPhone Air、Llama 3-8B、Q4_Kで50%疎、64生成時の要求全体の高速化は入力128で1.47倍、4,096で1.06倍。p.8では同モデル・形式のPPLが12.6%増 | 量子化済みの端末での重要な例。入力は密に計算するため長い入力では利得が小さい。Q4_Kと本機の4ビット形式は異なる |
| 2026 | [Prox: Training-Free FFN Activation Sparsity via Approximate Intermediate-Channel Salience in LLMs](https://arxiv.org/pdf/2607.27591#page=6) | 固定。少数の入力次元と低ビットの代理重みで中間チャネルを先に順位付けし、残す3射影を本来の重みで計算。図5、A6000、B=1、FFN 70%疎で生成はQwen3-4Bが1.65倍、Mistral-7Bが1.99倍 | gateまで削れる。予測用の追加重み、順位選択と本計算の二度読みを含めて採算を判定する |
| 2023 | [Deja Vu: Contextual Sparsity for Efficient LLMs at Inference Time](https://proceedings.mlr.press/v202/liu23am/liu23am.pdf#page=8) | 予測器を学習し、前層からMLPと注意ヘッドの選択を先行実行。図7、OPT-175B、FP16、A100 80 GB × 8、B=1、入力128〜1,024ではFasterTransformer比で生成約1.8〜2倍。[実装](https://github.com/FMInference/DejaVu) | ReLUの大規模モデル。Piでは予測器のARM処理とQPUを重ねられる範囲が問題 |
| 2026 | [Fast Forward: Accelerating LLM Prefill with Predictive FFN Sparsity](https://arxiv.org/html/2602.00397v1) | 予測器を学習。入力の連続ブロックごとに選択し、最初と最後は密に残す。図6はA5000上で50%疎のFFNを測り、図7はLlama 1B・3B・8Bで入力処理の計算律速時の高速化を最大1.45倍と評価 | 入力処理向け。複数位置で同じ行を読める利点と、必要な行の和集合が膨らむ欠点を併せて見る |
| 2026 | [WIDE: Boosting Adaptive LLM Inference via Token-level Dynamic Width Pruning](https://arxiv.org/abs/2607.28418) | ルーターを学習。注意はGQAのグループを考慮し、FFNをGPUのタイルに合う単位で選ぶ。図6は実行方式の差を比較。[実装](https://github.com/EIT-NLP/LLM-Pruning/tree/main/WIDE) | 速度のために選択単位を制約する考え方が有用。Piでは16行束とdownの量子化群をともに考慮する |

## 疎なモデルを学習し、対応する実行系を作る

| 年 | 原典 | 何が変わるか | 比較の制約 |
|---|---|---|---|
| 2023 | [ReLU Strikes Back: Exploiting Activation Sparsity in Large Language Models](https://arxiv.org/pdf/2310.04564#page=6) | SiLU等をReLUに置き換え、さらに正規化後にもReLUを入れる段階を検証。表1、各段階で継続学習 | 負側にある情報を失う。既存モデルの活性化関数だけを切り替えた際の品質は保証されない |
| 2024 | [ProSparse: Introducing and Enhancing Intrinsic Activation Sparsity within Large Language Models](https://arxiv.org/pdf/2402.13516#page=7) | ReLU化、段階的なL1正則化、しきい値でゼロを増やす。表1・2のProSparse-7Bは89.32%疎、MiniCPM-1B版は87.89%疎 | これは活性のゼロ率。PowerInferで速度測定した7Bの条件と、しきい値を加えた最大疎性の条件が異なる |
| 2023 | [PowerInfer: Fast Large Language Model Serving with a Consumer-grade GPU](https://arxiv.org/abs/2312.12456) | 頻用ニューロンをGPU、残りをCPUに配置。入力ごとに使う行を予測し、デバイスをまたぐ転送を抑える。[実装](https://github.com/Tiiny-AI/PowerInfer) | GPUとCPUでメモリを共有するPiではPCIe転送の前提が違う。固定してよく使う行と変動する行の分離が参考になる |
| 2024 | [PowerInfer-2: Fast Large Language Model Inference on a Smartphone](https://arxiv.org/pdf/2406.06282#page=10) | ニューロンを束ねて先読み。§7.2.3、図10のOnePlus 12、TurboSparse-Mixtral-47Bで利用可能メモリ7 GB時2.13、19 GB時11.68 tok/s | 別モデル・別メモリ階層。メモリ容量だけでも同じ手法の速度が大きく変わる |
| 2025 | [Spark Transformer: Reactivating Sparsity in FFN and Attention](https://arxiv.org/pdf/2506.06644#page=11) | 疎なFFNと注意を組み込んで学習。図5、gemma.cpp系の16コアCPU、B=1で両方の専用処理による生成高速化は1.35〜1.79倍 | 短い入力ではFFN、長い入力では注意が効いた。合算値からFFNだけの速度は引けない |
| 2026 | [Model Casting and Low-Parameter Gating: Towards More Sparsely Activated FFNs](https://arxiv.org/pdf/2609.31975#page=10) | 低コストのゲートを学習。図5、90%疎のLoPAではAVX-512 CPUの全体が1.88倍、GPUのFFN単体が3.31倍。付録D.4、5.79B版で連続4・8位置に共通して省けた割合は81.4%・74.2% | 同じ論文でも速度の分母が異なる。連続位置をまとめるほど省ける行が減るので、Piでも1位置と複数位置を別に集計する |

## 重みを削る。密な行列を細くできるか

| 年 | 原典 | 手法・比較条件 | Piへの読み替え |
|---|---|---|---|
| 2023 | [SparseGPT: Massive Language Models Can Be Accurately Pruned in One-Shot](https://arxiv.org/pdf/2301.00774#page=6) | 再学習なし。二次情報から他の重みを補正しながら削る。表1、WikiText-2で非構造化50%削減時のPPLはOPT-175Bで8.35→8.21、OPT-350Mでは22.00→31.58。[実装](https://github.com/IST-DASLab/sparsegpt) | 小型で大きく崩れる反例。0.5Bで安全な削減率を大型の結果から決められない |
| 2023 | [A Simple and Effective Pruning Approach for Large Language Models（Wanda）](https://arxiv.org/pdf/2306.11695#page=7) | 再学習なし。重みの絶対値 × 対応する入力のL2ノルムで出力行ごとに選別。表5と直前の速度評価はA6000のCUTLASSによる2:4疎行列。LLaMA-7Bの全体は312→251 ms、表の層別結果は65B。[実装](https://github.com/locuslab/wanda) | マスクを付けるだけでは現行QPUの積和数は同じ。2:4は連続4個のうち2個を残す専用配置 |
| 2026 | [Is 2:4 Sparsity Still Worth It? Semi-Structured Sparsity versus Quantization in LLM Inference](https://arxiv.org/abs/2610.28947) | H100、vLLMで再学習した2:4 FP8は密なFP8より入力処理のスループットが27%高い。一方で位置情報も含めた同じ記憶量で比べると、低ビットの密行列が有利な条件がある | 2:4を入れる場合は、同程度の容量の密な量子化との比較も要る。生成時に27%と見積もる根拠にはならない |
| 2023 | [Fluctuation-based Adaptive Structured Pruning for Large Language Models（FLAP）](https://arxiv.org/abs/2312.11983) | 校正データで入力列の変動と重みから削除の影響を見積もり、層をまたいで配分。失う平均成分をバイアスで補う。再学習不要。[実装](https://github.com/CASIA-LMC-Lab/FLAP) | 有力。downの列に対応するgateとupの行も削り、幅を縮める。補正ベクトルの加算、元の重みとの出力差が残る |
| 2023 | [LLM-Pruner: On the Structural Pruning of Large Language Models](https://arxiv.org/abs/2305.11627) | 関連する行・列を一群とし、勾配による重要度で構造ごと除去。LoRAで回復させる段階を含む。[実装](https://github.com/horseee/LLM-Pruner) | 再学習を許す場合の比較先。回復前と回復後、さらに4ビット化後を切り分ける |
| 2024 | [SliceGPT: Compress Large Language Models by Deleting Rows and Columns](https://arxiv.org/pdf/2401.15024#page=10) | 直交変換と主成分分析で隠れ幅を削り、密な行列を維持。表2、B=1、128トークン生成、Llama 2-70Bの25%削減でA100 40 GB × 4の125 ms/tokenから3枚の110 ms/tokenへ。[実装](https://github.com/microsoft/TransformerCompression) | GPU枚数も変わる。残差経路まで幅が変わるため、FFN中間だけを縮める方法より変更が広い |

## 層を落とす、早く終了する、トークンごとに深さを変える

固定した層を全位置で外せば、その層の注意計算とKV生成も消える。位置により通る層を変えると、後のトークンが必要とする層の過去K/Vを作っていない場合がある。代用、再計算、または以降その層に戻らない制約が必要になる。ここでは後から完全なモデルで出力を検証する投機生成を含めない。

| 年 | 原典 | 手法・結果 | 注意点 |
|---|---|---|---|
| 2024 | [ShortGPT: Layers in Large Language Models are More Redundant Than You Expect](https://arxiv.org/pdf/2403.03853#page=8) | 層の入出力のコサイン類似度からBlock Influenceを求め、変化の小さい層を固定で削る。表4、Llama 2-7B-Base-GPTQ、32層中8層を削るとMMLU 43.17→41.68、PPL 8.03→22.29 | 選択式の点差が小さくても文の予測は大きく悪化し得る。残差が小さいことだけで外せない |
| 2024 | [The Unreasonable Ineffectiveness of the Deeper Layers](https://arxiv.org/abs/2403.17887) | 連続する層の前後の類似度で区間を選び、QLoRAで回復。図6のLlama 2-70Bでは比較的保つ指標がある一方、GSM8KやHellaSwagは早くから悪化 | 回復学習の有無と生成課題を区別。単純に後半を一括削除する提案にはできない |
| 2026 | [On the Limits of Layer Pruning for Generative Reasoning in Large Language Models](https://arxiv.org/pdf/2602.01997#page=4) | §2.2、図2と付録A.7。Llama 3.1-8Bで8層を削るとGSM8Kの正答率79.3%→0.9%。削減前のモデルが生成した訓練例で全重みを学習し直しても最高51.5% | 推論過程の生成を含む用途での強い反例。日本語での反復、脱線、終了への影響は別に調べる |
| 2022 | [Confident Adaptive Language Modeling（CALM）](https://arxiv.org/abs/2207.07061) | 中間層の確信度を校正して終了位置を決め、足りない深層の状態をコピーして補う。表2・付録C.1、TPU v3、B=1、エンコーダを含む評価 | すべての判定に全語彙の採点を使うと高コスト。本機では1回の出力射影だけで131,072,000積和。軽量な判定器や判定回数の制限が必要 |
| 2023 | [SkipDecode: Autoregressive Skip Decoding with Batching and Caching for Efficient LLM Inference](https://arxiv.org/abs/2307.02628) | §2.3。後続位置が使う層の集合が単調に縮むようにし、上層を残して途中を省く。OPT-1.3Bで24層を平均12層とする設定などを検討 | 再計算を防げる一方、後半の難しいトークンで深さを自由に戻せない。処理する層数の半減と実時間の半減は別 |
| 2024 | [Dynamic layer selection in decoder-only transformers](https://arxiv.org/abs/2410.20022) | 途中の層を飛ばす方が早期終了より頑健。系列ごとに最適な割当を事後に選べれば平均23.3%の層で同等の成績を得るケースを報告 | 正解を使う理想的な選択器の結果。実行可能な判断器にそのまま置き換えられない |
| 2024 | [Mixture-of-Depths: Dynamically allocating compute in transformer-based language models](https://arxiv.org/abs/2404.02258) | 各層で定員内のトークンだけが注意とMLPを通るようルーティングを学習。系列全体の上位k選択は未来を含むので、自己回帰生成には補助的な予測を導入 | 学習済みモデルの設計から関わる。1位置ずつ生成する時に系列全体の選択をそのまま使えない |

## 専門家の切り替え、蒸留、小型モデルの再設計

| 年 | 原典 | 手法・結果 | 限界 |
|---|---|---|---|
| 2021 | [MoEfication: Transformer Feed-forward Layers are Mixtures of Experts](https://arxiv.org/abs/2110.01786) | 既存FFNを機能別に分け、入力に合う専門家をルーターで選ぶ。FFNの10〜30%のパラメータを使い、各種下流課題で元の成績の95%以上を保つと報告。[実装](https://github.com/thunlp/MoEfication) | 重み総量は残る。均等な行ブロック単位で選べる点がPiに向くが、SwiGLUでの品質とルーター費用は要確認 |
| 2024 | [Mixtral of Experts](https://arxiv.org/abs/2401.04088) | MoEとして学習。各層の8専門家から2つ選び、総47Bのうち各トークンで約13Bが有効 | 13B分だけのメモリで実行できるとは限らない。共有する注意や入出力、ルーターも残る |
| 2023 | [EdgeMoE: Empowering Sparse Large Language Models on Mobile Devices](https://arxiv.org/pdf/2308.14352#page=9) | 専門家別の量子化と次層の先読み。§IV、図11。Raspberry Pi 4BのCPUとSDカード、IO-EXP比の出力1個当たりの時間から2.55〜3.25倍。重みの復号込み。[著者の実行系](https://github.com/UbiquitousLearning/mllm) | Pi Zero WとはCPUも記憶階層も違う。全重み常駐時との比較には使えない。先読みを外せばI/O待ちが残る |
| 2024 | [Compact Language Models via Pruning and Knowledge Distillation（Minitron）](https://arxiv.org/abs/2407.14679) | 深さ・幅・注意・MLPを削り、教師から蒸留。Nemotron-4 15Bから8B・4Bを作り、各規模を初めから学習する場合より必要な学習トークンが最大40分の1 | 40倍は学習量の比較。Piでの速度は圧縮後の実際の行列寸法と量子化後の品質で決まる |
| 2024 | [MobileLLM: Optimizing Sub-billion Parameter Language Models for On-Device Use Cases](https://arxiv.org/pdf/2402.14905#page=8) | 深く細い形と層共有を検証。表7、125M、iPhone 13、FP16、ExecuTorch＋MPS、50回平均の実行時間は元の30層が15.6 ms、共有して倍の深さが16.0 ms、非共有60層が29.0 ms。[実装](https://github.com/facebookresearch/MobileLLM) | 層共有は格納量を減らせるが反復分の積和は残る。同じ論文で蒸留が訓練時間を延ばし、精度が同等以下だった場合も報告 |

## Pi向けの優先順位と反証条件

1. **全層で同じ幅を選ぶ。** [実際のフレーム](../../ja/sarashina/src/net.rs#L602-L641)は各層のgateとupが4,096行＋384行、downが4,096列＋384列に分かれる。まず末尾384を全て外す単純な対照と、校正用日本語でFLAP流に選んだ384を外す候補を考える。末尾が不要だという観察はない。後者は同じチャネル番号で3行列を詰め、[混合量子化](../2026-12-22-sarashina-mixed.md)のdownの倍率群をまたぐ場合、再量子化の影響も別に調べる。
2. **理想値と実機の違いを測れる形にする。** 上の幅なら物理的に削除できるのは24 × 3 × 384 × 1,280 = 35,389,440積和。FFN内8.57%、線形層全体の**5.35%**。4ビット係数の本体だけなら17,694,720 B（16.875 MiB）減り、倍率と索引の差分は別に生じる。1射影1フレームで済めばQPUのフレーム数は265→193。減るのは小さい側の72フレームで、時間が27%減るとは見積もれない。実装には[固定幅定義](../../ja/sarashina/src/lib.rs#L14-L19)、索引、呼出し、検査の整合が必要。重みをゼロにする対照は品質測定に限る。
3. **固定重みを維持する場合は、ゲート判定の損益を切り分ける。** CATSのしきい値を使い、個々の成分・16行束・複数位置で共通して消える束を分けて数える。既存の[ゲート並行化の探索](../2026-12-23-sarashina-gate-overlap.md#L46-L54)は、upのQPU処理とARMのゲート計算を重ねると1巡目の後続生成が5.35%短縮したが、逆順は中断して判定保留。先にゲートの判定を待つ案はこの重なりを失い得る。上の幅削減率との数値の一致は偶然で、効果を足せない。
4. **長い文脈には別の比較を置く。** 事前に1層だけ固定で外す方式なら注意も省ける。全24層の注意が均等という仮定で、1層分は注意時間の約4.17%。層選択に使わない日本語で負の対数尤度、上位候補の変化、自由生成の反復・脱線・終了を比較する。選択式の点だけが保たれても採用根拠にしない。

いずれも未検証の候補。品質の許容幅は試験前に用途に合わせて決める。実際に省けた読出し・積和の減少が選択、同期、再配置の費用に負ける場合や、未使用の日本語で品質が許容範囲を外れる場合は、速度と品質を両立できるという仮説に反する。出力の完全一致が要件なら、ここに挙げた近似的な枝刈りや早期終了は採用候補から外れる。
