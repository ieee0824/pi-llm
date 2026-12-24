# 01　低ビット重みでの積和を速くするには

2026-12-24 JST。Sarashina2.2 0.5B を初代 Pi Zero W で動かす場合に、論文のどの工夫を移せるかを調べた。対象は低ビット演算・量子化の30本と、別世代の Raspberry Pi での対照1本。後者は[05章](05-edge-systems.md)の表にもあるため、索引ではそちらにまとめた。年は原則として arXiv 初版。会議版や同じ研究のコードは別件に数えていない。論文の測定値とリポジトリに残る既存の観測を区別した。今回はビルド、推論、新規計測を行っていない。

## 先に検討すること

1. **4ビット符号をそのまま使い、グループごとの入力の和を共有する。** Jacob ほかのゼロ点補正を応用すると、各重みから8を引く処理を内積の外へ移せる。ARMの整数版では等価性を調べやすい。実機の主経路はQPUの浮動小数点版なので、相殺による誤差を先に見積もる必要がある。
2. **命令列とメモリ配置を一緒に見る。** TinyChat、MARLIN、BitLLM は、低ビット符号から積和に至るまでの変換と待ちを分解している。現在の実装にも先読み、4つの部分和、積と加算の同時発行がある。新しい比較候補は係数ごとの命令を減らす方法と、入力の件数別に重みを共有する範囲の見直し。
3. **重みの再生成を伴う案は別に扱う。** 同じ4ビットのままの再量子化は、単独では読出量を減らさない。2〜3ビットの表引き、外れ値の別経路、三値化には精度・索引・復元費用の比較が要る。とくにT-MACのRaspberry Pi 5の結果はCPU命令セットが違う。

### 時間をどこまで動かせるか

[基準Yの記録](../2026-12-24-sarashina-y-bottleneck.md) と [実機の集計](../2026-12-24-sarashina-y-bottleneck/board.txt) に従った。実機1台、CRC32 `c626818d`、K8V7。質問への出力2〜6個目の同一ID列を比較した平均値。初回応答は含まない。

| 入力と履歴 | 1トークン全体 | CPUの注意計算 | CPUと重ならないGPU待ち | 仮に待ちだけ半減した場合の全体速度比 |
|---|---:|---:|---:|---:|
| 7入力、履歴8〜12 | 381.724 ms | 42.330 ms | 233.742 ms | 1.44倍 |
| 2,041入力のうち2,035位置再利用、履歴2,042〜2,046 | 4,030.173 ms | 3,690.471 ms | 233.830 ms | 1.03倍 |

右端は総時間を「総時間 − GPU待ちの半分」で割った感度分析。GPUの実行全体にはCPUと並行する時間がある。GPUを2倍速くすれば右端の比になるという予測はできない。[その後のK8V7高速化](../2026-12-24-sarashina-k8v7-fast.md)とは測定条件を分けた。

