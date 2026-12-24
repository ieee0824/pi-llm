# 1　同じ重みをもっと短く書けるか

2026年12月24日　｜　[5分野の総覧](../2026-12-24-compression-directions.md)　｜　[今回の文献一覧](papers.csv)　｜　[前回の調査](../2026-12-24-accuracy-preserving-compression.md)　｜　[前回の80件](../2026-12-24-accuracy-preserving-compression/papers.csv)

可逆圧縮でどれだけ小さくなるかは、**どの値を既に持っているか**で大きく変わる。[Rothstein らの表8](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=8)では、Qwen2.5-0.5BのBF16配布物に対して約32.9%減、同じモデル名の量子化済みGGUFに対して約3.94%減だった。両者の圧縮の入力は別々で、後者からBF16は復元できない。

pi-llmの290 MB版では、**現在のrANSの頻度表などを全部ゼロバイトと仮定しても、減らせるのは0.122%未満**。それ以上の違いを説明するのは、どの値を一緒に符号化するか、別の列から何が予測できるか、重みや倍率の本体に何ビット必要かである。これは既存形式の内訳からの上限で、別の圧縮方法に対する下限は示さない。

## 現在の290 MBの内訳

[従来の記録](../2026-12-22-sarashina-mixed.md)と[配布形式の説明](../../ja/sarashina/README.md#290-mbにした方法)にある `iso-direct-vocab` は、BF16から−7〜7の整数とグループ別の倍率に変換した時点で値が変わる。ここでの復号対象は整数コードと倍率の元になる最大絶対値、および正規化係数。

| SFM2の項目 | バイト数 | 算出の根拠 |
|---|---:|---|
| 先頭の形式情報とテンソル索引 | 25,153 | [ヘッダ長の記録](../2026-12-22-sarashina-mixed.md)と[ヘッダの構成](../2026-12-22-sarashina-fmatrix/src/pack.go#L31-L35) |
| 各フレームの長さと倍率の共有幅 | 2,034 | [339フレーム](../../ja/sarashina/host/zero_pack.go#L172-L203) × [4＋2バイト](../2026-12-22-sarashina-mixed/src/bank.go#L222-L242) |
| 正規化のBF16値 | 125,440 | [49本、計62,720要素](../2026-12-22-sarashina-fmatrix.md#重複と疎性の結果) × 2バイト |
| 行列の整数・最大値の下位・上位の3系列 | 289,954,943 | 残額。各系列の頻度表、初期状態、無圧縮で格納した列も含む |
| **全体** | **290,107,570** | [既存集計のファイル長](../2026-12-22-sarashina-mixed/results/test/summary.csv) |

[タイル分割](../2026-12-22-sarashina-fmatrix/src/model.go#L53-L66)で各正規化ベクトルは1フレーム。従って行列は339−49＝290フレームになる。[rANSの書き込み処理](../2026-12-22-sarashina-fmatrix/src/entropy.go#L13-L60)は各系列に記号数2バイト、出現記号ごとに値1バイト＋頻度2バイト、開始状態4バイトを置く。圧縮が不利なら記号数をゼロとし、2バイトの印と元の値で持つ。頻度の合計4,096は正規化の精度であり、ディスクに各系列4,096項目を置くわけではない。

[符号を作る処理](../2026-12-22-sarashina-fmatrix/src/projection.go#L60-L85)では整数コードは1〜15の15通り。最大絶対値は符号ビットが0で、下位は最大256通り、上位は最大128通り。この[3系列を別々に符号化](../2026-12-22-sarashina-fmatrix/src/entropy.go#L94-L112)するため、頻度表・記号数・開始状態の合計は最大でも次の通り。

> 290 × ｛3 × (2 ＋ 4) ＋ 3 × (15 ＋ 256 ＋ 128)｝ ＝ 352,350 B

一つ目の3は系列数、二つ目の3は記号1種類当たりの表のバイト数。出現しない記号や無圧縮の列があればさらに少ない。符号表の共有で記号自体が長くなる効果は含めていない。ファイルから3系列それぞれの実バイト数を取り出す再測定はしていない。

### RAM上の倍率は別の数字

[既存の298 MB版の記録](../2026-12-23-sarashina-scale-bits.md)では、GPU向けに展開した265枚の倍率5,409,664個について、下位バイトを残し、上位バイトだけタイル内の最小値との差で4ビットにした。倍率の本体は10,819,328→8,114,496 B。全倍率のビット一致を確認した。これは**別の量子化設定のRAM内の倍率**についての値で、SD上のSFM2は変更していない。他の設定では同じ幅ではRAMに収まらず、一部タイルをさらに2ビット差分にした。幅と基準の情報も別途必要になる。

## 同じ低ビット重みから、何が追加で減ったか

以下の圧縮比は元のバイト数を圧縮後のバイト数で割った値。1.05倍なら削減は約4.76%。1未満なら増加する。

### 倍率が分かると整数の予測は変わる

[Rothstein ら、第5節](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=6)はGGUFのQ4_Kを調べた。256個の重み当たり、4ビット整数が128 B、部分ごとの倍率と最小値が12 B、2個のFP16値が4 Bで合計144 B、すなわち平均4.5ビット。530テンソルで整数1個のエントロピーの中央値は3.86ビットだった。

| 対象 | 手法・条件 | 報告値 |
|---|---|---:|
| Q4_Kのテンソル列 | バイトごとの頻度だけを使うモデルでの理想圧縮比 | 1.044倍 |
| 同上 | 復元済みの倍率と最小値を条件にするモデルでの理想圧縮比 | 1.076倍 |
| 同上 | 4種類の分布を使う符号器の実測。分布表277 B | 1.052倍 |
| 同上 | 64種類に増やした実測。分布表1,062 B | 1.047倍 |
| 同上 | zstd-19・辞書なし／ビット面分解後／学習辞書112,640 Bを各ファイルに含める | 1.040倍／1.043倍／0.998倍 |
| GGUFファイル一式5件 | Q6_Kやメタデータを含む。値、倍率などを5系列に分けた場合 | 1.041〜1.045倍 |

出典は[第5.1節](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=6)、[表6・7、第5.3節](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=7)、[表8](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=8)。先頭2行はそれぞれ仮定した分布モデルでの推定。論文の[表3](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=4)と第5.2節は、辞書方式が1.003倍に転じた条件を異なる要因で説明しているため、ここでは表7の同一条件内に限って比較した。

[Ingotの公開形式、Mode 3](https://raw.githubusercontent.com/dcherrera/Foundry/main/ingot/FORMAT.md)に、条件付けの具体例がある。Q4_Kでは倍率を直前の倍率に応じて符号化し、最小値は現在の倍率、整数本体はゼロ点と倍率の上位ビットによって頻度表を選ぶ。復号済みの情報だけで同じ表を選べれば、各整数に表番号を付けずに済む。一方、SFM2のゼロは常にコード8。倍率ごとにゼロ点が移動する形式とは条件が異なる。

### 符号器を替える効果と、符号化前に値を変える効果

- [Mao ら、表III](https://arxiv.org/pdf/2403.01384#page=4)のOPT-13Bでは、SmoothQuant後のモデルはzstd、FSE、ハフマンでいずれも1.66倍。LLM.int8()後はいずれも1.18倍。丸めた後の値の分布によって、同じ符号器でも結果が違う。
- [Wang ら、表1](https://arxiv.org/pdf/2502.15443#page=3)の予備比較では、OPT-1.3Bの重みの圧縮比を1.54倍から2.46倍に伸ばした尺度変更で、W8A8の表中の正解率は0.57から0.32へ下がった。論文後半の提案方式とは別条件。符号化の前に値を動かすと、後段が可逆でも元の性能を保証できない。
- [DeepCABAC、図7](https://arxiv.org/pdf/1907.11900#page=8)・[Fraunhoferの実装](https://github.com/fraunhoferhhi/nncodec)は、ゼロか、正負、絶対値の閾値、残りの桁に分け、判定ごとの確率を適応的に更新する。可逆なのは整数化後の符号化。この分解だけで既に15種類の頻度を持つSFM2より短くなる保証はない。判定の履歴を使う場合は、途中から読む際に確率モデルも必要になる。

## BF16で、独立な頻度表を超える手掛かりはどこにあったか

1個前の重みや別の行列など、先に復元した情報を使う場合は、予測が改善した分から参照先・係数・表・区切りの費用を引いた量だけが残る。

| 研究 | 論文の比較 | 読み取れる範囲 |
|---|---|---|
| [Rothstein ら、第6節](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=8) | Qwen2.5の0.5Bと1.5Bから隣接層の同じ役割の行列250組。相関係数の中央値は＋0.0004 | 直前の層に定数を掛けて定数を足す単純な予測は弱い。復号器を組んだ結果ではない |
| [Herrera、技術報告、第5節・表2](https://teamide.dev/research/papers/ingot.pdf#page=5) | Qwen2.5-32B-Instruct全体で、単独の表による見積もり10.5735ビットから、先行テンソルや行の最大8個を参照する方式で10.3820ビットへ | 差は1重み当たり0.1915ビット。比較元は符号器内のサイズ集計。参照を使う版は17ファイルすべてが元のファイルと一致したと報告 |
| [Brevis、表1・第4.4節](https://arxiv.org/pdf/2608.02162#page=7) | Llama-3.1-8Bの16.061 GBがZipNN 10.66 GB、Brevis 10.58 GB。可逆変換の組み合わせを探索 | 先頭4.98 GBの分割ファイルで探索量を1から256に増やすと追加5.48 MB減、探索時間は9.04秒から1,399.89秒。全体の速度ではない |
| [LCT、表2・3](https://arxiv.org/pdf/2610.22179#page=6) | Nemotron-H-8BのMLPで、指数の格納幅が正規分布用の表では4.1793ビット、ラプラス分布用の表では3.4025ビット | 符号・仮数の8ビットは別。学習用に確保した容量であり、推論用ファイルの平均幅ではない |

[Ingotの表2](https://teamide.dev/research/papers/ingot.pdf#page=6)と[制約](https://teamide.dev/research/papers/ingot.pdf#page=13)では、Qwen3.8-27Bにおける1テンソル1分布の理想値10.4924を、別の値で条件付けることで10.4305ビットまで下回った。単独の頻度表に課した仮定を外したためで、情報理論の限界と矛盾しない。一方、以前の層を参照する条件では復号済みの17層を保持し、同じ行列内の前の行への参照もある。これは[元の配布ファイルを復元する方式](https://raw.githubusercontent.com/dcherrera/Foundry/main/ingot/README.md)。1行だけを安く読めるという結果にはならない。

## 本体以外に何バイト必要になるか

### ビット位置の共通性、差分、例外

- [IBP、第4節](https://arxiv.org/pdf/2605.30728#page=7)は、多くの値で同じビット位置とその値をマスクで持ち、塊ごとに一致する場合だけ該当ビットを除く。一致の有無を1ビットで記録する。[表1・2](https://arxiv.org/pdf/2605.30728#page=5)のBF16のLLM重みでは平均26.71%の容量削減、A100への転送速度比1.32倍。CPUからGPUへの転送と復号の比較で、生成速度への換算はできない。
- [EBPCの図解](https://arxiv.org/pdf/1908.11645#page=3)は、ゼロの位置を分け、非ゼロ値の隣接差分を同じビット位置ごとに並べ、隣のビット面との排他的論理和を取る。主対象は画像モデルの中間特徴。量子化重みの隣同士で同じ規則性があるかは別の問題。[Sarashinaの過去の比較](../2026-12-22-sarashina-fmatrix.md#保存できた重みの長さ)では、Q4Pair32の親行参照・補正によるゼロマスク方式からの追加削減は112,365 B（0.0253%）にとどまった。これはrANS適用前の比較。
- [IsoMoE、図4](https://arxiv.org/pdf/2611.27604#page=4)ではBF16の下位8ビットを保持し、符号と上位指数の差分を4ビットにする。差分に収まらない値を含む64要素分の上位バイトは別表に保存し、1重み当たり平均約12.1ビット。外れ値1個が区間全体の追加保存を生む。
- [MINE、5ページ](https://arxiv.org/pdf/2611.09424#page=5)では例外位置を本体でゼロとして扱い、別の列に値16、列番号11、行末1、処理間隔4の計32ビットを置く。例外が1%ならこの列だけで平均0.32ビットを要するという換算になる。1%は説明用の仮定。[実験の出力層](https://arxiv.org/pdf/2611.09424#page=7)は数値をBF16に保った上で、可逆圧縮も適用している。

### 途中から読めるようにする費用

| 読み方 | どこに費用が出るか |
|---|---|
| 圧縮した列の途中から再開 | [Recoil](https://arxiv.org/pdf/2306.12141#page=2)は復号状態と位置を索引に持つ。[pi-llmの埋め込み索引](../../ja/sarashina/src/embed_index.rs#L1-L16)も各16行ごとに3系列分の位置と状態を持つ。[生成箇所](../../ja/sarashina/host/zero_pack.go#L162-L182)と[索引サイズの定義](../../ja/sarashina/src/sfm.rs#L64-L71)から、各4,096行×25枚で索引の数値部分は25 × 3 × (4＋256 × 8) ＝ 153,900 B。これは当該機能を使う場合の別索引で、SFM2のサイズには入らない |
| 複数状態を交互に進める | [Giesen](https://arxiv.org/pdf/1402.3392#page=7)の並列性は、確率モデルが一定または独立に更新されることを前提とする。[Piの既存記録](../2026-12-22-sarashina-rans.md#4-まとめ)では、同じ列を二つの状態で読む方式は全体で遅くなった |
| 共有の表からタイル単位で復号 | [Tan ら、式3](https://arxiv.org/pdf/2606.15789#page=12)は層で復号表を共有し、各タイルに開始位置4 B。12ビットの表は4,096 × 4 B。論文のA100、32×128要素のタイルでFP16元サイズに対し0.052〜0.108%。SFM2のファイル内の疎な頻度表と、実行用に展開した復号表で分母が異なる |
| GPUがまとめて読めるように長さを揃える | [Granat ら、第III節](https://cris.tuni.fi/ws/portalfiles/portal/182026086/Reducing_Memory_Requirements_of_LLM_Inference_Through_Online_rANS_Decompression.pdf#page=3)はタイル内最長の列に合わせてゼロ埋め。[表I](https://cris.tuni.fi/ws/portalfiles/portal/182026086/Reducing_Memory_Requirements_of_LLM_Inference_Through_Online_rANS_Decompression.pdf#page=5)のQwen3-0.6Bで密なrANS 1.45倍からゼロ埋め後は1.28倍へ。メモリ配置だけで差が生じた |
| 読み込み時にまとめて復元 | [Poppins、8ページ](https://arxiv.org/pdf/2612.15109#page=8)は32 MiBごとにBF16を二分し、指数16 MiBを256個の64 KiBに分割。各部分の開始位置と長さをヘッダに置き、指数以外はそのまま保持。[DietGPU](https://github.com/facebookresearch/dietgpu)の浮動小数点用rANSを利用。GPUに復元した後の重みは元の幅に戻る |

[Granat らの表II・図6](https://cris.tuni.fi/ws/portalfiles/portal/182026086/Reducing_Memory_Requirements_of_LLM_Inference_Through_Online_rANS_Decompression.pdf#page=6)では、Qwen3-32BをA6000で動かし、VRAMを制限して一部の重みをCPUから転送した。1トークンだけの生成を除くとTriton基準で平均2.5〜4.4%高速化した一方、復号処理が増え、1トークン当たりの消費エネルギーは増加した。0.6Bの圧縮比ともPi Zero Wの生成速度とも別の比較である。

### 圧縮と演算で保証が異なる二つの例

[IsoMoEの表I](https://arxiv.org/pdf/2611.27604#page=5)でQwen3-30B-A3B-Thinking-2507の数学160問を貪欲生成し、GPUに置く専門家の枠を20から41に変えた。高速モードは出力全体の一致が1/160件で、最終解答は8.8%変わった。計算を揃えたモードでは160/160件が一致。保存した重みが同じでも計算経路で違いが出る例で、量子化が起こした差とは区別できる。

[WACTの表3・10](https://www.mdpi.com/2079-9292/15/17/3811)では、画像分類5モデルで重み読み出し1回と活性320回を含む転送量が44.48%減り、INT8復号は不一致ゼロだった。元転送量の99.69%は活性であり、重みを毎回読む条件への換算では34.69%減となる。さらに別の分類評価ではFP32が72.148%、INT8が71.392%。転送時の可逆性は、量子化前からの無劣化や重み単体の削減率を保証しない。

## 参照した研究

17件のうち前回からの追加15件、既出2件。「追加」は[前回の80件](../2026-12-24-accuracy-preserving-compression/papers.csv)にない文献を示す。Recoil等、別のプロジェクト記録ですでに参照したものもある。会議論文、プレプリント、著者の技術報告を含む。本文の数値は著者の報告と既存記録、明示した算術換算のみ。

| 文献（原題を一次資料にリンク） | 前回80件との関係 | 確認箇所 |
|---|---|---|
| [Practical Limits of Lossless Compression for bf16 Transformer LLM Weights, with Companion Measurements on Q4_K Tensors in GGUF Q4_K_M Files](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf) | 追加 | 表1・3・6〜9、第5〜6節 |
| [On the Compressibility of Quantized Large Language Models](https://arxiv.org/abs/2403.01384) | 追加 | 表III・IV |
| [When Compression Meets Model Compression: Memory-Efficient Double Compression for Large Language Models](https://arxiv.org/abs/2502.15443) | 追加 | 表1とその直後の尺度変更の説明 |
| [DeepCABAC: A Universal Compression Algorithm for Deep Neural Networks](https://arxiv.org/abs/1907.11900) | 追加 | 図7、NNCodecの公開資料 |
| [What Is Left in Trained LLM Weights?](https://teamide.dev/research/papers/ingot.pdf) | 追加 | 技術報告、第5節、表2、13ページ、Ingot公開形式 |
| [Lossless Tensor Compression as Program Synthesis](https://arxiv.org/abs/2608.02162) | 追加 | 第4.1〜4.4節、表1 |
| [LCT: Losslessly Compressed Tensors with GPU friendly execution for Training](https://arxiv.org/abs/2610.22179) | 追加 | 表2・3 |
| [Reducing the GPU Memory Bottleneck with Lossless Compression for ML – Extended](https://arxiv.org/abs/2605.30728) | 追加 | 表1・2、第4節 |
| [EBPC: Extended Bit-Plane Compression for Deep Neural Network Inference and Training Accelerators](https://arxiv.org/abs/1908.11645) | 追加 | 図1、4ページ |
| [IsoMoE: Placement-Invariant Hybrid CPU-GPU MoE Inference with Lossless 12-bit Experts](https://arxiv.org/abs/2611.27604) | 追加 | 図4、表I |
| [MINE: Entropy-coded Memory-efficient Inference for Large Language Models](https://arxiv.org/abs/2611.09424) | 既出 | 5ページの例外処理、7ページの出力表 |
| [Recoil: Parallel rANS Decoding with Decoder-Adaptive Scalability](https://arxiv.org/abs/2306.12141) | 追加 | 1〜2ページの状態保存と区切りの結合 |
| [Interleaved entropy coders](https://arxiv.org/abs/1402.3392) | 追加 | 7ページの独立な確率モデルの条件 |
| [Approaching Shannon Bound with Lossless LLM Weight Compression](https://arxiv.org/abs/2606.15789) | 既出 | 11〜12ページ、式3 |
| [Reducing Memory Requirements of LLM Inference Through Online rANS Decompression](https://cris.tuni.fi/ws/portalfiles/portal/182026086/Reducing_Memory_Requirements_of_LLM_Inference_Through_Online_rANS_Decompression.pdf) | 追加 | 第III節、表I・II、図6 |
| [Poppins: Why Move So Many Bytes? Accelerating Serverless LLM Cold Starts with Lossless Compression](https://arxiv.org/abs/2612.15109) | 追加 | 図4、8ページの区切りとヘッダ、DietGPUの公開資料 |
| [WACT: Lossless Compression of INT8 Weights and Activations to Reduce Data Traffic in Edge NPU Memory Hierarchies](https://www.mdpi.com/2079-9292/15/17/3811) | 追加 | 抄録、表3・10とその解説 |
