# 2　予測が変わりそうな箇所だけ高精度に戻せるか

2026年12月24日　｜　[5分野の総覧](../2026-12-24-compression-directions.md)　｜　[今回の文献一覧](papers.csv)　｜　[前回の調査](../2026-12-24-accuracy-preserving-compression.md)　｜　[前回の文献一覧](../2026-12-24-accuracy-preserving-compression/papers.csv)

**精度を上げる箇所を絞ると、推論中に読む重みの量を減らせる。** 一方、いつでも高精度に戻れるようにするには補正情報が要る。調べた文献で、現在のSarashinaの約290 MBに元のBF16相当の補正情報まで収め、全入力の予測一致を保証する結果は見つからなかった。

- 一度4ビットで計算してから自信の低い位置だけやり直す方式では、Qwen3-0.6Bの読出し量が固定8ビットの87.4%という見積りがある。やり直しを増やすと102.7%まで増えた。[Precision on Demand、表7](https://arxiv.org/pdf/2611.14418#page=14)
- 3,000問で平均正解率が固定8ビットと0.03ポイント差になった事例も、283問では正誤が入れ替わった。論文の速度比較で最も差が出る条件と、精度が最も近い条件は別々だった。[Mixture-of-Quants、表2・図3〜4](https://arxiv.org/pdf/2612.23031#page=5)
- 誤差の上界から保証を与える研究には、演算ごとの丸め、ある入力集合での第一候補、特定の注意ヘッドの出力など、対象範囲が異なるものがある。どれも、このまま4ビット版から元のBF16モデルの全出力を取り戻せるという主張はしていない。

## 1　重みを保存する量と、実際に読む量

| 方法 | 保存しておくもの | 軽くなる可能性がある部分 | 残る負担 |
|---|---|---|---|
| 上位ビット、下位ビットを分ける | 高精度コード、尺度、必要なら精度別の代表値表 | 高精度版と低精度版の二重保存、低精度で読むバイト数 | 高精度コード全体が必要。上下を一緒に読み出す配置では転送が減らない |
| 低精度の本体と補正を分ける | 丸めた本体、残差の近似、各々の尺度 | 高速メモリの常駐量、補正を省いた位置での転送 | 残差の保存と転送。全層を再計算すると本体も二度読む |
| 必要な位置だけ高精度で演算 | 低い精度で保持した数値、誤差判定や再計算に必要な情報 | 全演算を高精度で行う場合に比べた演算量や一時メモリ | 丸める前に失われた重みの値は、型を広げるだけでは戻らない |
| 元の値で検証する | 判定の基準になる重み・KVか、それらを正確に再構成できる情報 | 複数候補を一括で検証する場合の重みの読み直し | 厳密な基準を保存する費用と、検証に失敗した場合の再計算 |

### pi-llmの既存記録から分かる容量

[現行のファイル](../../ja/sarashina/README.md#290-mbにした方法) は量子化した整数と最大値をrANSで可逆符号化した290,107,570バイト。[24層の線形行列の内訳](../2026-12-22-sarashina-usb.md)は、注意の射影117,964,800個とMLPの射影412,876,800個の合計530,841,600個。以下はこの二つの既存値からの単純換算で、入力表・出力表・正規化係数には補正を足さない。

| 仮定 | 算術上の量 |
|---|---:|
| 現行ファイルに24層分の固定長4ビット残差を追加 | ＋265,420,800 B |
| 同形式のまま本体と補正を合計 | 555,528,370 B |
| 仮にPi Zero Wの512 MiB全てを使えた場合の超過 | 18,657,458 B |
| [既存の300 MBという容量条件](../2026-12-24-accuracy-preserving-compression.md)に残る余白 | 9,892,430 B |
| 余白を全て4ビット補正に充てた場合 | 最大19,784,860個、24層の線形行列の約3.73% |

補正用の倍率、索引、KV、コードや作業領域は未算入。補正を使う頻度が3%でも、選ばれる可能性が全ての重みにあれば全ての補正をどこかに持つことになる。上の数値は元のファイルを維持し、補正を固定長で追加する表現に限る。補正自体の可逆圧縮や、低ランクの近似などでは容量が変わる。

## 2　いったん計算した後、難しいトークンだけやり直す

### 小型モデルで二度読みが効く例

[Precision on Demand、第3節・表2](https://arxiv.org/pdf/2611.14418#page=4) はQwen3-0.6BのTransformer各層の重みを64個単位、非対称8ビットで表す。低精度では上位4ビットが示す区間の中央を使い、出力分布のエントロピーが高い、または上位2候補のロジット差が小さい場合に全8ビットでその位置をやり直す。埋め込みと出力表はBF16。実験はBF16に展開した重みを使った模擬量子化であり、以下の読出し量は見積り。

1回の計算で層の重みだけなら高精度467.9 MB、低精度247.7 MB。どちらにも出力表311.2 MBが加わるので、合計は779.1 MBと558.9 MBになる。やり直し率を `r` としたとき、生成中の読出し量の比は `558.9 ÷ 779.1 + r ≈ 0.717 + r`。初回入力を省いたこの式では、約28.3%を超えると常時8ビットより多く読む。

[GSM8Kの実生成、表7](https://arxiv.org/pdf/2611.14418#page=14) は訓練側32問で閾値を定め、テスト150問を最大384トークン、貪欲法で生成。読出し比には入力処理も含む。正解率の差は固定8ビット比、区間は問題単位の対応あり95%ブートストラップ区間。

| 判定 | 再計算率 | 正解率 | 差と95%区間（ポイント） | 推定読出し比 |
|---|---:|---:|---:|---:|
| 固定8ビット | なし | 64.0% | 基準 | 1.000 |
| 固定4ビット | なし | 55.3% | −8.7［−16.7, −0.7］ | 0.717 |
| エントロピー ent2 | 15.7% | 62.7% | −1.3［−8.0, ＋5.3］ | 0.874 |
| ロジット差 mar2 | 15.0% | 66.0% | ＋2.0［−5.3, ＋9.3］ | 0.868 |
| エントロピー ent3 | 31.0% | 65.3% | ＋1.3［−5.3, ＋7.4］ | 1.027 |

ent2では固定8ビットで正解だった13問を失い、11問が新たに正解した。mar2は報告10条件の中で最も得点が高い。比較回数の補正がなく、差の区間は広い。精度向上や同等性の証明にはならない。

[同論文の表3・5](https://arxiv.org/pdf/2611.14418#page=12)では固定8ビットの生成履歴36,724位置を低精度でも採点した。mar2は第一候補が逆転する位置の94%を検出する一方、対象位置に含まれるKLの総和は全体の54%。ent2は逆転の78%、KLの59%を拾った。初めて生成が分岐する位置に限ると検出率はそれぞれ[85%と58%](https://arxiv.org/pdf/2611.14418#page=10)。生成し直した全経路のKLは測っていない。

### 大きなモデルで、平均点がほぼ同じになった例

[Mixture-of-Quants、第3・5節](https://arxiv.org/pdf/2612.23031#page=3) は、128個ごとの4ビット重みに、元の重みとの差を4ビットに丸めた補正を追加する。二組目の倍率で固定8ビットより約1.5%余分に使う。出力表は16ビット。上位2候補の**確率差**が小さいと全層をやり直す。上記のロジット差と同じ閾値は使えない。8ビット相当へ戻しても、Museの元の16ビットの重みに対する相対誤差は0.83%残った。

- **精度。** [表2](https://arxiv.org/pdf/2612.23031#page=5) のMuse Glimmer 30B、SuperGPQA 3,000問、貪欲法、出力上限32,768では、4ビット57.20%、固定8ビット58.90%、再計算率30.7%で58.93%。両者の正解率差は＋0.03ポイントだが、動的方式だけが正解した142問と固定8ビットだけが正解した141問があり、計283問、9.43%で正誤が変わった。閾値を決めるのに使わなかった1,800問でも、平均は59.94%と59.89%だった。
- **速度。** [図3・4](https://arxiv.org/pdf/2612.23031#page=6) のGH200、単一系列、256トークン、別の短い生成で再計算率6.8%のとき、全重みが高速メモリに収まれば動的方式が57.7、固定8ビットが69.9トークン/秒で、動的方式は0.83倍。30%をGrace側のLPDDRに置くと15.3対9.74で1.57倍。精度評価の再計算率30.7%での1.11倍は、再計算率と時間の関係に当てはめた推定値。
- **配置。** [図5](https://arxiv.org/pdf/2612.23031#page=7) で2面合計23.4 GBのうち11.7 GBを低速側へ移す際、補正だけを移すと39.3、両面を半分ずつ移すと10.2、本体だけを移すと5.85トークン/秒。低速側への移動量が同じでも毎回使う重みの位置で変わる。PiのCPU・GPUの共有メモリと同じ構成ではない。

## 3　必要な精度を層・計算段階・チャネル単位で選ぶ

### 1種類のモデルから複数のビット幅を取り出す

| 論文と根拠 | 何を残すか | 数値と限界 |
|---|---|---|
| [Any-Precision LLM、ICML 2024、表1](https://arxiv.org/pdf/2402.10517#page=3)・[公開実装](https://github.com/SNU-ARC/any-precision-llm) | 高精度のコードをビット位置ごとにまとめて保存し、精度ごとの代表値表を持つ | Llama 2 7Bの4・8ビットを個別に持つと10.8 GB、共有すると7.7 GB。3〜8ビットの6版を別に用意した場合の29.9→8.4 GBという差を、4ビット単体の削減率には使えない |
| [BitStack、ICLR 2025、第2.2節・表1](https://arxiv.org/pdf/2410.23918#page=6) | 重みを段階的に近似した残差ブロックに分解。現在の空き容量に応じて、重要度順にストレージから読み込む | Llama 3.1 8Bで4,506 MBならWikiText-2のPPLは12.55、同じ表のAWQは17.01。4,709 MBでは10.91対8.06と逆転。元の16ビットは6.24。表はロードした部分のメモリ量 |
| [MoBiQuant、第4節・表1・3](https://arxiv.org/pdf/2602.20191#page=7)・[公開実装](https://github.com/SimWangArizona/MoBiQuant) | 補正を2ビット単位に分け、トークンに応じて読む面を変える | A100で4,096×11,008の線形射影のDRAM読出しは8ビット46.68 MB、4ビット24.05 MB。[表3](https://arxiv.org/pdf/2602.20191#page=8) のLlama 3 8Bでは4ビット時のPPLが7.31で、FP16の6.12やAny-Precisionの6.70を上回る。低いほどよい指標 |
| [AutoEMatic、第3節・表2](https://arxiv.org/pdf/2611.10165#page=6) | 4ビット本体に尺度と一部の重みの2ビット補正を追加。直前トークンのエントロピーと層ごとの隠れ状態の変化で精度を選ぶ | 20%を補正可能にすると、保存は4＋0.5＋2×0.2＝4.9ビット相当。実行時の2・4・6ビットとは別。Qwen3-8BでAIMEはBF16と同じ56.7%、LiveCodeBenchは66.5→60.5%。活性とKVも変更 |

### どの時点で判断するか

- **層に入る時点。** [DP-LLM、表1・3](https://arxiv.org/pdf/2508.06041#page=8) は層の入力から高低2種の重みで生じる差を推定し、大きい場合だけ高精度にする。Llama 3 8Bで保存上限5ビット相当、実行目標4ビット、WikiText-2のPPLは固定割当のHAWQ-V2が6.83、動的割当が6.59。表3の「Exact」は推定する代わりに層の出力差を直接計算した条件で、PPLは6.56。元のモデルの生成が完全一致するという意味はない。[公開実装](https://github.com/SNU-ARC/DP-LLM) は閲覧時点で、性能評価用コードのみで遅延測定用は未公開と明記していた。
- **入力と生成の境目。** [NestMSQ、表2](https://arxiv.org/pdf/2611.39201#page=7) は同じINT8の重みから4通りの演算を切り替える。RTX 4090、Llama 3.1 8B Instruct、GSM8KでBF16の正解率は85.3%。入力W8A8から生成W4A16へ切り替えると−0.9ポイント、逆に入力W4A4から生成W8A16では−7.5ポイント。後段だけの精度を上げても必ずしも入力時の損失を戻せない。Wは重み、Aは活性のビット数。速度は条件ごとに1回の測定。
- **各時点の活性で大きな入力チャネルだけ。** [DecDEC、OSDI 2025、設計](https://www.usenix.org/system/files/osdi25-park-yeonhong.pdf#page=6) は低ビット本体をGPU、4ビットにした重みの残差をCPU側に保持する。[公開実装](https://github.com/SNU-ARC/DecDEC) では選んだ残差の行だけをPCIe経由で読み、補正の積和を加算する。[RTX 4050 Mobileの結果](https://www.usenix.org/system/files/osdi25-park-yeonhong.pdf#page=13) はAWQ 3ビットのLlama 3 8B InstructでWikiTextのPPLが10.15→9.12、遅延が1.7%増。GPUメモリの追加がごく小さくてもCPU側の残差は残る。
- **複数の重みを持って切り替える場合。** [FlexQuant、Findings of EMNLP 2025、表1](https://aclanthology.org/2025.findings-emnlp.221.pdf#page=7) は生成中に層のビット幅を順次変える。Vicuna-7BでIWSLTのBLEUは固定3ビット25.65、平均2.68ビットのFlexQuantで20.91。[制約の節](https://aclanthology.org/2025.findings-emnlp.221.pdf#page=9) に、実測時には複数の精度の重みを同時にGPUメモリへロードし、ディスクからの動的先読みは未実装とある。平均の演算ビット数からメモリ使用量は求められない。

## 4　どこまで同じと言えるか

**得点差が小さいことと、第一候補が保存されることを分ける。** 単純な十分条件は、低精度での候補1位のスコアから誤差上界を引いた値が、他の全候補のスコアに各誤差上界を足した値より大きいこと。全候補に同じ上界 ε があれば、1位と2位の差が 2ε を超えればよい。これは各候補の真の値がその区間内にある場合の関係で、経験的な閾値にそのまま使える保証はない。元の重みで計算したときの隠れ状態や過去のKVまで変わる場合、出力表の丸め誤差だけでは足りない。第一候補が同じでも確率が同じとは限らない。

| 保証または観測の対象 | 研究で確認した内容 | 適用範囲 |
|---|---|---|
| 生成列が一致する頻度 | [Du ら、表3・4](https://arxiv.org/pdf/2609.26621#page=9) でTinyLlama-1.1B、GSM8K 100問。僅差のときだけ出力表の計算をFP32でやり直すと、BF16とFP16の生成列一致率が41%から63%へ | [再計算時に保持中の値をFP32へ変換](https://arxiv.org/pdf/2609.26621#page=6)。既に丸めた重みの失われた情報は戻らず、37問では生成列が異なる |
| 許した変更の範囲で第一候補が変わらないこと | [Behavioral Capacity Certificates、付録B.11・表22](https://arxiv.org/pdf/2609.37887#page=33) はSmolLM2-1.7Bの出力層で21,874個の係数を対象に、許された変更の組合せを区間で検査 | 各構成の未編集の8ビット出力層を基準にする。WikiText-103の独立な8,192接頭辞、文脈1,024、参照履歴・貪欲法を各4位置。K8/V8の失敗0件でも、標本を抽出した母集団でのリスク上限は0.121%。K8/V4では7件失敗。BF16全体との普遍的な一致には広げられない |
| 積和の結果の丸め | [Certunda、第1節](https://arxiv.org/pdf/2612.12468#page=2) は丸め境界をまたぐ可能性のある結果だけFP64や厳密な加算で再計算。Llama 3.1 8B Instructで線形層の出力の2〜8%を再計算し、H100とMI300Xで出力ビットが一致 | 一致の基準は同じ数値の入力と演算ごとに指定した丸め規則。[第9節](https://arxiv.org/pdf/2612.12468#page=16) によると注意と全体は参照実装で、高速化した部分の時間をモデル全体に当てはめられない |
| あるヘッドの注意出力 | [Runtime-Certified Bounded-Error Quantized Attention、表12・13](https://arxiv.org/pdf/2605.20868#page=20) は誤差の上界が大きいと元のFP16のKVへ戻る。次元128の1ヘッド、1トークンでGPU側は512→288 B | CPU側には元の512 Bが必要で、両方を足すと800 B。作業領域は別。局所的な上界と復帰が対象で、最終トークンの一致保証にはならない |
| 次トークンの分布 | [Leviathan ら、付録A.1](https://arxiv.org/pdf/2211.17192#page=11) は候補を目標分布に従って検証し、棄却時に補正分布から引くことで目標分布を保存することを示す | 目標が量子化版ならその分布が基準。乱数を含む各実行の出力列が一字一句一致するという保証ではない |

目標の違いが分かる例に [BitNest、第3節](https://arxiv.org/pdf/2610.02800#page=5) がある。4ビットの候補生成用の重みに4ビットの補正を加え、検証には8ビット相当のモデルを使う。[表2・第4.4節](https://arxiv.org/pdf/2610.02800#page=7) で、Llama 2 7Bの重みは別々に持つ9.38 GiBから6.22 GiBへ減った。これは単独の8ビット版と同量。同じ表でQwen2.5 7BのGSM8KはFP16が82.9%、独立のW8A8が83.2%、BitNestが82.0%だった。候補を検証していても、最初に選んだ検証モデル自身が元の浮動小数点版と同一とは限らない。

この調査は文献と既存記録に限った。新しいPiの測定、速度予測、精度検証は行っていない。

## 参照文献

本文を確認した16件。前回の精度維持に関する80件に対して追加14件、既出2件。「追加」は今回の比較対象の一覧に含まれていなかったという意味で、別の高速化調査と重なる文献もある。会議録のほか査読前の公開原稿を含む。

| 文献（原題を一次資料にリンク） | 前回80件との関係 | 確認箇所 |
|---|---|---|
| [Precision on Demand: Escalating Weight Bits at Uncertain Decoding Steps in a Small Local Model](https://arxiv.org/abs/2611.14418) | 追加 | 第3・6〜8節、表2・3・5・7 |
| [Mixture-of-Quants: Hosting High-Precision LLMs at Low-Precision Memory Bandwidth](https://arxiv.org/abs/2612.23031) | 追加 | 式1〜5、表2、図3〜5 |
| [Any-Precision LLM: Low-Cost Deployment of Multiple, Different-Sized LLMs](https://proceedings.mlr.press/v235/park24e.html) | 追加 | 表1、著者実装の格納方法 |
| [BitStack: Any-Size Compression of Large Language Models in Variable Memory Environments](https://arxiv.org/abs/2410.23918) | 追加 | 第2.2節、表1 |
| [MoBiQuant: Mixture-of-Bits Quantization for Token-Adaptive Any-Precision LLM](https://arxiv.org/abs/2602.20191) | 追加 | 第4節、表1・3、公開実装の評価手順 |
| [AutoEMatic: Runtime-Adaptive Mixed-Precision LLM Inference via Automatic Exponent-Mantissa Refinement](https://arxiv.org/abs/2611.10165) | 追加 | 第3節、第5.1節、表2 |
| [DP-LLM: Runtime Model Adaptation with Dynamic Layer-wise Precision Assignment](https://arxiv.org/abs/2508.06041) | 追加 | 第4・5節、表1・3、著者実装の制約 |
| [NestMSQ: Nested Multi-State Quantization for Fast and Accurate LLM Prefill and Decoding](https://arxiv.org/abs/2611.39201) | 追加 | 第6節、表2 |
| [DecDEC: A Systems Approach to Advancing Low-Bit LLM Quantization](https://www.usenix.org/system/files/osdi25-park-yeonhong.pdf) | 追加 | OSDI版 pp.6, 11, 13、著者実装の転送方法 |
| [FlexQuant: A Flexible and Efficient Dynamic Precision Switching Framework for LLM Quantization](https://aclanthology.org/2025.findings-emnlp.221/) | 追加 | Findings of EMNLP版 表1、p.9 制約 |
| [Greedy Decoding Is Not Precision-Invariant: Cross-Precision Output Divergence in LLM Inference](https://arxiv.org/abs/2609.26621) | 既出 | 第4.3節、表3・4 |
| [Behavioral Capacity Certificates for Quantized Language Models](https://arxiv.org/abs/2609.37887) | 追加 | 付録B.11、表22 |
| [Certunda: Certified Rounding for Bit-Identical LLM Inference Across Independent Implementations](https://arxiv.org/abs/2612.12468) | 既出 | 第1・9節 |
| [Runtime-Certified Bounded-Error Quantized Attention](https://arxiv.org/abs/2605.20868) | 追加 | 第1節、表12・13 |
| [Fast Inference from Transformers via Speculative Decoding](https://arxiv.org/abs/2211.17192) | 追加 | 付録A.1 |
| [BitNest: Bit-Nested Speculative Decoding for Memory-Efficient LLM Inference Acceleration](https://arxiv.org/abs/2610.02800) | 追加 | 第3・4.4節、表2 |
