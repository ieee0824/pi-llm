# 05　エッジ推論でどの処理をどこに渡し、いつ読み込むか

2026-12-24 JST。1台の Raspberry Pi Zero W、OSなし、ARM1176 と VideoCore IV、Sarashina2.2 0.5B の対話1系列を対象にした論文30本の調査。以下の数値は既存の実機ログと原論文に限る。新しく推論やビルドはしていない。年は原則として初稿の公開年。arXiv の報告には査読前のものも含まれる。実装へのリンクは内容を確認した公開版で、論文評価時の版と同一とは限らない。

## 最初に見るべき時間

短い対話で最初に試したいのは、QPU が up 射影を処理している間に ARM が完了済みの gate 射影に SiLU をかける案の再確認。長い履歴なら先に ARM の注意計算を短縮する。SD からの重み先読みは、RAM に展開済みの同じモデルで生成を続ける間には出番がない。

| 既存の Pi 実測条件 | 1個当たりの時間 | ARM の注意計算 | CPU から見える QPU 待ち | 待ちだけを半減した場合 | 注意計算だけを半減した場合 |
|---|---:|---:|---:|---:|---:|
| 7入力後、出力2〜6個目 | 381.724 ms | 42.330 ms、11.09% | 233.742 ms、61.23% | 1.441倍 | 1.059倍 |
| 2,041入力後、出力2〜6個目 | 4,030.173 ms | 3,690.471 ms、91.57% | 233.830 ms、5.80% | 1.030倍 | 1.845倍 |

[実機の集計](../2026-12-24-sarashina-y-bottleneck/board.txt)と[測定条件](../2026-12-24-sarashina-y-bottleneck.md)による。Y、K8V7、CRC32 `c626818d`、元の重み 290,107,570 B。長文は同じ文字が続く特殊な入力で、両条件で選択 ID の揃う5位置を比較した。右2列は、他の区間を固定して `T / (T − 対象時間 / 2)` とした感度計算。QPU の実行時間には ARM と重なる部分があるため、待ち時間と足し合わせない。これらは特定版の基準値で、後から入れた最適化に同じ比率を仮定できない。

- **初回の定義を揃える。** 同じ実機ログで、2,047入力をすべて読む場合は最初の出力まで 2,749.576 秒、2,046位置再利用で 4.070 秒。再使用できた長さを省くと比較を誤る。さらに[起動時の重み変換](../2026-12-23-sarashina-repack.md)も別に扱う。
- **QPU 待ちの内訳を確かめる。** [命令数の集計](../2026-12-24-sarashina-y-bottleneck/qpu.txt)では1個の生成に265フレーム。300 MHz 固定と仮定した命令数由来の理想時間は 197.221 ms、短文の起動から完了までの区間は計 259.230〜264.978 ms。差にはメモリ待ちや起動などが混在する。233.742 ms 全体を起動の無駄とみなすことはできない。
- **別版の実測を混ぜない。** [K8V7 の高速化記録](../2026-12-24-sarashina-k8v7-fast.md)の[実機1層比較](../2026-12-24-sarashina-k8v7-fast/board-check.txt)では、2,047位置・1件で 169.951 → 112.595 ms、16件で 1,780.975 → 1,443.335 ms（各6対）。ここから全層・QPU 併用時の改善率を直接決められない。

以下で prefill は入力をまとめて処理する段階、decode は続きのトークンを順に生成する段階、TTFT は要求から最初の出力まで。入力毎秒と生成毎秒は分母に含む区間が違う。複数要求を合計した処理量、1系列の1個当たり遅延、単独カーネルの演算性能を別々に示す。

## 1　端末内の分担と同期

