# 05　エッジで重みを読み出す回数と、CPU・GPUが待つ時間を減らす

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [文献表](papers.csv)

2026年12月25日JST。旧[エッジ推論30件](../2026-12-24-llm-speed-literature/05-edge-systems.md)と[全306件](../2026-12-24-llm-speed-literature/papers.csv)に加え、既存の実験ノートと文献表に対してarXiv番号、題名、手法名を照合した。追加18本のうち16本はLLMに関する報告、2本はCPU・GPU協調に関する一般のニューラルネットの研究。年はarXiv初稿年。査読前の報告を含む。以下は文献・ソースと既存記録からの整理である。

**同じ4ビット重みでも、1位置での生成と数位置の一括検査では、復元した重みの使い道が異なる。** さらにCPUからの投入回数、装置内部で他の演算器を待つ回数、メモリから重みを読み直す回数は、それぞれ別の要因で決まる。Pi Zero WのARM1176とVideoCore IVに関係する3例を詳しく見る。

## 1　復元した重み1個を何回使えるか

[Apple Siliconへの移植比較、§2.3.2、式5と表4](https://arxiv.org/pdf/2610.31479#page=11)では、入力行数 M によって4ビットの処理を分ける。1行の場合は、例えば上位4ビットが16倍のままの値に、入力をあらかじめ16で割って掛ける。入力を出力行間で使い回せばシフトを減らせる。ところがMLXの既存処理がすでに約440 GB/sを使う条件では、全体の速度比は0.993倍だった。

2〜8行の場合には、ブロックを一度レジスタに展開し、倍率とバイアスを反映した値を各行の積和に使う。Qwen3-4Bと8Bの評価対象の層で、8行と1行の時間比が4.9〜5.1倍から4.1〜4.5倍へ下がった。重みの転送量が同じでも、入力行ごとの復元や積和にかかる時間が残る。同論文の[既存CUDA実装](https://arxiv.org/pdf/2610.31479#page=12)では、この比がすでに1.05〜1.12倍だった。ハードウェアと既存実装の組み合わせで改善の余地が変わる。

| 提案トークン数 | 検査時の M | 既存MLXでの生成 tok/s | 変更後 tok/s | 同じ候補数での比 |
|---:|---:|---:|---:|---:|
| 2 | 3 | 78.5 | 79.9 | 1.02倍 |
| 4 | 5 | 68.6 | 72.9 | 1.06倍 |
| 7 | 8 | 51.9 | 59.0 | 1.14倍 |
| 8 | 9 | 45.1 | 45.1 | 1.00倍 |

[同論文の表4](https://arxiv.org/pdf/2610.31479#page=12)は本体Qwen3-8B 4bit、候補Qwen3-0.6B 4bit、256トークン生成、2回の中央値。通常生成は52.4 tok/s。7個提案時は通常生成を下回る状態から上回る状態に変わる。それでも最速は2個提案時。8個提案時には M が対象範囲から外れる。同論文の一般的な投機手法比較とは設定が違う。

Piでも[2・4位置で係数を共有する命令](../../ja/sarashina/gemv4qwenprefill.qasm#L1-L29)と[単一位置で上位をマスクする処理](../2026-12-25-qwen-10tps.md#L42-L50)はすでにある。新たに分かるのは、**単一位置で速度の改善が見えなくても、複数位置の検査費用と候補長の損得には差が出る**という実測例。MLXとの速度差を既存のQPUに上乗せはできない。Piの高位マスク版はCとGoの2問で6.4265→6.47223 tok/s。上位2件のIDと両スコアは124位置すべてでビット一致した。一方、積和を組み替えた合算版は同じ124位置で両IDが一致しても、両スコアがビット一致した位置は0だった。

## 2　同じ形の行列が繰り返されるときの配置費用

[Orange Pi 5 Proの形状別配置、式3・4](https://arxiv.org/pdf/2612.05714#page=3)は、行列の形ごとにCPUとNPUの時間差を持つ。形 g の行列を x 個NPUに置くとき、行列1個の重みを w、形ごとに共有可能な作業領域を a とすると、費用は x が0なら0、それ以外は `xw＋a`。最初の1個だけが作業領域も負担する。これをまとめて扱うナップサック問題で、同じメモリ上限内での短縮時間を最大化した。

[表II](https://arxiv.org/pdf/2612.05714#page=5)のQwen2.5-0.5B Q8_0は、100トークンの入力に対し、入力処理の測定では2トークン、継続生成の測定では100トークンを生成する。各条件を別プロセスで10回測定した。単位はtok/s、平均±標準偏差。

| 処理 | CPUのみ | NPUに先着順配置 | HeteroInfer | 形状別配置 |
|---|---:|---:|---:|---:|
| 入力処理 | 138.96±0.10 | 329.03±2.18 | 360.97±3.20 | 461.49±3.41 |
| 継続生成 | 37.27±0.12 | 23.30±0.13 | 41.70±0.19 | 41.77±0.17 |

先着順では、入力処理を速めたのに継続生成がCPU単独を下回った。形状別配置の継続生成は、旧調査にもある強い対照HeteroInferと比べると差は0.07 tok/s。Q8のNPU経路は[32要素ごとの倍率を行単位に再量子化し、活性もINT8化](https://arxiv.org/pdf/2612.05714#page=4)する。QW41の同一値保証とは条件が異なる。Piで共通するのは、同じ作業領域を直列に使える区間と、並行処理中で上書きできない区間の費用が変わる点である。

## 3　演算をまとめても、内部で全員を待てば時間を失う

[ForgeMegakernel、§4](https://arxiv.org/pdf/2609.12379#page=5)は、処理の発行を1回にまとめた後も、各演算器が同じ位置で全員を待つ問題を扱う。各演算器に別の命令列を渡し、依存する出力ごとに完了を数え、受け手が消費し終わるまで一時領域を保持する。次の入力の読み出しと前の出力の書き込みを重ねられる。[表2](https://arxiv.org/pdf/2609.12379#page=10)のGSM8K 200問では、Qwen3-4B、バッチ1、設定長128で3,804→3,387 µs/生成トークン。13条件の速度比の幾何平均は1.11倍。単に全体を1回の起動に収めた比較例は、同論文図1の5条件すべてでSGLangを下回っている。

Piの[高位マスク版でCの問題を処理した記録](../2026-12-25-qwen-10tps.md#L54-L64)では当初1位置232回の投入。MMIOの読取りを1位置約95.5万回から約3.1万回に抑えても、所要時間は155.136→155.132 msでほぼ変わらなかった。分岐予測を有効にするとCPUの並行部が31.567→29.021 msに縮み、GPUの終了待ちは100.463→102.628 msに伸びた。CPUが先に終わるとその分だけ待ちが長く見える。FFNと出力層の投入を集約した154回の版はC・Goの単発比較で6.60571 tok/sだった。CPUから観測できる待ち時間を一括して削除可能な費用とみなせない。

逆に、[One Megakernel is Not Enough のLlama-1Bの例](https://arxiv.org/pdf/2610.35336#page=7)では、入力と継続を同じ命令に詰め込むと必要なレジスタが収まらず、退避で入力1層の処理が276→316 µsになった。起動する回数と、レジスタに保持できる作業量の両方が効く。NVIDIAの演算器間同期やレジスタ退避がそのままVideoCore IVの挙動を示すわけではない。

## 追加の一次資料

入力をまとめて読む段階をprefill、生成を続ける段階をdecode、初回出力までの時間をTTFT、出力1個当たり時間をTPOTと表記した。速度が上がるほどよいtok/sと、短くなるほどよい時間の比を区別した。各行は著者の評価である。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---:|---|---|---|---|
| 2026 | [Evaluating the Applicability of LLM Inference Optimizations on Apple Silicon](https://arxiv.org/pdf/2610.31479#page=12) | 4bitを一度だけ復元してレジスタ上で複数の入力行に使い回す。1行専用処理と別に評価。 | §2.3.2・表4。Apple SiliconのMLXで1行の全体速度比は0.993倍。Qwen3の2〜8行では射影演算が1.09〜1.20倍。 | Piにはすでに複数行で係数を共有する経路がある。投機生成の速度には採否も効く。 |
| 2026 | [Optimizing LLM Inference on Heterogeneous Edge SoCs with Operator-Level Controls](https://arxiv.org/pdf/2612.05714#page=5) | 同形状の行列で作業領域を共有し、最初の1個の費用を区別する。CPU・NPUで154形状を測定。 | 表II。Orange Pi 5 Pro、Qwen2.5-0.5B Q8_0のdecodeでCPU 37.27、先着順23.30、HeteroInfer 41.70、提案41.77 tok/s。 | NPU向けの再量子化を含む。形状別配置の利得は特にprefillで大きい。 |
| 2026 | [One Megakernel is Not Enough: Predicting Where to Cut for Streaming Inference](https://arxiv.org/pdf/2610.35336#page=7) | 入力処理と継続生成を同時に含むカーネルの境界を、レジスタ退避と同期を加味して選ぶ。 | §VI・図4周辺。H100 NVL、Llama-1B、バッチ1の入力1層の部分測定で、分離276 µsに対し一体化316 µs。 | 複数段階が重なる配信の評価。部分測定は単一要求のTTFTや生成速度とは異なる。 |
| 2026 | [Memory-Bound but Not Bandwidth-Limited: The Physical AI Inference Gap in Batch-1 LLM Decode](https://arxiv.org/pdf/2605.30571#page=10) | 同じ演算列を事前記録して再生し、メモリ待ちとホスト側の発行待ちを切り分ける。 | 表2。Qwen2.5-7B BF16、バッチ1、文脈2048。H100でCUDA Graphs使用時に14.828→11.776 ms、1.259倍。L4では1.028倍。 | 10セッションの各中央値の平均。Pythonとフレームワークの費用が含まれ、Cからの投入費とは異なる。 |
| 2026 | [ForgeMegakernel: A General Framework for Efficient Auto-Regressive Model Decode Megakernels](https://arxiv.org/pdf/2609.12379#page=10) | 各SMで実行順を変え、依存先の完了と一時領域の再利用の両方をカウンタで管理する。 | 表2。GSM8K 200問、Qwen3-4B、バッチ1、設定長128でSGLang 3,804→3,387 µs/token。 | 正答率は0.930→0.935。同条件の8Bは0.975→0.965。全出力の一致は示していない。 |
| 2026 | [Ada-MK: Adaptive MegaKernel Optimization via Automated DAG-based Search for LLM Inference](https://arxiv.org/pdf/2605.11581#page=8) | SwiGLUのUp側の部分和が揃うとGate終了前に集約を開始。演算間の依存関係から実行順を探索。 | §5.3〜5.4・図6、7。L20、Qwen3-1.7B GPTQ-W4A16、入力64・出力12、バッチ1で基本のTensorRT-LLM比で全体処理量が23.6%増加。 | CSL、バッチ16ではvLLMを3.5%下回る。複数最適化の合計。Piでも既存の並行区間がある。 |
| 2026 | [BaseRT: Best-in-Class LLM Inference on Apple Silicon via Native Metal](https://arxiv.org/pdf/2607.00501#page=6) | Metalで生成専用の行列ベクトル積、作業領域の事前確保、複数トークンにまたがる同期削減を併用。 | 表1。M4 Pro、128トークン生成。Qwen3-0.6B Q4でllama.cpp 297.4、MLX 343.6、BaseRT 464.5 tok/s。 | 量子化の公称ビット数を合わせた比較。Gemma4 26B-A4B Q4はMLX 69.3に対し62.2 tok/s。 |
| 2026 | [PhaseGate: Phase-Aware CPU Retrieval Scheduling for On-Device LLMs on Unified Memory](https://arxiv.org/pdf/2610.04537#page=5) | 共用メモリでCPU検索がGPUの生成に干渉する。生成開始を合図に同時検索数を4から1に下げる。 | 表2。M4 Mac mini、Qwen2.5-1.5B 4bit、入力2048・出力128、FAISS併用。検索なしに対するTPOTの95パーセンタイル増加は時間基準で60%、段階基準で18%。 | 検索処理量の約2倍は同時数1固定に対する値。検索のないPiへの直接の倍率はない。 |
| 2025 | [Accelerating Mobile Inference through Fine-Grained CPU-GPU Co-Execution](https://arxiv.org/pdf/2510.21081#page=14) | 一般のニューラルネット。CPU・GPUが共有フラグを監視し、OpenCLのイベント通知を省く。 | 表4と周辺本文。Moto Edge Plus 2022、CPU 1コアとGPU、線形層2,039件の平均同期費用が162→7 µs。 | 細粒度の共有仮想メモリが必要。ポーリングには電力費用があり、Piもすでにレジスタを監視している。 |
| 2026 | [EdgeFlow: Fast Cold Starts for LLMs on Mobile Devices](https://arxiv.org/pdf/2604.09083#page=9) | モデル読み込みと入力処理を重ね、NPUの行列処理が滞ると初期の入力ブロックの計算をCPUに振る。 | §5.2・図10。Xiaomi 15 Pro、Qwen1.5-1.8Bなど4モデル。平均7bitの構成で強化版llm.npu INT8に対しコールド起動のTTFTが1.47倍高速。 | 4bit構成の速度比は1.63倍だが、INT8の3対照と比べて精度が相対22.48%低下。常駐後のdecodeは対象外。 |
| 2026 | [AutoMegaKernel: A Statically-Checked Agent Harness for Self-Retargeting Megakernel Synthesis](https://arxiv.org/pdf/2606.09682#page=13) | 命令列の静的な検査と単調増加するカウンタを使う。カーネル統合とグラフ再生を分けて評価。 | 表11。RTX 5090、合成4層622.9 MB、1トークン。逐次発行4.44 ms、統合版1.23 ms、CUDAグラフ再生1.08 ms。 | 合成問題で強い対照に負けた例。依存関係を検査しても同一の生成品質までは保証しない。 |
| 2026 | [Bare-Metal Tensor Virtualization: Overcoming the Memory Wall in Edge-AI Inference on ARM64](https://arxiv.org/pdf/2601.03324#page=6) | 重みをmmapし、活性や一時値の配列を分けて連続アクセスし、NEONを併用する。 | 表1。M2 Pro、110M、256トークン。forward開始からlogit返却まででC++自動ベクトル化24→提案61.3 tok/s。 | OSのmmapを使う。Pi Zero WにNEONはなく、加算順も変わる。PyTorchの比較値は推定。 |
| 2026 | [From Memory Savings to Decoding Speedups: Lossless Compression of LLM Weights and KV Cache](https://arxiv.org/pdf/2610.33719#page=10) | ZipFusionはBF16の上位バイトを短い符号と例外で表し、転送1バイト当たりの復元命令数を抑える。 | §3・図11。GB200で既存の圧縮積は読出し約3割減でも3.0〜3.6倍遅い。提案の固定バッチでのdecodeはGB200・H100・RTX PRO 6000でSGLang比1.29〜1.35倍。 | BF16の可逆性を利用。4bit＋rANSの追加圧縮率を示す結果ではない。最大バッチの倍率には容量効果も入る。 |
| 2026 | [Dynamic Flow, Static Graph: KV Cache Reuse for Efficient LLM Serving on Mobile NPUs](https://arxiv.org/pdf/2609.34727#page=11) | 再利用するKVをまとめて非同期転送し、CPU側の位置修正とNPU側の処理を重ねる。 | §6・図11、13、14。スマートフォン3種、4モデル、エージェントや質問応答など3用途で、接頭辞キャッシュ比でprefillが1.3〜2.5倍。 | 選択的な再計算と再量子化を含む。再利用できる文脈を持つ要求が対象。 |
| 2026 | [Cache-Resident LLM Inference in GB-Scale Last-Level Caches](https://arxiv.org/pdf/2606.25353#page=10) | 重みの各部分を特定コア群の最終レベルキャッシュに残し、演算間の全体同期を緩める。 | 表1、2。AMD EPYC 9684X、演算用4＋入出力用1ソケット構成のLlama-3.2-3B INT8、文脈4096、バッチ1。llama.cpp比でTPOT 48.6→4.2 ms。 | 著者は元モデルとの出力一致を報告。1ソケット1,152 MBのキャッシュを前提とし、表2では重み用と注意用にソケットを分けていない。 |
| 2025 | [PRESERVE: Prefetching Model Weights and KV-Cache in Distributed LLM Serving](https://arxiv.org/pdf/2501.08192#page=7) | 通信の待ち時間を、次の重みとKVをL2に先読みする時間として使う。L2容量で対象量を制限。 | 表1。Llama3-8B INT8、バッチ4、最大長16k。NPU 4台で128.2→80.6秒の1.59倍、8台で1.11倍。 | 分散実行で通信と重なる時間が前提。単一のCPU・GPU共有DRAMでは同じ余裕があるとは限らない。 |
| 2025 | [Challenging GPU Dominance: When CPUs Outperform for On-Device LLM Inference](https://arxiv.org/pdf/2505.06461#page=8) | 単体で速いCPU・GPUを並行使用すると全体が遅くなる事例。CPU内での二種類の並列化とも比較。 | §7.2。冷却したiPhone 15 Pro、llama.cpp。グラフ並列で約13、テンソル並列も入れると約15、GPUも同時に動かすと約6 tok/s。 | 性能低下の原因の説明は仮説。共有帯域の競合だけを分離した結果ではない。 |
| 2026 | [Partition-Aware Scheduling for Mobile Heterogeneous Inference Co-Execution](https://arxiv.org/pdf/2609.14213#page=17) | 一般の画像系ネットワーク。層単独の最速分割と全体の実行順を交互に更新し、同時実行の干渉を扱う。 | 表5。Pixel 5、分割と順序の同時最適化を1とした平均遅延。分割のみ1.12、順序のみ1.31、反復解1.04。 | 表4のシミュレーションと区別。逐次依存の強い単一要求のLLMに同じ並列性があるとは限らない。 |
