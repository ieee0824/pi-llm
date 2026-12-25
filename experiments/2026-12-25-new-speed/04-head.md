# 04　巨大語彙の出力層で上位2件を安く求める

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [従来の出力層調査](../2026-12-24-llm-speed-literature/06-output-head.md)

2026-12-25 JST。2026-12-24 UTC までの一次資料を対象にした追加調査。[前回の出力層調査](../2026-12-24-llm-speed-literature/06-output-head.md)、[競プロの調査](../2026-12-24-competitive-llm-sources.md)、[Qwen の既存記録](../2026-12-25-qwen-10tps.md)を含む既存の実験記録と書誌から、既出の題名・識別子・別版を除いた。以下の数字は論文の報告値、既存の開発ログ、または形状からの算術。新たな実験は行っていない。

**この用途で重要なのは、候補に入らなかった語が2位を超えないと分かるかどうか。** 未読行の上界を使う検索には、計算を省いても判定を守れる条件がある。一方、LLM の報告で大きな速度差が出ているのは、候補漏れを許した設定や、候補を本体で検証できる別構成が多い。今回の文献に、Pi Zero W の QW41 C で最尤・次点の ID と両方のスコアのビットを保ち、単一要求の生成を高速化した実証はない。

## 条件の読替え

- [Qwen の形状](../../ja/sarashina/src/qwen/net.rs#L8-L12)は 151,936 行 × 896、[有効語彙](../2026-12-25-qwen-10tps.md#L51)は 151,665。4ビットの符号部分だけで 68,067,328 B。倍率、パディングの取扱い、入力埋め込みとの共有も効く。[Sarashina](../../ja/sarashina/src/lib.rs#L14-L17)は 102,400 行 × 1,280。Qwen の容量例はそのまま当てはまらない。
- [Qwen の比較器](../../ja/sarashina/src/qwen/net.rs#L273-L312)は同点なら小さい ID が先で、ゼロの両符号は順位上同じ。現在の確定済み2位を t₂ とし、未確定の行が取り得る最大スコア U が **U < t₂** ならその行を除外できる。等号では ID も効く。1位で打ち切ると次点が落ち得る。これは greedy の条件で、全語彙の分布を用いるサンプリングは対象外。
- [出力の処理](../../ja/sarashina/src/qwen/accel.rs#L560-L620)では、行列の積を出す QPU と直前分の上位2件を調べる CPU が重なる。全スコアができてからの上位抽出だけを高速化しても、重みの読出しと積和は残る。

## 代表例1　上位候補の外側を、残差からどこまで保証できるか

[EAHR §2.3.1、付録 A.1](https://arxiv.org/pdf/2608.07152#page=4)の密ベクトル検索 PVS は、行と問合せをそれぞれ Int8 にし、近似内積に両方の残差から出した幅を加える。全行の上界を見て、順位の確定に必要な元ベクトルを順に読む。浮動小数点の丸めを別項で見積もり、区間の端を外向きに丸める。小さい2コーパスでは全走査の方が速く、元ベクトルの評価数を減らすだけでは足りなかった。Qwen 全行の Int8 複製は 136,134,656 B。元の4ビット符号の2倍で、既存の量子化形式との関係が論文と逆になる。

[One-Sided Residual Certificates §3.6、式7](https://www.mdpi.com/2078-2489/17/11/1054)は、問合せ x を丸めず、行 wᵢ を近似値 vᵢ と残差 eᵢ に分けるとき、符号ごとのノルムを使う。正負の大きさを x⁺ = max(x, 0)、x⁻ = max(−x, 0) と書く。1ブロックの実数上界は次の形になる。

> Uᵢ = xᵀvᵢ + ‖x⁺‖₂ ‖eᵢ⁺‖₂ + ‖x⁻‖₂ ‖eᵢ⁻‖₂

同符号だけがスコアを押し上げるため、残差全体を1個のノルムにする場合と同等か、より狭い上界になる。各行に FP32 を2個置く分は 1,215,488 B。近似値本体とその全件評価は別にかかる。論文で再評価が46.46%減った主結果は、入力が非負で正の項だけを使える画像検索。符号付きの隠れ状態では両項が要り、QPU の積和順・丸めを含むスコアが収まるという保証も別に必要になる。

[Stock らの部分閾値法](https://arxiv.org/pdf/1606.04278#page=12)からは、索引と上界の費用差も読める。全列に全行の並べ替え済み ID を3バイトずつ持つ単純計算は 408,403,968 B。一方、列ごとの最小 mⱼ と最大 Mⱼ だけを行のまとまりごとに持てば、どの行にも Σⱼ max(xⱼmⱼ, xⱼMⱼ) が実数上界となる。[15,360行単位](../2026-12-25-qwen-10tps.md#L64)なら10組で FP32 計 71,680 B。この算術例は本稿での読替え。x = (1,1)、行が (1,−1) と (−1,1) の場合、両内積は0でも上界は2。違う行の極値を合成すると安くても絞れない。

## 代表例2　履歴を足しても、絶対スコアでの打切りには穴が残る

[HeadSkip 第VI–VII節](https://www.eecg.toronto.edu/~ganesa10/assets/pdfs/headskip-ispass2026.pdf#page=6)は、頻度で重み行を並べ替え、先頭の語群に、入力・生成履歴のうち先頭群にない語の LRU を加えて採点する。最大 logit が固定閾値を超えると停止し、低い場合だけ後続の語群も読む。Qwen3 1.7B の GSM8K で、先頭 2,048 語、閾値 22.5 のスコアは履歴なし 65.96、履歴 1,024 語あり 71.49、全語彙 82.34。先頭を 8,192 語に増やすと 79.23。報告の最大45%の高速化と精度の高い設定を組にして読めない。

[手元の既存ログ](../2026-12-25-qwen-10tps/screen.log#L15)の短問でも、先頭 ID 7,680 語＋履歴の128語単位＋EOS は平均 6.69% の行で1位を 246/268、上位2件を 212/268 含んだ。全語彙へ戻る条件をスコア差 1.0 とすると、42件を再走査しても上位2件は 222/268。論文は頻度順と絶対値、手元のこの例は ID 順と相対差で条件は違う。双方とも、読んだ範囲での高得点や大きい差は、未読行の上界にはならない。

## 代表例3　候補数が同じでも、集め方によって高速化が逆転する

[SpecVocab の付録、表16](https://arxiv.org/pdf/2602.13836#page=15)は、低次元で候補を選び、選ばれた行だけ元の幅で計算する。Qwen3 8B、Spec-Bench の同一比較で、EAGLE-3 再現版 234.7 token/s に対し、専用カーネルなしは 228.3、行取得と積をまとめるカーネルありは 244.2。候補の中間行列を作る費用だけで差の符号が変わる。ここで語彙を絞ったのは提案モデルで、本体の検証が残る。Qwen 単体の出力層に当てたときの上位2件保証は得られない。

もう一つの比較軸は [Log-Mass の表1・7](https://cdn.amazon.science/48/65/6b5c8db74362a04d3ad234831320/scipub-approval152134-50035824-which-tokens-can-a-device-afford-to-score-vocabulary-pruning-by-logmass-maximization.pdf#page=5)。同じ 151,936 × 896 の Qwen2.5-0.5B で出力を 1,000 語にすると、この層の所要時間は約21分の1。多言語の品質指標 chrF は頻度選択の 7.92 から 8.41 に改善しても、全語彙の 12.52 には届かない。別の用途である提案モデルの語彙選択では、表3の日本語の速度差は頻度選択比 +1.3%。行数比、層単独、生成全体で分母が異なる。

## 採用文献

年は arXiv 初版または掲載・公開年。表中の「厳密」は各論文が定義する基準での一致を指す。翻訳の BLEU・chrF、検索の再現率、モデルの top-1 一致率、同点時も含む ID 一致は別の指標。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2026 | [HeadSkip: Characterizing and Accelerating ‘Small’ Language Models on Edge CPUs](https://www.eecg.toronto.edu/~ganesa10/assets/pdfs/headskip-ispass2026.pdf#page=7) | 頻度順の先頭群と重複しない履歴 LRU を同時に採点し、生の logit で続行を決定。 | 表II、§VII-C・E、図7。Core i9-13900HX と Raspberry Pi 5 で Gemma 3 1B、Qwen3 1.7B を評価し、最大45%の速度増。 | Qwen の速度評価設定で GSM8K 82.34→71.49。Pi 5 と Zero W で CPU が違う。 |
| 2026 | [Which Tokens Can a Device Afford to Score? Vocabulary Pruning by Log-Mass Maximization](https://cdn.amazon.science/48/65/6b5c8db74362a04d3ad234831320/scipub-approval152134-50035824-which-tokens-can-a-device-afford-to-score-vocabulary-pruning-by-logmass-maximization.pdf#page=5) | 各文脈で保持する確率質量の対数を平均して語彙を選ぶ。少数言語を残す利点を定量化。 | 表1・7。Qwen2.5-0.5B の1件ずつの FP16 出力層、1ステップ中央値を千個分に換算し 0.97→0.045 秒。10言語の chrF は全件 12.52→1,000語 8.41。 | Coder 版や4ビットでの生成速度は未測定。較正時の言語構成と用途に依存。 |
| 2026 | [Speculative Decoding with a Speculative Vocabulary](https://arxiv.org/pdf/2602.13836#page=15) | 提案用の低次元出力で毎回上位2,048語を選び、候補の行取得と積を融合。 | 表15・16。Qwen3 8B、Spec-Bench、5シード。表15の同著者 EAGLE-3 比 235.1→245.2 token/s。表16の別比較では融合なしで低下。 | 学習済みの提案モデルと本体検証が前提。生成器単体の語彙削除に保証は移らない。 |
| 2026 | [ARCHead: Activation-Metric Residual Correction for Large Language Model Output Heads](https://arxiv.org/pdf/2608.02703#page=6) | 出力重みを圧縮した誤差を、隠れ状態の分布で重み付けした低ランク成分で補正。 | 表3・8、p.7。Qwen3-8B-Base、WikiText-103、BF16 比で出力層容量 25.6%、相対 PPL 1.007。スループットは 4,468→4,467 token/s。 | 1位一致は93.05%。全行が残り容量低減が時間短縮に結びつかなかった。 |
| 2026 | [Exact Adaptive Hybrid Retrieval Without Fixed Top-L Cutoffs](https://arxiv.org/pdf/2608.07152#page=4) | PVS は問合せ・各行の量子化誤差と有限精度の余裕を分け、未確定行を上界順に処理。 | §2.3.1、表1、付録A.1。Top-20 の検索系で全 FP32 走査時間÷PVS 時間は NFCorpus 0.915、SciFact 0.963、TREC-COVID 1.117、TREC-DL 2020 52.819。 | 小規模では Int8 の走査・区間・待ち行列が重い。非有限値・整数オーバーフロー等は失敗条件。 |
| 2026 | [One-Sided Residual Certificates for Exact Quantized Image Retrieval](https://www.mdpi.com/2078-2489/17/11/1054) | 一方向の残差上界に、問合せと残差の同符号の成分だけを使う。 | §3.6 式7、表3。4KLSDB、HOG-128、符号なし4ビット、k=10。対称上界から OARC+ で元の行の再評価が平均 922.79→494.02 件。 | 46.46%は件数減。非負の画像特徴が前提。一般の符号付き版は両符号のノルムを持つ。 |
| 2016 | [Exact and efficient top-K inference for multi-target prediction by querying separable linear relational models](https://arxiv.org/pdf/1606.04278#page=12) | 各列を問合せの符号に応じた向きから読み、未読の全行と計算途中の1行を別々の上界で打ち切る。 | 定理1、算法3、§4.2 図2。協調フィルタリングで通常の閾値法と比べ、1候補あたりの評価は概ね半分。 | 計算時間は微増または微減。列別の整列索引やランダム参照も必要。 |
| 2012 | [Fast Exact Max-kernel Search](https://arxiv.org/pdf/1210.6287#page=6) | カバー木の代表点と半径から、内積を含むカーネルの上界を出し、部分木を除外。 | 定理4.3、図5。k=1、2、5、10 で線形走査と比較。大規模データの多くで約1桁の短縮、MNIST は例外。 | データの広がりとカーネルに依存。語彙埋め込みの木の重なりや QPU の同点処理は未評価。 |
| 2026 | [Index-Free Dynamic Edge Retrieval with Energy-Tail-Aware Partial Scans](https://arxiv.org/pdf/2609.01820#page=6) | 問合せの二乗和が大きい列から Int8 で走査。残りの寄与を推定し、候補を再評価。 | §III 式9、表II。9データセット平均、目標二乗和90%、再評価なし→100件で Recall@10 が 0.6545→0.9919、0.246→0.312 ms。 | 残りの推定は近似。固定の補正でも 0.9915、0.287 ms。候補漏れは後段で回復できない。 |
| 2025 | [PDX: A Data Layout for Vector Similarity Search](https://arxiv.org/pdf/2503.04422#page=8) | 行を小分けし、各組の中では同じ次元を連続配置する。少数の次元だけを読むときの差を測定。 | §6.2、表4。Graviton4 NEON、FP32 内積。行単位 SIMD 比で8次元 3.1倍、32次元超 1.9倍。 | カーネル単体。Pi Zero W は NEON 非搭載で、QW41 も行を束ねる配置をすでに使う。 |
| 2022 | [Faster Maximum Inner Product Search in High Dimensions](https://arxiv.org/pdf/2212.07551#page=8) | BanditMIPS は一部の座標で信頼区間を更新し、勝ち目の薄い行を順次除外。問合せの大きい成分を優先する派生法も比較。 | 図2。MovieLens で NEQ-MIPS 比、通常版と α 版で必要な標本数がそれぞれ約 1/20、1/27。 | 壁時計の倍率とは異なる。誤り確率を許す。Netflix では α 版が通常版にやや劣る。 |
| 2018 | [A Bandit Approach to Maximum Inner Product Search](https://arxiv.org/pdf/1812.06360#page=6) | BoundedME は有限個の次元を非復元抽出し、候補の段階的削減に伴い必要な標本数を調節。 | 図4。Netflix と Yahoo-Music の上位5件で、計算量を削ったときの適合率の低下が比較手法より緩やか。 | 許容誤差と失敗確率を指定する方式。境界の僅差や同点で同じ ID を返す保証はない。 |
| 2022 | [Revisiting Locality Sensitive Hashing for Vocabulary Selection in Fast Neural Machine Translation](https://aclanthology.org/2022.wmt-1.79.pdf#page=6) | 各出力語の SimHash と問合せのハミング距離を比較し、選んだ語を再採点する。 | 表2。Xeon 1コア、西→英の生徒モデルで 3.01→5.08 文/秒、BLEU 42.2 を維持。表の +87% は教師比。 | 表3の別条件では独→英のバイアスありで BLEU 28.9→0.1。2,048ビット/行なら Qwen の補助表だけで約37.1 MiB。 |
| 2018 | [Fast Locality Sensitive Hashing for Beam Search on GPU](https://arxiv.org/pdf/1806.00588#page=2) | GPU 上のハッシュで候補を取り、ビーム間でまとめ、頻出語を足す。転送や選択の費用も分解。 | 表1。仏→英、K20 と Xeon。語彙 40,000→5,792、softmax 3.22倍、全体 1,178.5→574.3 秒で 2.05倍。 | BLEU 28.12→27.81。単一 greedy ではビーム展開や転送の削減分を見込めない。 |
| 2022 | [The Devil is in the Details: On the Pitfalls of Vocabulary Selection in Neural Machine Translation](https://aclanthology.org/2022.naacl-main.136.pdf#page=3) | 候補漏れが入力表現の種類によって偏り、平均的な翻訳指標から見えにくいことを示す。 | 表3。Wikiquote 英→独、k=200 の語彙選択で参照訳の再現率は直訳 96.5%、慣用訳 74.6%。k=1,000 でも 99.2% と 91.0%。 | 参照訳のカバレッジを測った結果。生成器の1位一致やコード補完の成功率への換算はできない。 |
| 2017 | [Attention-based Vocabulary Selection for NMT Decoding](https://arxiv.org/pdf/1706.03824#page=5) | その時点で注意の集まる原文語の対応表から、出力位置ごとに候補を変える。 | 表1。独→英 newstest-2015、BPE 34,494語。対応を初めから学習、リスト長100で平均43候補、CPU 3.1倍、BLEU 27.9→27.8。 | 原文と訳語の対応を学習できる翻訳器の結果。自己回帰の自由生成には同じ対応表がない。 |
| 2016 | [Vocabulary Selection Strategies for Neural Machine Translation](https://arxiv.org/pdf/1610.00072#page=7) | 同程度の候補数で、共起・主成分・単語対応による語彙選択を直接比較。 | 表1。英→独、単語対応の上位100を使い 100,000→平均1,093語、復号 1,524→143 ms。2015年の BLEU 22.5→22.2。 | 語彙数が1,036の共起方式では BLEU 20.6。語数だけでは精度を説明できない。 |
| 2026 | [Monte-Carlo TopK: Fast Top-K Selection for Vector Search Scores](https://blog.qinjian.me/papers/papers/mc-topk/paper.pdf#page=5) | 標本で閾値を仮置きし、全スコアを比較。候補が過少・過多のときは厳密選択へ戻す。 | 表1。RTX 4090、FAISS ANN10M、1,024問、k=64。選択は約15倍、検索全体は 2.62～2.83倍。 | MSSPACEV の最悪行でスコアは一致しても ID 重複率 0.125。境界の同点が原因。全スコア生成は残る。 |
| 2026 | [Sample-Guided Exact Top-K Selection for Long-Context Sparse Attention](https://arxiv.org/pdf/2609.08450#page=22) | 標本で決めた境界を全行走査で検証し、不確かな境界付近だけ FP32 で順位を確定。 | pp.20–22、図7。Hy4-Preview のスコア、k=2,048、20条件。各条件で最速の外部厳密選択に対し 1.29～1.75倍。 | 境界の同点 ID は任意。行列積後の長い配列が対象で k=2 の出力層にそのまま適用できない。 |