| # | 論文・年 | 原論文の条件と観察 | Pi に持ち込める部分と制約 |
|---|---|---|---|
| 01 | Chen ほか 2025 [Characterizing Mobile SoC for Accelerating Heterogeneous LLM Inference](https://arxiv.org/pdf/2501.14794) | HeteroInfer は GPU と NPU にテンソルを分割。§5.2・表4・図12。Snapdragon 8 Gen 3、バッチ1、Llama-7B の BELLE 対話は平均54入力・374生成で、全体が MNN 比 2.06倍。LongBench-TriviaQA は平均1,787入力・5生成と負荷が逆。 | 長い行列積と1行の積で分割比を変える根拠になる。共通のメモリを読む ARM と QPU では同時実行時の所要時間で割り振る。 |
| 02 | Xu ほか 2024 [Fast On-device LLM Inference with NPUs](https://arxiv.org/pdf/2407.05858)・[実装](https://github.com/UbiquitousLearning/mllm/tree/main/mllm/backends/qnn) | llm.npu は入力を定形ブロックに分解して NPU を利用。表5、Redmi K70 Pro、Qwen1.5-1.8B、LongBench 2wiki、1,451〜1,672入力・2〜4出力。llama.cpp 26.7秒、提案法 1.7秒。内訳の decode は双方 0.24秒。 | 入力の末尾をどこまで埋めるかを調べる。短い生成の高速化を示す数字として全体倍率を使えない。公開版は mllm の QNN バックエンド。 |
| 03 | Li ほか 2024 [Transformer-Lite: High-efficiency Deployment of Large Language Models on Mobile Phone GPUs](https://arxiv.org/pdf/2403.20041) | §3.3・図5。Snapdragon 8 Gen 3、Gemma 2B、入力128、MLC-LLM → 提案法で prefill 25 → 330、decode 11 → 30 tok/s。モバイル GPU 向けのレイアウト・融合などを合わせた比較。 | 行列積の出力を後段がそのまま読める配置にする。複数の変更を含むため、融合単独の効果は不明。 |
| 04 | Wang ほか 2025 [MNN-LLM: A Generic Inference Engine for Fast Large Language Model Deployment on Mobile Devices](https://arxiv.org/pdf/2506.10443)・[実装](https://github.com/alibaba/MNN/tree/master/transformers/llm) | §5、特に p.6。CPU と GPU 用に演算と配置を調整し、連続した並べ替え操作を領域単位で合成して中間書き出しを減らす。 | 固定グラフなので実行時に汎用変換器を入れず、起動時の整列、QPU 出力回収、後続の読み出しの間に往復が残る箇所を探せる。 |
| 05 | Li ほか 2026 [When NPUs Are Not Always Faster: A Stage-Level Analysis of Mobile LLM Inference](https://arxiv.org/pdf/2605.27435) | §III・図2・表III／V。Snapdragon 8 Gen 3、Android 15、Hexagon v75。4モデルで prefill は CPU が優位。Llama-3.2-3B の decode で行列積の平均は 348 → 208 µs、CPU に残る演算を含む演算時間集計では 1.14倍に縮む。 | 行列積単独、デバイスへの受け渡し、CPU に残る演算、実時間を区別する。細かい演算を渡すと同期費用が上回り得る。 |
| 06 | Cai ほか 2026 [Is Your NPU Ready for LLMs? Dissecting the Hidden Efficiency Bottlenecks in Mobile LLM Inference](https://arxiv.org/pdf/2607.05475) | p.9・§7.2・図9。OnePlus 15、Qwen2.5-1.5B の NPU prefill は GENIE 1,463.7、MNN 700.9、llama.cpp 115.1 tok/s。一方 decode は CPU の llama.cpp 55.7、NPU の GENIE 23.0 tok/s。 | 05 と順位が変わる。機種・実装・計算形式が揃わず、NPU の名称から向く段階を決められない。短い入力で最大長の作業領域を毎回処理していないかも見る。 |
| 07 | Xin ほか 2026 [Inference in the Shadows: Taming Memory Bandwidth Contention in Mobile LLM Inference with Sereno](https://www.usenix.org/system/files/osdi26-xin.pdf) | pp.8〜9。端末で映像などと推論が競合する状況で、推論の部分グラフごとの所要時間を基準値と比較し、実行のまとまりや間隔を調節する。 | 端末の他アプリとの共存は対象外。ARM の先読みと QPU の同時実行による遅延を、同じ形状のフレームの単独時と比較する測り方は参考になる。時間だけで帯域飽和を断定しない。 |
| 08 | Hadjiyianni ほか 2026 [Toward a Small ML Runtime Stack for Raspberry Pi 5 QPUs](https://arxiv.org/pdf/2606.09905) | 表2。Pi 5 の VideoCore VII、単一ヘッドに相当する INT32 注意演算。実行器を再利用した QPU-C が 12.81 GOPS、実行区間のみの QPU-E が 14.41 GOPS。 | 命令列・作業領域の再利用と、呼び出し側を含む測定を分ける設計が近い。世代・型・演算範囲が異なり、Pi Zero W での LLM 生成速度は推定できない。 |

VideoCore IV の補助資料として [Broadcom のアーキテクチャ資料のミラー](https://urpylka.com/posts/post-17/assets/bcm2835-videocoreiv_datasheet.pdf#page=16)、[qmkl の BLAS 実装](https://github.com/Idein/qmkl/tree/master/src/blas)、[py-videocore の SGEMM](https://github.com/Idein/py-videocore/blob/master/examples/sgemm.py)も確認した。これらは論文数に含めない。演算の割り振りを読む参考にし、ホスト側の Python や OS を前提とする起動手順は持ち込まない。

## 2　CPU と GPU の並列化と先読み

| # | 論文・年 | 原論文の条件と観察 | Pi に持ち込める部分と制約 |
|---|---|---|---|
| 09 | Zhao ほか 2024 [HeteGen: Heterogeneous Parallel Inference for Large Language Models on Resource-Constrained Devices](https://arxiv.org/pdf/2403.01164) | 図8。A10 24 GB と Xeon、バッチ1、入力512・生成64、メモリ制限を変更。演算の分割と転送の重ね合わせで OPT-30B の処理量は FlexGen 比で最大 **317%増**。 | 1系列でも独立な出力行を分担できる例。PCIe のある実験であり、Pi では分担で増える読み出し、部分結果の回収、遅い側を待つ時間を差し引く。 |
| 10 | Liu ほか 2026 [Automated Tensor Scheduling for Hybrid CPU-GPU LLM Inference on Consumer Devices](https://arxiv.org/pdf/2607.10183) | ATSInfer、図11〜13。ノート PC とデスクトップ、dense と MoE で、同じ層でもテンソルによる処理特性の差に応じて静的配置と負荷に応じた転送を組み合わせる。 | 同じ層の全射影を一律に決めず、Q/K/V・gate/up/down・出力射影の実測別に選ぶ。専用 VRAM を節約する PCIe 転送計画は対象外。 |
| 11 | Sugiura ほか 2026 [Layer-wise CPU-GPU Scheduling for LLM Inference on Memory-Limited Consumer GPUs](https://arxiv.org/pdf/2611.01393) | §§4〜5、pp.10〜11。OPT-30B／66B、バッチ1。decode は層ごとに CPU 計算・GPU 常駐・重み転送を選び、prefill は CPU 担当層も GPU に転送。隣接する実行先が変わる所だけ活性を受け渡す。 | 異なる入力件数ごとに計画を事前に用意する考え方が使える。1つの共有 RAM に重みを二重に保有する利益はない。 |
| 12 | Fan ほか 2025 [APEX: Asynchronous Parallel CPU-GPU Execution for Online LLM Inference on Constrained GPUs](https://arxiv.org/pdf/2506.03296) | 図6〜7。T4／A10 の複数要求で CPU に移す注意計算量を所要時間の予測から制御。vLLM 比で最大96%増はシステム処理量。1個当たり遅延には待ち行列を含む。 | 依存関係を満たす作業だけを空き時間に配置する点が参考になる。別要求の線形層を同時実行できない1系列では重なりの余地が狭い。 |
| 13 | Sheng ほか 2023 [FlexGen: High-Throughput Generative Inference of Large Language Models with a Single GPU](https://arxiv.org/pdf/2303.06865)・[実装](https://github.com/FMInference/FlexLLMGen) | §§3〜4・表2〜4。T4 16 GB、CPU メモリ、SSD、OPT-175B、入力512・生成32、有効バッチ256（32×8）。非圧縮で入力処理込み 0.69、生成区間のみ 0.83 出力 tok/s。 | 重みを1回読んで複数件に使うための処理順。既知の入力位置をまとめる用途には使える。1系列の未来の生成位置は未確定で、同じ大バッチ化はできない。 |
| 14 | Mohite 2026 [FusionML: Prefill, Not Decode - Mechanism and Boundaries of CPU+GPU Co-Execution on Unified-Memory Apple Silicon](https://arxiv.org/pdf/2607.22785)・[著者リポジトリ](https://github.com/ommo007/FusionML) | 図5。M4／M4 Pro 各24 GB、Qwen2.5-7B-Instruct BF16、貪欲生成、入力2k・4k・8k。MLX-LM の prefill のみ行分割し、同じトークンで TTFT は 1.18〜1.25倍に改善。decode は M4 7.1 → 7.1、M4 Pro 13.4 → 13.5 tok/s。 | 09 への重要な留保。共有メモリで両方が同じ帯域を必要とすれば並列化の余地は小さい。図5の decode は分割を適用していない対照区間。リポジトリの公開ページでは図5のパッチと測定ログの所在までは確認できなかった。 |
| 15 | Long ほか 2026 [EdgeAgent: Orchestrating On-Device LLM inference for End-User Multi-Agent Systems on CPU-GPU Unified Memory Architectures](https://arxiv.org/pdf/2610.03394) | 表1。Apple M4 で読み出す総量を揃えたマイクロベンチマーク。CPU と GPU の同時実行は GPU 単独比で 4,096×4,096 なら 1.36倍、4,096×128,256 なら 0.99倍。 | 多数のエージェント用のスケジューラは不要でも、幅が違えば分担の採否が変わるという実測は重要。通常の射影で得た利得を語彙出力にも仮定しない。 |
| 16 | Li ほか 2025 [Pushing up to the Limit of Memory Bandwidth and Capacity Utilization for Efficient LLM Decoding on Embedded FPGA](https://arxiv.org/pdf/2502.10659) | 表II。OS なしの KV260、DDR4 4 GB・19.2 GB/s、LLaMA2-7B W4。重みバースト転送に合わせた配置と演算融合で decode は 4.9 tok/s。著者の帯域上限推定 5.8 tok/s の 84.5%。 | OS を使わず配置を固定する点が近い。長い連続アクセスと中間書き戻し削減を参考にする。FPGA の専用回路と異なり、QPU は重みの展開にも命令を消費する。84.5% はグラフの実行率や汎用的な目標値ではない。 |

## 3　RAM に載らない重みと履歴をどう扱うか

| # | 論文・年 | 原論文の条件と観察 | Pi に持ち込める部分と制約 |
|---|---|---|---|
| 17 | Alizadeh ほか 2023 [LLM in a flash: Efficient Large Language Model Inference with Limited Memory](https://arxiv.org/pdf/2312.11514) | §3・表3。OPT-6.7B、Metal M1、モデルの約半分の DRAM。必要な FFN 行を予測し、最近読んだ行を再利用、対応する重みを隣接配置。単純読み出し → 提案法で1個当たり I/O 2,196 → 92 ms、計算 193 → 438 ms、管理 0 → 35 ms、全体 2,389 → 565 ms。 | 読み出しが消えても計算は増え得る反例。すでに RAM 常駐なら節約できるフラッシュ I/O はなく、疎な実行の追加費用だけを負う危険がある。 |
| 18 | Song ほか 2023 [PowerInfer: Fast Large Language Model Serving with a Consumer-grade GPU](https://arxiv.org/pdf/2312.12456)・[実装](https://github.com/SJTU-IPADS/PowerInfer/blob/main/powerinfer-py/powerinfer/solver.py#L387-L465) | §8.3.1・図15。Falcon-40B、PC-High、llama.cpp 比。予測器と疎な演算の追加まで 3.32倍、さらにニューロン単位の配置・実行で 7.80倍、配置方針も加えて 11.69倍。各値は累積。 | 頻出行を GPU に置き、残りを CPU で処理する前提。Sarashina の SiLU は負入力でも一般に非ゼロ。実測した疎性と予測誤差、追加の品質評価がなければ同じ省略はできない。 |
| 19 | Xue ほか 2024 [PowerInfer-2: Fast Large Language Model Inference on a Smartphone](https://arxiv.org/pdf/2406.06282) | 図10。OnePlus 12、利用可能メモリ19 GB、TurboSparse-Mixtral-47B、decode は LLMFlash 3.74、提案法 11.68 tok/s。ニューロン群に分けて読み込みと計算を重ね、密度に応じて実行先を選択。 | 疎化済みモデルとスマホのストレージが前提。通常の Mixtral や現在の Sarashina では、連続して読むブロックと計算を重ねる部分だけを抽出する。 |
| 20 | Kim ほか 2025 [Rethinking I/O Caching for Large Language Model Inference on Resource-Constrained Mobile Platforms](https://www.mdpi.com/2227-7390/13/22/3689) | 図4〜5。起動時の一方向走査、小さな頻出領域、重みの巡回読みを識別する。アクセス記録を使った評価で、I/O 開始 50 µs、ページ 4 KB などを仮定したデータ取得時間。 | OS のページキャッシュはない。将来 SD 常用時に頻出メタデータを常駐させる判断材料。キャッシュヒット率や計算上の取得時間を、実機での生成毎秒と区別する。 |
| 21 | Yu ほか 2026 [mzCache: On-Device LLM Memory Management under Multitasking](https://arxiv.org/pdf/2609.01338) | 図9。Android 上の llama.cpp、退避後のメモリ残存率 0／25／50／75%。必要な先頭側を優先して CPU で復元しつつ GPU を始動し、ストレージへの部分退避方式に比べ TTFT を 2.1〜5.5倍改善。 | 他アプリのメモリ圧迫を受けない環境での優先度は低い。復元順が効くのは一部の読み出しが未完了の状態から安全に再開できる場合に限る。 |
| 22 | Wang ほか 2026 [NPUGen: NPU as KV Generator for Stable Long-Context Mobile LLM Inference](https://www.cs.cityu.edu.hk/~zhenjili/2026-MobiCom-NPUGen.pdf) | §4.2・図8。Snapdragon 8 Gen 3、Llama-3.1-8B、32K。保存した隠れ状態から不足する KV を空いている NPU で再計算。10.8 tok/s、1個当たり遅延の99パーセンタイル 216 ms。ストレージ退避では 982 ms 超の停止が発生。 | [現行の次元](../../ja/sarashina/src/net.rs)は隠れ状態1,280、K と V は各640。要素数は同じで、単に置換するだけでは保存量が減らない。K8V7 との差、再計算の精度と追加演算、独立した実行器の有無を要確認。 |

## 4　実機での比較、長時間運転、電力

| # | 論文・年 | 原論文の条件と観察 | Pi への読み替え |
|---|---|---|---|
| 23 | Nguyen・Nguyen 2025 [An Evaluation of LLMs Inference on Popular Single-board Computers](https://arxiv.org/pdf/2511.07425)・[実装](https://github.com/BillulloNex/lemonade-benchmark) | §§4.1〜4.2・図1〜2。Raspberry Pi 4／5、Orange Pi 5 Pro の Ollama を各入力4回。Llamafile の出力処理が3〜4倍という比較は Orange Pi 5 Pro の高性能コア4個を使用。Raspberry Pi は互換性のため比較から除外。 | 異なる世代への転用を避ける。モデル数は §4 冒頭で18、他箇所で25と表記に揺れがあり、速度の序列は条件別に読む。 |
| 24 | Laskaridis ほか 2024 [MELTing point: Mobile Evaluation of Language Transformers](https://arxiv.org/html/2403.12844v2)・[実装](https://github.com/brave-experiments/MELT-public) | 図8。Zephyr-3B 4-bit、連続50件。iPhone 14 Pro の LLMFarm では反復に伴い速度が変動、Jetson AGX 50 W の llama.cpp では比較的安定。端末と実装が同時に異なる。 | 同じ短文を計測の前後に挟み、待機から復帰した直後と連続運転を区別する。単発の記録から持続性能は読めない。 |
| 25 | Tummalapalli・Arayakandy 2026 [LLM Inference at the Edge: Mobile, NPU, and GPU Performance Efficiency Trade-offs Under Sustained Load](https://arxiv.org/pdf/2603.23640) | pp.13〜14。Qwen2.5-1.5B 4-bit、固定258入力、貪欲生成、ウォーム状態で20反復。iPhone 16 Pro はピークから約40%低下し約23.7 tok/s、Galaxy S24 Ultra は約15%低下。 | 初回を除くだけでは変動を取りきれない。計測の順序と経過時間、周波数、異常フラグを併記する。各端末で実装が異なるので機種単独の優劣には使わない。 |
| 26 | Huang ほか 2025 [MNN-AECS: Energy Optimization for LLM Decoding on Mobile Devices via Adaptive Core Selection](https://arxiv.org/pdf/2506.19884) | §5.4・表9。Qwen2.5-1.5B、4データセット平均の decode、MNN → コア選択あり。Xiaomi 15 Pro は 37.1 → 45.6 tok/s、V30 Pro は 23.0 → 20.9 tok/s。エネルギーは双方減少。 | 単一 ARM に CPU コア選択はない。QPU の並列数は一度実測で決め、同様に電力最小と遅延最小が違い得ることを明示する。 |
| 27 | Chen ほか 2026 [DVFS for Small Language Model Inference on Mobile Edge Devices](https://arxiv.org/pdf/2609.13153) | 図8。Jetson AGX Orin／Orin NX、GPT2・Qwen など。DVFSLM の1個当たりエネルギーは既定方式 RULE 比で最大12.4%、GearDVFS 比で最大8.4%改善。 | 速度だけの比較ではクロックを揃える。省電力の割合からそのまま同率の速度向上を期待できない。 |
| 28 | Islam ほか 2025 [Characterizing and Understanding Energy Footprint and Efficiency of Small Language Model on Edges](https://arxiv.org/pdf/2511.11624) | 表III〜IV。Llama 3.2 の MMLU 1推論は Raspberry Pi 5 で 4.06秒、Jetson Orin Nano の CPU で 3.92秒、同 GPU で 0.57秒。MMLU は処理件数、HellaSwag 等はトークンで集計。 | 質問1件の時間を生成1個の時間として扱うと大きく誤る。数値精度、入力長、出力の採点方法も合わせて確認する。 |
| 29 | Husom ほか 2025 [Sustainable LLM Inference for Edge AI: Evaluating Quantized LLMs for Energy Efficiency, Output Accuracy, and Inference Latency](https://arxiv.org/pdf/2504.03360)・[評価データ](https://github.com/ejhusom/neurips-edge-llm-challenge-sampled) | 要旨・評価設計。Raspberry Pi 4、4 GB、Ollama の量子化済み28モデルを5課題で評価し、ハードウェアによる電力測定に正答率と遅延を併記。 | 出力の短さや失敗で速くなったケースを区分する。英語課題の正答率を日本語での品質の代用にできない。リンク先は評価用の抽出データ。 |
| 30 | Tian ほか 2025 [CLONE: Customizing LLMs for Efficient Latency-Aware Inference at the Edge](https://www.usenix.org/system/files/atc25-tian.pdf) | §1、pp.2〜3。端末に応じた枝刈りと LoRA による調整を事前に済ませ、実行中は層単位で周波数を制御し、遅延目標下のエネルギーを最小化。 | 同じ重みでの改善と再学習を伴う変更を別に比較する例。ARM の周波数可変制御だけを取り出して論文全体の倍率を再現できる保証はない。 |

## Pi での優先順位と反例

1. **短い文脈では、独立な計算を先に行う。** [ゲート処理の旧比較](../2026-12-23-sarashina-gate-overlap.md)の1巡目、5問・60位置で A1 と C1 の上位2件の ID とスコアが一致。GPU 待ちは 233.42 → 209.12 ms、ゲート自身は 24.94 → 29.96 ms で、2個目以降が合計5.35%短縮した。2巡目は所定の条件を完了できず **判定保留**。既存の [apply_up](../../ja/sarashina/src/net.rs) と [project](../../ja/sarashina/src/accel.rs) は独立になる場所を明示している。up は元の入力を読み、SiLU は既に計算済みの gate だけを読む。最後の積は up 完了を待つ。05・07・14 の指摘どおり、ゲート単独や待ち単独の改善率では判定できない。
2. **その次は Q/K の回転を前に移す余地を調べる。** [層の処理順](../../ja/sarashina/src/net.rs)と [K8V7 の処理](../../ja/sarashina/src/kv_fast.rs)を見ると、現在は Q・K・V の射影が完了してから位置回転を行う。Q が確定した後の K 射影中に Q を、K が確定した後の V 射影中に K を回転させる余地がある。これは **未検証の案**。位置番号の確定、元の入力や先読みバッファとの非共有、キャンセル・再試行時の二重回転防止が必要。既存の先読み後に残る K と V の各待ち区間が小さければ対象から外す。履歴走査が占める長文の大部分は残る。
3. **先読みの深さを無条件に増やさない。** 既に [QPU 命令列](../../ja/sarashina/gemv4look.qasm)と CPU 側の次フレーム準備がある。[TMU の比較](../2026-12-23-sarashina-tmu.md)では旧 U → W の5問で待ちは 212.37 → 199.17 ms、CPU 展開は 115.64 → 118.62 ms、続きの短縮は2.21%。[倍率の読み出し](../2026-12-23-sarashina-scale-load.md)の6問では X → Z で復元が約57 ms短くなり、待ちは約21 ms増えた。Y → Z の追加短縮は0.94%。別々の版で得た差は足せない。09・14・15 を踏まえ、同じ形の仕事で CPU 単独、QPU 単独、重ねた場合を区別し、最終的には1個分の経過時間を比較する。
4. **入力と生成で分けて選ぶ。** [入力末尾の既存比較](../2026-12-23-sarashina-prefill-tail.md)では特定の端数を選んだ6問で、一律の埋め合わせは5〜6入力を1.28〜1.29%悪化させた。選択的に埋めた場合は9・10・13・14入力で初回を5.48〜8.53%短縮した。一般の入力長分布での平均ではない。[QPU 仕事数の比較](../2026-12-23-sarashina-workers.md)でも旧8件 → 12件で続きの時間は5問合計17.43%短縮しており、単純に並列数を増やす施策は既に検討済み。
5. **長い文脈では注意計算を優先する。** 22 の条件と違い、空いている別の NPU はない。まず1件生成と複数位置の入力を切り分けて、既存 K8V7 の復元・内積・値の加重和を評価する。QPU に移す候補では、転送する KV、QPU が実際に読み書きする量、部分和の回収、ARM 上の正規化、同期を漏らさない。最初の表の長文条件では待ちを半減しても全体は約1.03倍にとどまる。

確認時は、重み、既存接頭辞の長さ、出力数、周波数を固定する。TTFT、出力2個目以降の各間隔、要求全体を別に記録し、交互の順序でも改善が残るかを見る。同じ出力を求める変更は ID とスコア、予測や省略を導入する変更は未使用の日本語データで品質も検証する。ここまでが資料と既存ログからの提案で、再現の成否は未判定。
