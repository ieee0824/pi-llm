# 01　低ビット内積の途中結果を何回使えるか

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [文献表](papers.csv)

2026年12月25日 JST。一次資料の検索は12月24日 UTC まで。[前回の低ビット演算の調査](../2026-12-24-llm-speed-literature/01-low-bit-kernels.md)にある T-MAC、LUT-GEMM、FLUTE、RegLUT などを再録せず、重複の探し方、表を作る費用、乗算の位置、復号の手順に注目した。新規の実測・実装は行っていない。

**部分和を共有する範囲が、速度にも精度にも効く。** 同じ入力を多数の出力行に使う時の表引き、一行の中で同じ値の重みをまとめる方法、似た重みの部分和を補正する方法は、それぞれ使える範囲が違う。入力を一括処理した結果と、続きを1個ずつ生成した結果を分けて読む必要がある。

## Pi Zero Wで既に分かっている条件

- [Qwen2.5-Coder 0.5B のQW41 C版](../2026-12-24-qwen-fmatrix.md#L34-L44)は493,961,216個の係数を32個ずつにまとめ、各組に符号付きFP32倍率を1個置く。ゼロ率12.38047%、全ゼロの組は0。整数符号のゼロは格納値8。[QPUの1位置用内積](../../ja/sarashina/gemv4qwen.qasm#L106-L190)は4つの和を作ってから倍率を掛ける。既に[64行の読み出し配置を変更](../2026-12-25-qwen-5tps.md#L65-L70)しており、連続アクセスの利得を重ねて数えられない。
- [ゼロ点を一括補正した既存の比較](../2026-12-25-qwen-10tps.md#L44-L51)では、各係数の減算を外し、入力32個の和を全行で共有した。1位置のQPU発行時間の計算上の下限は96.747から59.242 ms。一方、実機のC・Go 2問では6.4265から6.10999 token/sに低下した。上位2個のIDは124個とも一致したが、両スコアのビットまで一致した例は0個。実数上の式が等しくても、FP32で足し順や係数展開を変えると丸めが変わる。
- [Sarashinaの混合幅版](../2026-12-24-q4-rans-further/size-bounds.md)は32個からタイル内の1行まで共有幅が変わる。1倍率あたり何回使えるかという点で、QW41とは性質が違う。両方とも、既存の整数や倍率を保存できることと、演算後に同一スコアが得られることは別の条件になる。

## 代表例を3件

### 同じ行で同じコードを集める

[Decode Late, Multiply Once の第3、10節](https://arxiv.org/pdf/2610.31913#page=2)は、各重みで入力を掛ける代わりに、整数コードごとに入力を加算し、その合計に対応する重みを一度だけ掛ける。重みが非線形のコードブックでも使える。論文の長さ1,024、4ビットの例では乗算回数が64分の1になる。この数字は同じ復号表を1,024個で使える時の計数である。

QW41の1グループの入力を x、格納値を c、倍率を s とすれば、実数での寄与は次のように書ける。

> s × Σᵥ (v−8) × [cᵢ＝v となる位置の xᵢ の合計]、v は0から15

32個の中で16個の箱を使う素直な形では、32回の係数積が16回になる。ゼロの箱を省く工夫や最後の共通倍率の積はこの回数に含めていない。箱の初期化、どの箱に足すかの選択、最後の合計が加わる。異なる倍率の組をそのまま同じ箱に混ぜられない。計算資源の換算では、出力1行に16個のFP32の箱で64 B、16行並列なら1,024 B相当の値を同時に保持する。どこに格納できるか、入力をどのレーンに振るかで実行コストが変わる。

### 多数の行から使う部分和のうち、一部だけを残す

[Selective Partial Sum Reuse の図11](https://arxiv.org/pdf/2612.22645#page=11)の HPPC は、ビット面で繰り返す部分和のうち、定義に使う加算とパターン同士の重なりを含めて効果の大きなものに表を絞る。W4A8の行列積で、HPPC-Liteより加算の残りが22.5%少ない比較対象でも、短い単位に分けると同じ範囲を4回に分けて処理する必要があり、Liteの方が約1.02倍速かった。HPPC-PlusのGemma4 E2Bでのメモリ転送量は比較元の1.12〜1.13倍。シミュレーションで扱ったAlveo U50とPiでは使える帯域が異なる。

QW41の符号を4つのビット面に分けた時の**全パターン表**の大きさも算術で比較できる。入力を r 個ずつまとめ、その区間で各ビットが立つ位置の入力だけを足した値を全通り保持する。ある32個の入力の組を多数の出力行が使う場合、4ビット面が同じ入力表を参照できる。ビット別の和に1、2、4、8を掛けて合算し、ゼロ点分を引く。この例は未計測で、HPPCそのものの実装寸法ではない。

| r | 32入力分の表に必要なFP32の個数 | 表の大きさ | 1出力行、32入力当たりの表参照回数 |
|---|---:|---:|---:|
| 2 | 16 × 4 | 256 B | 64 |
| 4 | 8 × 16 | 512 B | 32 |
| 8 | 4 × 256 | 4,096 B | 16 |
| 16 | 2 × 65,536 | 524,288 B | 8 |

上の表は全パターン、入力1位置分、補集合による半減なし。r＝4では32回の積が32回の表参照に置き換わるだけで、表の準備も必要になる。特定のビット列だけを保持する動機はここにある。逆に、行ごとに異なる位置を指定して分散したメモリを読むコストや、選んだパターン番号・例外を書き込む量も加わる。

### 同一パターンを探す代わりに、近いものから足し引きする

[ISTSの図13・15・16](https://arxiv.org/pdf/2611.34630#page=11)は、共通の参照パターンから異なるビット位置だけを修正する。例として「入力1・2・4番の和」を保持していれば、「1・3・4番の和」は2番を引いて3番を足せばよい。この3項の例だけでは新規計算と同じ2演算だが、共有する項が長ければ差が出る。完全一致する重みの列が乏しくても、共通するビット位置には余地があり得る。

同論文の LLaMA-2-7B では、片方向の修正に対し双方向を許した時の適用範囲が69.6%から93.52%になり、双方向版は先行方式TA-Dの1.23倍。さらに一部の修正を捨てる FlipPrune による1.12倍分は近似処理を含む。専用回路上でも読み出しに制約される逐次生成では利得が小さくなる。実数として全修正を保持しても、FP32で参照和から引き直すと相殺誤差が生じ得る。

## 反対の結果が見える比較

- [MCBPの図19・21](https://arxiv.org/pdf/2509.10372#page=11)ではビット面の重複を省く BRCR の効果がタスクで異なる。LLaMA-7B、Dolly要約の1K入力・48出力で3.9倍、MBPPのコード生成で1.2倍。GPUのソフトウェア処理だけの内訳でも、理論演算量を5.7分の1にして、処理数の向上は1.2倍だった。速度に必要な照合と並べ直しが原因と報告している。
- [Ditto 表3](https://arxiv.org/pdf/2603.29813#page=16)では同じCode Llama-7Bが、FP32の素朴な処理で0.50 token/s、4ビット化だけで0.42、FP32でBLAS利用だけなら2.4、4ビット化とBLAS利用の併用で3.5。4ビット版2条件は同じ重み。Apple M4の評価であり、比較対象のFP32に既にBLASを使えば速度差の分母は2.4になる。
- [QIGen 図4](https://arxiv.org/pdf/2307.03738#page=5)でもLLaMA-13Bの列全体を使った場合と、30Bを16、32個の小さな単位に分けた場合で、llama.cppに対する優劣が逆転した。前者の最大倍率を幅32のQW41へ移せない。

## 追加で確認した原典

年はarXivの初版。Wは重み、Aは入力活性のビット幅、GEMVは行列とベクトルの積。速度を直接報告しない数理、回路、圧縮の論文は該当する測定量を明記した。旧調査にある反復抑制用の[DITTO](../2026-12-20-decoding-literature.md#L21)は、下表のコードLLMコンパイラとは別の論文である。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2026 | [Decode Late, Multiply Once: Rethinking the Dot Product for Quantized Weights](https://arxiv.org/pdf/2610.31913#page=10) | コードごとの箱に入力を振り分け、各箱に一度だけ重みを掛ける。非一様な復号表も対象。 | §10、表7。合成の4ビット、長さ4,096、40試行。FP64基準、積の絶対値和で規格化した平均誤差が従来FP32積和1.9×10⁻⁸、FP32の箱1.2×10⁻⁹。 | 学習済みモデルの速度測定はない。整数でオーバーフローしない時は等価。浮動小数では加算順が変わる。 |
| 2026 | [Selective Partial Sum Reuse for Bit-Sliced Matrix Multiplication](https://arxiv.org/pdf/2612.22645#page=11) | HPPC。出現回数と重なりから一部のビットパターンだけ選び、依存する順に部分和を定義する。 | §4.3・図11。W4A8、バッチ1、2,048入力、Gemma3・Qwen3・Gemma4 E2Bの行列積のシミュレーション。PlusはTransitive Arrayの1.32倍、LUT Tensor Coreの1.38倍。 | 1K〜4Kの入力処理全体では順に1.20、1.24倍。逐次生成は別。特殊な表現で転送量が増える。 |
| 2026 | [A Differential Computing Accelerator for LLM Inference Leveraging Bit-Slice Transition Sparsity](https://arxiv.org/pdf/2611.34630#page=12) | ISTS。参照ビットパターンからの0→1と1→0を、入力の加算・減算に変換する。 | 図13、15、16。W4A8、入力1,024、生成128、バッチ8の専用回路評価。全方式のISTSはTA-D比平均1.27倍、MCBP-BRCR比1.41倍。 | 一致しない位置を全て直す方式と、一部捨てるFlipPruneを区別。後者を含む全体の倍率で精度不変は主張できない。 |
| 2025 | [MCBP: A Memory-Compute Efficient LLM Inference Accelerator Leveraging Bit-Slice-enabled Sparsity and Repetitiveness](https://arxiv.org/pdf/2509.10372#page=11) | MCBP。ビット面の一致の再利用、上位ビット圧縮、履歴の段階予測を分けて評価。 | 図19、21。LLaMA-7B、要約の1K入力でBRCRは3.9倍、MBPPコード生成では1.2倍。GPUだけでのBRCR適用は理論演算量5.7分の1に対し処理数1.2倍。 | 全体の高速化には専用の連想メモリ、履歴の近似処理も寄与。GPUでの重複検索が高くつく。 |
| 2026 | [Compiling Code LLMs into Lightweight Executables](https://arxiv.org/pdf/2603.29813#page=16) | Ditto。コード生成モデルに、ブロック別の重心索引の復元とGEMVを融合し、LLVMでBLAS呼出しに置換。 | 表2・3。Apple M4 CPU、Code Llama-7B。4ビット化だけで0.42、最適化併用3.5 token/s、全精度のBLAS版2.4。 | 4ビットの2条件でHumanEval+のpass@1は36.66と同じ。全精度35.41とは異なり、生成IDの一致を意味しない。 |
| 2023 | [QIGen: Generating Efficient Kernels for Quantized Inference on Large Language Models](https://arxiv.org/pdf/2307.03738#page=5) | QIGen。レジスタ容量とキャッシュ容量の制約を分けて、入力・出力の分割と展開順を生成する。 | 式4・5、図4。AMD EPYC 7742、64スレッド、AVX2。llama.cpp q4_0比、LLaMA-13Bで全列単位なら最大2.6倍。30Bの幅16、32では負けた。 | 幅の変更で量子化結果も変わる。ARM1176ではAVX2命令やレジスタ数が異なる。 |
| 2020 | [BiQGEMM: Matrix Multiplication with Lookup Table For Binary-Coding-based Quantized DNNs](https://arxiv.org/pdf/2005.09904#page=10) | BiQGEMM。入力の短い区間で可能な二値内積を列挙し、出力行と複数のビット面で使い回す。 | 図5・6・12。一般の量子化DNN向け。CPU単一スレッドで出力次元が大きいほど表を共有。PC側の図12(a)でバッチ128超では3ビット版よりEigen・MKLが速い。 | LLM全体の計測ではない。モバイルCPUで同じ境界にはならない。 |
| 2026 | [Breaking the 1.58-bit Barrier for Ternary LLMs](https://arxiv.org/pdf/2609.16338#page=9) | BITCOS。三値重みを存在ビットと非ゼロ符号の列に分け、整数列の展開にかかる費用も測る。 | 表I、図14。5三値/バイトを128個で切った1.625ビットと比べ、ゼロ率37.5%超で符号側が縮む。7モデル、単一要求256出力、Arc Pro B70でXeTLA int2比1.02〜1.27倍。 | 閾値は三値向け。QW41のゼロ率12.38%と異なるうえ、4ビットでは非ゼロを符号1ビットで表せない。 |
| 2026 | [FairyFuse: Multiplication-Free LLM Inference on CPUs via Fused Ternary Kernels](https://arxiv.org/pdf/2604.20913#page=6) | FairyFuse。正負のマスクを取り出し、マスク付き加減算を融合。内側の乗算を除く。 | 表3〜6。LLaMA-2-7B、Xeon 8558P。1スレッド対1スレッドのGEMVでFP32比2.0〜6.6倍。全体ではQ4_K_Mの26.15に対し三値版32.43 token/s。 | 三値化で重みが変わる。4096角のH200実装はFP16の24.5 µsに対し三値版3,200 µsと逆転。 |
| 2026 | [Litespark Inference For CPUs: Ultra-Fast SIMD Framework for Ternary (1.58-bit) Language Models](https://arxiv.org/pdf/2605.06485#page=10) | Litespark。三値をSIMD用に事前配置し、ゼロ点補正に必要な列和を先に持つ。 | §4.1.5、§6.1〜6.2・表4。BitNet b1.58 2B-4T、Apple M5 Max。浮動小数で密に扱うPyTorchの2.20に対し、NEON SDOTとINT8活性で39.92 token/s。 | 比較元は専用の三値カーネルを使わない。Pi Zero WのARMv6にはSDOTもNEONもない。 |
| 2025 | [SBVR: Summation of BitVector Representation for Efficient LLM Quantization](https://arxiv.org/pdf/2509.18172#page=7) | SBVR。非一様な重みをビットベクトルの和で表し、コードブックの散在アクセスを避ける。 | 表3。Llama 3.2-1B、バッチ1、1出力の時間はFP16 Torch 10.81、4ビットSBVR 3.56、GPTQ 4.18、AWQ 2.59 ms。 | 量子化版はCUDA Graphも使用。4ビット内でAWQを上回らず、同じ整数列の計算でもない。 |
| 2026 | [SAGE: Pushing 2-Bit Vector-Quantized LLMs toward Real-World Usability](https://arxiv.org/pdf/2610.14745#page=9) | SAGE。情報量の大きい入力チャネルを別々の組に散らし、方向と大きさへのビット配分も変える。 | §4.4・図5。RTX 4090、Qwen3-4B-Instruct-2507、バッチ1、128入力・1,024出力とその逆。入力処理込みの非ストリーミング生成でFP16比2.31〜2.55倍。 | 符号2.25ビット/重みのほかに表と置換情報がある。埋め込み・出力ヘッド・正規化は未量子化。 |
| 2026 | [TileFuse: A Fused Mixed-Precision Kernel Library for Efficient Quantized LLM Inference on AMD NPUs](https://arxiv.org/pdf/2606.11357#page=13) | TileFuse。重みと付随情報を事前に並べ、低ビット展開、倍率適用、積和を融合。4×8の演算器に重みを二次元に分配。 | 図11a。AMD XDNA2 NPUのGEMV。BF16の固定版比で事前配置だけで20%超の改善。W4A16、カーネル、転送の最適化を合わせて最大281%改善と報告。 | 元の帯域律速のままでは演算改善が効きにくい。全モデルの生成速度ではない。 |
| 2025 | [T-MAN: Enabling End-to-End Low-Bit LLM Inference on NPUs via Unified Table Lookup](https://arxiv.org/pdf/2511.11248#page=9) | T-MAN。2段の表と重み配置を入力処理と生成で共有し、後者ではベクトル演算器を使う。 | §6.3、§6.5.2・図17。Snapdragon 8 Gen 3でBitNet-2Bの生成49.1 token/s。読出し・復元・積の3段化だけの比較は直列比1.5倍。 | 専用行列器とベクトル器があるNPU。QNNとの比較は量子化の単位が異なる。 |
| 2026 | [Multi-Scale Dequant: Eliminating Dequantization Bottleneck via Activation Decomposition for Efficient LLM Inference](https://arxiv.org/pdf/2605.13915#page=12) | MSD。重みの復元を減らすため、少数の入力を粗い成分と残差の2回に分け、低精度の積を合成。 | §3.5〜3.8。W8A16、小バッチの転送モデル。2回の演算中に重みを保持できれば主項が約3分の1。2回読むと約1.5分の1。 | 低精度で倍の演算性能が必要。転送量の見積もりであり、実機の速度や現行FP32との一致ではない。 |
| 2026 | [XOR-Trellis: Ultra-Low-Complexity Dequantization and Curvature-Aware Hadamard-Free LLM Quantization](https://arxiv.org/pdf/2610.00432#page=5) | XOR-Trellis。重み列を状態遷移で持ち、過去の状態から小さなFP4の値集合を選ぶ。 | §3.6。16ビットの65,536状態を全列挙せず、4×4の表と前段の約14個の2入力XORゲートで値を復元。 | ゲート数の評価。学習済み重みを再量子化し、現在のQ4を無損失で置き換えるものではない。 |
| 2024 | [LUT Tensor Core: A Software-Hardware Co-Design for LUT-Based Low-Bit LLM Inference](https://arxiv.org/pdf/2408.06003#page=10) | LUT Tensor Core。表引き用の小表を量子化し、積和回路と同程度の面積で並列度を上げる。 | §4.4、表1。BitNet b1.58 3B、W2A8。A100相当のバッチ1・系列2,048のシミュレーションで、INT8 Tensor Core 67.06 ms、LUT-8X 38.02 ms。 | 28 nm・1.41 GHzへの正規化。表の7.47 msはバッチ1,024・系列1であり、単独の続きの所要時間ではない。 |
| 2025 | [Platinum: Path-Adaptable LUT-Based Accelerator Tailored for Low-Bit Weight Matrix Multiplication](https://arxiv.org/pdf/2511.21910#page=6) | Platinum。表の生成でどの和からどの和を作るかをオフラインで決め、三値専用経路とビット逐次実行を切替。 | 図10。BitNet b1.58-3Bのカーネルで、M2 Proの16スレッドT-MAC比、入力時2.15倍、生成時1.75倍。自身のビット逐次版に対し順に1.4倍、1.3倍。 | 専用ASICのシミュレーションとCPU実測を比較。論文中の異種ベースラインごとに速度差が大きい。 |
| 2025 | [TENET: An Efficient Sparsity-Aware LUT-Centric Architecture for Ternary LLM Inference On Edge](https://arxiv.org/pdf/2509.13765#page=9) | TENET。対称な三値表、動的な入力の間引き、圧縮形式の展開、QKV射影と注意計算の連結を併用。 | 図11〜12。BitNet 1.3B・3B。最適化A100に対して生成段階はFPGA平均1.45倍、ASIC評価平均1.7倍。 | 入力の半分を落とす設定と疎な注意を含む。3/4まで増やすと特に1.3BでPPLが悪化。 |
| 2026 | [Unified Lookup-Table Inference with Signed-Digit K/V Caches for Ternary LLMs](https://arxiv.org/pdf/2608.03229#page=15) | 三値線形層と注意計算で同じ表を使えるよう、K/Vを符号付き桁で記録。書き途中のVブロックだけ別に保持。 | 図11・表3、4。500 MHz、128 GB/s、4K、バッチ1・8・32の幾何平均。面積を合わせたA8の試算でBitNet-2Bの平均生成時間は1.92分の1。 | 9課題の平均精度は同じ重みで密なK/Vを使う場合から0.72ポイント低下。速度はシミュレーション。 |
| 2026 | [PALUTE: Processing-In-Memory Acceleration via Lookup Table for Edge LLM Inference](https://arxiv.org/pdf/2606.08891#page=5) | PALUTE。メモリ近傍で表を生成し、積和と単項の非線形演算をDRAM内で参照する。 | §4.1.3、表2。Qwen3-4B、W4A4、3次元DRAMのシミュレーションで1,264 token/s。面積当たり11.25 token/s/mm²は比較元CHIMEの22.01を下回る。 | DRAMの縦方向に並列参照する設計。帯域も電力も初代Piとは比較できない。 |
| 2023 | [Common Subexpression-based Compression and Multiplication of Sparse Constant Matrices](https://arxiv.org/pdf/2303.16106#page=4) | 一般の定数行列用。列を対にして共有可能な部分式を検索し、式の参照をCSR形式に加える。 | §IV、表I、図4。1 GHzの単一x86をgem5で模擬。100角、2値、密度50%で加算5,000→3,326。1,000角では低密度ほど通常CSRが優位。 | LLMの実測ではない。出力別の倍率を共有できる範囲と、参照番号を読む費用が別に残る。 |
| 2026 | [Compression of Constant Matrix Multiplication with Column-Paired Common Subexpression-based Quantization](https://arxiv.org/pdf/2612.10603#page=12) | AxRy。重みにある共通部分を探す発想を逆にして、列対の部分式を共有しやすいよう符号表を選ぶ。 | 表3、§5。分類、時系列予測、画像復元。FP32からの圧縮率77〜87%との報告。表3で時間が元の30〜53%になるのは符号表の設計探索。 | 推論そのものの倍率は不明。量子化で値を変える関連研究で、LLMでの高速化を示す証拠としては数えない。 |