- [QPU命令と重みの集計](../2026-12-24-sarashina-y-bottleneck/qpu.txt)によると1位置生成の265フレームで661,913,600積和。うちFFNのgate・up・downが412,876,800（62.4%）、出力層が131,072,000（19.8%）、Q/K/V/Oが117,964,800（17.8%）。重み符号330,956,800 Bとスケール15,863,808 Bの合計346,820,608 Bは論理読出量。起動時の[重みの展開](../2026-12-23-sarashina-unpack.md)に関する290,107,570 Bの配布物と371,615,936 BのRAM上の配置、生成時の実DRAM転送量はそれぞれ別の量。
- [1位置用の指定](../../ja/sarashina/gemv4look.qasm)と[内側のコード](../../ja/sarashina/gemv4.qasm#L119-L215)では、16レーンの各32ビット語から4ビットずつ8個を取り出し、`sub`、`itof`、`fmul`、前の積の`fadd`へ渡す。32係数×16レーンのループは126命令で、減算と整数から浮動小数点への変換が各32命令。V3D 300 MHz、1ベクトル命令4クロック、待ちなしで最長ワーカーの発行に要する計算値は197.22 ms。このうち減算と変換が計96.19 ms相当。両者を除去できる保証はなく、実測の起動から完了までの259.23〜264.98 msに加算する量でもない。
- [対象機](../../README.md#L98)はベアメタルのARM1176JZF-S（ARMv6、NEON・DOTPROD・I8MMなし）とVideoCore IV。[QPU仕様](https://docs.broadcom.com/doc/12358545#page=30)に従うと、整数用バイト展開と浮動小数点演算の組合せには制約がある。現行コードにも混在で解釈が変わる旨の注記がある。CUDA、Tensor Core、AArch64向けコード、Androidのランタイムを[ARMv6向けの構成](../../ja/sarashina/Makefile)に直接加えることはできない。QEMUでのCPU照合からQPUの時間も判断できない。

## 原論文の比較

Wは重み、Aは活性化、KVは履歴、数字はビット数。GEMVは行列とベクトルの積、GEMMは行列同士の積。1位置生成では同じ重みを多人数や多数の入力位置で共有できない。以下ではカーネル単体、入力処理（prefill）、1位置ずつの生成（decode）、サーバー全体の処理数を分けて読む。PPLは低い方がよく、同じ評価データとモデルの中で比較する。

### A　符号の展開、演算との重ね合わせ、メモリ配置

| 年・著者・原論文 | 得られる工夫と報告条件 | 適用条件と反例 |
|---|---|---|
| 01　2017 Jacob ほか [Quantization and Training of Neural Networks for Efficient Integer-Arithmetic-Only Inference](https://arxiv.org/pdf/1712.05877#page=3) [実装](https://github.com/google/gemmlowp) | §2.3でゼロ点を含む積和を展開し、行・列ごとの和を再利用。整数積の内側で両辺から定数を引く費用を減らす。 | 原典の評価はMobileNet等。式は現行の定数8にも使える。整数専用推論全体に移るには活性化量子化と訓練も関係する。 |
| 02　2023 Lin ほか [AWQ — Activation-aware Weight Quantization for LLM Compression and Acceleration](https://arxiv.org/html/2306.00978v6) [実装](https://github.com/mit-han-lab/llm-awq) | TinyChatの図4。128ビットNEONに合わせ32個を0,16,1,17,…の順に詰め、3命令でバイトに展開。著者の配置による高速化は最大1.2倍。 | 参照できるのは展開順の考え方。AWQ本体は校正データで重要チャネルを求めてスケールと重みを変更する。現行QPUにも並べ替えがある。 |
| 03　2024 Frantar ほか [MARLIN — Mixed-Precision Auto-Regressive Parallel Inference on Large Language Models](https://arxiv.org/pdf/2408.11743) [実装](https://github.com/IST-DASLab/marlin/blob/master/marlin/marlin_cuda_kernel.cu#L103-L148) | §3以降。W4A16の重みを事前に並べ替え、非同期コピー、ビット演算を使う復元、Tensor Core積を異なるタイルで進める。 | Ampere世代向け。FP16の数表現を利用する技巧をFP32のQPUへ直訳できない。既存の先読みと重なる。 |
| 04　2024 Guo ほか [Fast Matrix Multiplications for Lookup Table-Quantized LLMs（FLUTE）](https://arxiv.org/pdf/2407.10960#page=9) [実装](https://github.com/HanGuo97/flute) | 複数の重みコードをまとめて表引きし、配置を事前変換する。表1、Llama 3 8B、A100 1枚。FP16は90.2、学習した非一様量子化の4ビット・群128は121.6、3ビット・群128は133.5トークン/秒。 | 同じ順にC4 PPLは8.9、9.5、11.7。表が返す値は重みで、入力の部分和を引く方式とは必要な記憶領域が異なる。 |
| 05　2024 Lin ほか [QServe — W4A8KV4 Quantization and System Co-design for Efficient LLM Serving](https://arxiv.org/pdf/2405.04532#page=13) [実装](https://github.com/mit-han-lab/omniserve) | 4→8ビットの段階的復元とタイル配置を組み合わせる。表4のA100、Llama 3 8BでTRT-LLMのFP16、W4A16、W8A8が各2,503、2,370、2,396、QServeが3,005トークン/秒。 | 最大スループットで最良の対照比1.20倍。KV・バッチ容量も変わる。W4A16だけではFP16に負けている。 |
| 06　2024 Zhang ほか [QQQ — Quality Quattuor-Bit Quantization for Large Language Models](https://arxiv.org/pdf/2406.09904) [実装](https://github.com/HandH1998/QQQ) | 活性化の外れ値を平滑化し、近似ヘッセ行列で重み誤差を補償。群単位とチャネル単位でW4A8の復元経路を分ける。 | 高速なINT8積が必要。現行の固定小数点入力を8ビット化すると精度も変わり、復元命令だけの比較から外れる。 |
| 07　2023 Zhao ほか [Atom — Low-bit Quantization for Efficient and Accurate LLM Serving](https://arxiv.org/pdf/2310.19102) [実装](https://github.com/efeslab/Atom) | W4A4主体で高精度を残す外れ値チャネルをまとめ、細粒度量子化と演算を融合する。 | 高並列サービング向け。KVの縮小も含む。極少数の高精度列でも別の起動や散在読出しが増えれば1位置生成は遅くなり得る。 |
| 08　2026 Zheng ほか [BitLLM — Efficient Low-Bit, Conversion-Hiding LLM Decoding on Mobile GPUs](https://arxiv.org/pdf/2611.00547#page=10) | §5.3図13。主機はOnePlus 12のAdreno 750。入力512・出力512、Llama 3.2 1BのW4A8で配置変更1.37倍、続くパッキング1.10倍、型変換を重ねてさらに1.20倍。 | 各値は著者の最適化を順に有効にしたときの直前段階比。KVの配置も含む。モバイルGPUの整数積命令とVC4の命令は異なる。 |

### B　入力の部分和を引く表と、エッジCPU向けの配置

| 年・著者・原論文 | 得られる工夫と報告条件 | 適用条件と反例 |
|---|---|---|
| 09　2022 Park ほか [LUT-GEMM — Quantized Matrix Multiplication based on LUTs for Efficient Inference in Large-Scale Generative Language Models](https://arxiv.org/pdf/2206.09557#page=9) [実装](https://github.com/naver-aics/lut-gemm) | 重みを二値成分の線形結合に分け、入力の符号付き部分和を共有する。表4でA100 80 GB 1枚、OPT-175B、行単位3ビットの全体遅延はOPTQの106.5から51.6 ms/トークン。 | 同じ1枚の4ビットはメモリ不足。表の生成・格納・参照を償却できるだけの出力行が必要。Piで同じ大きさの共有メモリを仮定できない。 |
| 10　2024 Wei ほか [T-MAC — CPU Renaissance via Table Lookup for Low-Bit LLM Deployment on Edge](https://arxiv.org/pdf/2407.00088#page=11) [実装](https://github.com/microsoft/T-MAC) | 重みのビット面ごとに入力の部分和を引き、対称性と整数化で表を縮める。図8のPi 5、Cortex-A76の1スレッド、llama.cpp比の生成全体でLlama 2 7BのW4が2.8倍、W2が6.7倍、BitNet 3Bの2ビット格納が5.8倍。 | 多スレッド時は帯域や他の演算で比が縮む。ARM1176にはベクトル表引きがない。ビット面への並べ替えは可逆でも、表や入力の量子化まで加えれば誤差を伴う。 |
| 11　2025 Li ほか [Vec-LUT — Vector Table Lookup for Parallel Ultra-Low-Bit LLM Inference on Edge Devices](https://arxiv.org/pdf/2512.06443#page=9) [実装](https://github.com/OpenBitSys/vlut.cpp) | 表の1参照が複数位置の値を返すように配置する。§5.3.1図10でI1とllama.cpp TQ1_0を比較。複数機種で各モデル・入力長を平均したprefillの比は単一スレッド3.1〜4.0倍、複数2.5〜3.0倍。 | 主眼は並列入力。AWS Graviton3の最適化済みQ4_0には例外がある。QPUでも1位置用経路をこの数字で評価できない。 |
| 12　2026 Tran ほか [RegLUT — Register-Blocked Lookup for Batched Ternary LLM Inference on Edge CPUs](https://arxiv.org/pdf/2612.08817#page=17) [実装](https://github.com/oadtq/reglut) | 三値重みの表引きで部分和をレジスタに長く置き、退避を抑える。表9の512位置prefill、M1 Proの4スレッド、2B4TでVec-LUT 164.3から253.1トークン/秒。 | 同表のSnapdragon 8 Elite、6スレッド、1Bでは本方式286、I8MMありQ4_0が305、なしが244。ビット幅の順に速くなるとは限らない。 |
| 13　2025 Nie ほか [ELUTQ — Optimizing Quantization Accuracy under LUT-Based Computation for Edge LLMs](https://arxiv.org/pdf/2510.19482#page=17) [実装](https://github.com/Nkniexin/ELUTQ) | 階層的な線形量子化とビット面ごとの表引きを組み合わせる。表12、Apple M2、Llama 3.1 8B、バッチ1・入力512、W2・群128。AWQもELUTQも3.9 GBで、16ビット比の全体速度は1.6倍と3.4倍。 | 同じメモリ量でも実行形式で速度差が出る例。量子化から変更が必要で、既存の4ビット符号をそのまま流せない。 |
| 14　2025 Gope ほか [Highly Optimized Kernels and Fine-Grained Codebooks for LLM Inference on Arm CPUs](https://arxiv.org/pdf/2501.00032#page=12) | 8行を交互に配置するQ4_0_8_8。§6表1、64コアGraviton3、Llama 3 8B、入力・出力各128、バッチ1。Q4_0に対しprefillは190.4→570.9、生成は46.0→46.8トークン/秒。 | 同一量子化の配置変更でも段階で差が大きい。生成バッチ1は帯域律速と報告。コードブックを導入する別の提案とは分ける。 |

### C　校正、外れ値、混合精度

| 年・著者・原論文 | 得られる工夫と報告条件 | 適用条件と反例 |
|---|---|---|
| 15　2022 Frantar ほか [GPTQ — Accurate Post-Training Quantization for Generative Pre-trained Transformers](https://arxiv.org/pdf/2210.17323#page=8) [実装](https://github.com/IST-DASLab/gptq) | 校正入力から近似した曲率情報で、順次量子化した重みの誤差を残りの重みに移す。表6、OPT-175B、バッチ1、長さ128。A100 80 GBでFP16の230 msから3ビット71 ms/トークン。 | GPU数も5枚から1枚に変わる。事後量子化には元重みと校正入力が必要。既存4ビットからの再量子化の品質は保証されない。 |
| 16　2022 Dettmers ほか [LLM.int8() — 8-bit Matrix Multiplication for Transformers at Scale](https://arxiv.org/pdf/2208.07339) [実装](https://github.com/bitsandbytes-foundation/bitsandbytes) | 行・列ごとに倍率を持たせ、活性化で極端な値を取る特徴次元を高精度の部分積に分離する。 | 大規模モデルで観測した外れ値の集中を小型日本語モデルにも仮定しない。行列の分割・合成にはコストがかかり、重み8ビットは現行より大きい。 |
| 17　2022 Xiao ほか [SmoothQuant — Accurate and Efficient Post-Training Quantization for Large Language Models](https://arxiv.org/pdf/2211.10438) [実装](https://github.com/mit-han-lab/smoothquant) | 入力チャネルの倍率と重みの逆変換を組み合わせ、活性化の極端な値を重み側で吸収してW8A8の規則的な整数積を使う。 | 校正して重みを作り直す。8ビットを速く処理できる機器が主対象。Sarashinaでは4ビット側の誤差とRAM制約を改めて検討する必要がある。 |
| 18　2023 Dettmers ほか [SpQR — A Sparse-Quantized Representation for Near-Lossless LLM Weight Compression](https://arxiv.org/pdf/2306.03078) [実装](https://github.com/Vahe1994/SpQR) | 量子化誤差の大きい個々の重みを疎な高精度成分として保存。群のスケールやゼロ点も量子化する。 | 外れ値が行や列をまたいで散っても品質を保ちやすいが、索引・間接参照・加算が増える。P4V2の連続読出しと同じ条件を保てない。 |
| 19　2023 Kim ほか [SqueezeLLM — Dense-and-Sparse Quantization](https://arxiv.org/pdf/2306.07629#page=9) [実装](https://github.com/SqueezeAILab/SqueezeLLM) | 感度を加味した非一様量子化と疎な補正。表3、A6000、LLaMA 7B、128トークン生成。FP16が3.2秒・C4 PPL 7.08、密な3.02ビットが1.5秒・7.75、0.45%を分離した3.24ビットが1.7秒・7.56。 | 補正を足すと品質は戻るが0.2秒増える。量子化後に品質が落ちる層と、その層に費やしてよい時間の両方を調べる材料。 |
| 20　2024 Ashkboos ほか [QuaRot — Outlier-Free 4-Bit Inference in Rotated LLMs](https://arxiv.org/pdf/2404.00456#page=20) [実装](https://github.com/spcl/QuaRot) | Hadamard変換などの回転で外れ値を分散し、重み・活性化・KVを4ビットにする。表16、RTX 3090、Llama 2 7B、入力2,048、1ブロックのprefillがFP16比でバッチ1は1.97倍、64は2.16倍。 | 一部の回転は実行時にも必要。1ブロックの入力処理時間から全層の1位置生成や、重み単独の効果を導けない。 |
| 21　2024 Liu ほか [SpinQuant — LLM quantization with learned rotations](https://arxiv.org/pdf/2405.16406#page=10) [実装](https://github.com/facebookresearch/SpinQuant) | 校正データで回転行列を最適化。§4.5表6、MacBook M1 Pro CPU、Llama 3 8Bの生成。W16A16で177.15、W4A8の実行時Hadamardなし58.88、あり63.90 ms/トークン。 | 後者は前者より約8.5%長い。精度改善の対価となるオンライン変換を独立に計上できる例。回転の学習と元モデル全体の再学習は区別する。 |

### D　符号の表現を変える量子化、三値の学習と実行

| 年・著者・原論文 | 得られる工夫と報告条件 | 適用条件と反例 |
|---|---|---|
| 22　2024 Egiazarian ほか [Extreme Compression of Large Language Models via Additive Quantization（AQLM）](https://arxiv.org/pdf/2401.06118#page=9) [実装](https://github.com/Vahe1994/AQLM) | 小さなベクトルを複数のコードブックから引いて足す。表5のCore i9-13900K、8コア、Llama 2 70Bのgate_projのみで、FP32の11.31 msに対し2ビット・4×8ビット構成は4.07倍速。 | PyTorchの単一GEMVとの比較。Llama 2 7Bの同じ形式は2.55倍。複数の表をキャッシュに収められるか、コードブック最適化の費用を許容できるかが条件。 |
| 23　2024 Tseng ほか [QuIP# — Even Better LLM Quantization with Hadamard Incoherence and Lattice Codebooks](https://arxiv.org/pdf/2402.04396#page=9) [実装](https://github.com/Cornell-RelaxML/quip-sharp) | Hadamard変換と8次元格子のコードブックを使う。表6、RTX 4090、Hugging FaceのLlama 2 7BでFP16が33.1、AQLM 2ビットが20.6、QuIP# 2ビットが106.3トークン/秒。 | 著者はAQLMの表がL1に入らないことを指摘。直前のAQLM単体結果と測定範囲・機種・実装が違う。格子復元と回転の実装が必要。 |
| 24　2024 Tseng ほか [QTIP — Quantization with Trellises and Incoherence Processing](https://arxiv.org/pdf/2406.11235) [実装](https://github.com/Cornell-RelaxML/qtip) | 同じビット列の重複する窓で状態を表すトレリス量子化。コード語を表引きする方法から計算で復元する方法まで用意する。 | 記憶量と復元命令数の交換。フレーム単位のランダムアクセスには状態境界が必要で、重み変換と新しい復号処理が要る。 |
| 25　2026 Kim ほか [MixFold — Sub-4-Bit Mixed-Precision LLM Inference via Output-Channel Grouping on Mobile NPUs](https://arxiv.org/pdf/2611.26976#page=7) | Snapdragon 8 Elite Gen 5のHexagon v81で出力32チャネルを単位に精度を選ぶ。Qwen3系列、INT16入力・FP16のKV、128トークン生成で同程度の重みビット数のllama-cpp Hexagon比1.16〜1.41倍。 | 2・3ビットを広げずに処理できるNPUに依存。精度評価にはGPU上の模擬量子化も使用。VC4向けには同一タイルで精度をそろえる原則を参照。 |
| 26　2023 Wang ほか [BitNet — Scaling 1-bit Transformers for Large Language Models](https://arxiv.org/pdf/2310.11453) | BitLinearで重みを二値化したまま学習し、推論を加減算中心にする。 | 既存モデルの4ビットを1ビットへ丸める方法とは異なる。二値化を前提とした事前学習と対応する実行系が必要。 |
| 27　2024 Ma ほか [The Era of 1-bit LLMs — All Large Language Models are in 1.58 Bits](https://arxiv.org/pdf/2402.17764#page=3) | 重みを−1・0・1にしたBitNet b1.58。§3表1、RedPajamaで各1,000億トークン事前学習、FasterTransformerにLadderの2ビットカーネルを統合。3Bで比較用FP16 LLaMAの5.07に対し1.87 ms/出力トークン。 | 700Mでは1.18→0.96 msにとどまりPPLも12.33→12.87。1.58は3通りの情報量を表し、一般のメモリ配置での格納ビット数は別に決まる。 |
| 28　2025 Wang ほか [Bitnet.cpp — Efficient Edge Inference for Ternary LLMs](https://arxiv.org/pdf/2502.11880) [実装](https://github.com/microsoft/BitNet) | 三値の並びをまとめて引くTL1・TL2と、2ビット＋スケールのI2_Sを構成する。図6でタイル分割と末尾処理を比較できる。 | 無損失の対象は三値化済みモデル。通常の4ビット重みを三値にする段階を省略できない。CPU用SIMDやビルド時のカーネル選択も移植上の条件。 |
| 29　2025 Ma ほか [BitNet b1.58 2B4T Technical Report](https://arxiv.org/pdf/2504.12285#page=6) [公開モデル](https://huggingface.co/microsoft/bitnet-b1.58-2B-4T) | 4兆トークンで学習した2Bモデル。表1・付録末尾のCPU条件でCore i7-13800H、8スレッド、128トークンの平均29 ms/トークン。 | メモリ0.4 GBは埋め込みを除く。比較モデルとランタイムも違う。PiのRAMにKV、埋め込み、作業領域まで同居できる根拠にはならない。 |
| 30　2025 Oh ほか [T-SAR — A Full-Stack Co-design for CPU-Only Ternary LLM Inference via In-Place SIMD ALU Reorganization](https://arxiv.org/pdf/2511.13676) | 三値を二値成分に分け、SIMDレジスタ内で表を動的に生成して引く。表IIに回路合成条件がある。 | 命令と回路の拡張を含む。市販CPU上のソフトウェア変更だけで論文の速度が出ると解釈しない。 |

### E　同じRaspberry Piシリーズでハードウェアが異なる対照

- 31　2026 Hadjiyianni ほか [Toward a Small ML Runtime Stack for Raspberry Pi 5 QPUs](https://arxiv.org/pdf/2606.09905)。表1のPi 5、VideoCore VII、行列の一辺1,024でINT32 GEMMが10.73 GOPS、INT16入力・INT32累算が21.67 GOPS。一辺768では両者が20.49 GOPS。表2で初期設定を再利用する場合と演算だけの時間を分けている。QPUの世代、アセンブラ、行列形状が異なる。4ビットのLLMを初代Zeroで動かした測定には該当しない。

## Sarashinaで残る具体的な候補

### 入力和の共有で内側の減算を減らす

現在の4ビット符号を `cᵢⱼ ∈ [0,15]`、出力行を `i`、グループを `g`、倍率を `sᵢg`、共通入力を `xⱼ` とすると、01の式を次の形で使える。

```text
u_g  = 8 × Σ(j∈g) x_j
y_ig = s_ig × Σ(j∈g) (c_ij − 8) x_j
     = s_ig × (Σ(j∈g) c_ij x_j − u_g)
```

- **共有できる範囲**は同じ入力位置で同じ列区間を参照する複数の出力行。倍率は行ごとに異なってもよい。グループ境界が違うフレームや末尾の短い区間では、区間に合わせた和が必要。[CPU側](../../ja/sarashina/src/matmul.rs#L185-L232)にはdown_projの2タイル間で群幅が違う場合の注記もある。入力の変化に応じた再計算が必要なので起動時だけで済む補正ではない。
- **ARMの参照経路**では[fixed_rowとdot](../../ja/sarashina/src/matmul.rs#L33-L57)が固定小数点入力と64ビットの積和を使う。幅4,096以下、入力の絶対値が2の29乗未満なら、補正前の積の和の絶対値は `4096 × 15 × 2^29 < 2^45`。入力和と補正も64ビットで扱い、浮動小数点に変換する前に減算すれば整数式の等価性を保てる。実装時はアセンブリの `sara_dot8` と参照関数の経路を区別する。
- **実機のQPU経路**では補正前の積和と入力和が近いと相殺が起きる。特に符号8の成分は従来なら積が厳密に0でも、別々に和をとってから引くと誤差が残り得る。入力和の準備、uniformの追加、レジスタ不足、バイト展開と変換の制約がある。減算だけを移しても `itof` まで消えるわけではない。近い上位候補の順位、各層の差、起動から終了までの時間とCPU側の待ちを別に見る必要がある。

### QPUだけでバイト展開と変換をまとめる余地

03・08のように、変換をどの命令に含められるかを先に考える。別案として、[VideoCore IV仕様の表6](https://urpylka.com/posts/post-17/assets/bcm2835-videocoreiv_datasheet.pdf#page=30)では、レジスタAから8ビットを取り出すとき、浮動小数点命令なら0から1の色情報に、整数命令なら符号なし整数に展開する。この違いを利用し、マスク後の符号を浮動小数点の減算に直接渡せるかが検討点になる。

浮動小数点展開を仮に `c / 255` と置くと、実数の式では `(c / 255 − 8 / 255) × (255 × x) = (c − 8) × x`。入力側を一度変換して共有でき、重みごとの明示的な整数→浮動小数点変換を省ける可能性がある。入力和の補正案とは独立に扱う。実際の展開値・丸め、定数と入力に使う読出しポート、4本の部分和を維持できるかは未確認。既存の[命令シミュレーターのバイト取出し](../2026-12-23-sarashina-q4-gpu/qpu/kernel_test.go#L229-L236)は整数としてマスクしており、この浮動小数点経路の根拠に使えない。提示した式だけでビット一致や高速化は主張できない。

### 既存記録との重複と保留条件

| 既に試した内容 | 既存の実測・記録 | 文献から残る問い |
|---|---|---|
| [Q4の配置](../2026-12-23-sarashina-q4-gpu.md)、[同時発行](../2026-12-23-sarashina-dual.md) | MARLINを参照済み。旧J→Kの続きは3.95%短縮。事前の5%には届かなかった。 | 4ビットのまま係数ごとの変換を減らし、既存の部分和の順序を保てるか。 |
| [命令順](../2026-12-23-sarashina-qpu-schedule.md)、[先読み](../2026-12-23-sarashina-tmu.md) | 分岐の空きを埋めるBが0.87%、TMU読出しも重ねるCが1.33%短縮で保留。別のU→Wの先読みは2.21%短縮。 | 命令数が減ってもCPU側の準備とメモリ競合で全体の短縮が小さくなる。新しい復元経路で先読みの余地が残るか。 |
| [並列度](../2026-12-23-sarashina-workers.md)、[複数位置の処理](../2026-12-23-sarashina-prefill-tail.md) | ワーカーを変えた旧P→Sは続き17.43%短縮。2・4位置の共有と4位置用の処理に切り替える閾値も既に評価済み。 | 基準を現行とそろえ、入力件数とタイル末尾別に追加の表の準備費を回収できるか。 |
| [倍率表](../2026-12-23-sarashina-scales.md)、[倍率の読出し](../2026-12-23-sarashina-scale-load.md) | T-MACを参照済み。既存の256 KiBの倍率表と、入力ごとに作る符号付き部分和の表では寿命も費用も違う。 | 表を作る時間と索引・読出しを含め、現在の重み展開より安くなるか。 |

上記はベースラインと測定時期が異なるため合算できない。重みの値を変えない案は既存の監査と出力照合を利用できる。量子化やモデル自体を変える場合には、再配置と重み変更の影響を分け、使っていない日本語入力での品質、実効ビット数、起動後のRAMと一時領域、1位置生成と入力処理の両方を確認するまで採用判断を保留する。
