# 5　圧縮で変わった予測を再学習・蒸留でどこまで取り戻せるか

2026年12月24日　｜　[5分野の総覧](../2026-12-24-compression-directions.md)　｜　[今回の文献一覧](papers.csv)　｜　[前回の調査](../2026-12-24-accuracy-preserving-compression.md)　｜　[前回の文献80件](../2026-12-24-accuracy-preserving-compression/papers.csv)

**0.6B級で3〜4ビットに落とした後、複数課題の平均点が元を上回った報告がある。** その条件でも、文章中の次の単語に割り当てる確率や、指示への追従、コード生成の成績は悪化した。元の予測を各位置で再現したと確認できる研究は、ここで扱った再学習・蒸留の例にはなかった。

- [ParetoQの表4](https://arxiv.org/pdf/2502.02631#page=16) ではMobileLLM-600Mの3ビット版が8課題平均で原版を0.3ポイント上回る一方、WikiText-2のパープレキシティ（PPL、低いほど良い）は9.0から13.2に悪化した。
- [MobileLLM-Proの表17](https://arxiv.org/pdf/2511.06719#page=16) ではCPU用の1Bモデルで平均成績の低下を17から0.4ポイントに縮めた。[追加学習量は800億トークン](https://arxiv.org/pdf/2511.06719#page=9)。
- [数学に絞った回復の表9](https://arxiv.org/pdf/2505.11574#page=27) では、Qwen2.5-0.5B-InstructのAWQ 4ビット版を調整しても、GSM8Kの正解率は27.90%から26.38%に下がった。元の高精度版は42.99%だった。

[pi-llmのSarashina2.2-0.5B-Instruct-v0.1](../../ja/sarashina/README.md#290-mbにした方法) は、入出力の独立した語彙表も含めて約7.93億パラメータを持つ。既存の約290 MBは、倍率の共有範囲を選んで整数化し、可逆符号で保存した結果。再学習はしていない。本稿で扱うのは丸め等によって変わったモデルの学習で、可逆符号の復号に伴う誤差はない。論文の「3ビット」が指すのは多くの場合、線形層の公称幅。語彙表・倍率・追加の学習済み行列まで含むファイル全体の平均値とは分けた。

## 1　元の何割まで戻ったか、失った何割を取り戻したか

点数は高いほど良いとする。原版を A、圧縮直後を B、再学習後を C とすると、元の点数に対する比は **C ÷ A**。圧縮で失った幅のうち戻った割合は **（C − B）÷（A − B）**。後者は A > B のときに意味を持ち、落ち幅が小さいと測定のぶれに敏感になる。どちらも各問題で選んだ答えの一致率は示さない。

[LLM-Pruner、表1〜3](https://arxiv.org/pdf/2305.11627#page=6) は構造化枝刈りで20%を削除し、LoRAと呼ばれる小さな追加行列を学習。Alpacaの約5万件で2エポック、GPU 1枚で約3時間と報告した。7課題平均は著者が同じプロンプトで評価した原版（表中の星付き）を基準とする。末尾2列は原表の丸め済み数値から換算した。

| モデル・枝刈り法 | 原版 A | 直後 B | LoRA後 C | 元の点数に対する比 | 失った幅の回復 |
|---|---:|---:|---:|---:|---:|
| LLaMA-7B、BlockのElement2 | 63.25 | 56.82 | 60.07 | 95.0% | 50.5% |
| LLaMA-13B、Block | 64.97 | 61.79 | 64.02 | 98.5% | 70.1% |

7Bでは「元の95%」でも、失った6.43ポイントのうち3.25ポイントしか戻っていない。WikiText-2のPPLも12.62→19.77→17.37だった。元論文に併記された別プロンプトの公表値68.59を A にすると比較条件が崩れる。[著者実装](https://github.com/horseee/LLM-Pruner) も枝刈りと回復学習を別工程としている。

## 2　小型モデルで平均点が戻った例と残った差

### 元の学習済み重みを初期値にする量子化対応学習

量子化対応学習（QAT）は、学習中の順伝播で低精度化を再現し、丸めを受けても目的の出力に近づくように重みや尺度を調整する。学習後に丸めるPTQと比べると、モデルが低精度で動く前提で再び訓練される。

[ParetoQ、表4](https://arxiv.org/pdf/2502.02631#page=16) と [表5](https://arxiv.org/pdf/2502.02631#page=17) のMobileLLM-600M。各行は同じ原版に対する別の方法で、GPTQの結果をそのままParetoQに渡した連続測定ではない。

| 方法 | 8課題平均 ↑ | WikiText-2 PPL ↓ | BoolQ ↑ | HellaSwag ↑ |
|---|---:|---:|---:|---:|
| 原版（FP） | 58.2 | 9.0 | 60.5 | 59.5 |
| 3ビット GPTQ | 52.2 | 11.7 | 55.7 | 51.8 |
| 3ビット ParetoQ | 58.5 | 13.2 | 64.2 | 58.1 |
| 4ビット GPTQ | 56.0 | 9.4 | 50.2 | 57.7 |
| 4ビット ParetoQ | 59.2 | 13.2 | 64.8 | 59.5 |

3ビットParetoQではBoolQが3.7ポイント上がり、HellaSwagは1.4ポイント下がった。平均とPPLではGPTQとParetoQの順位が逆転する。[第5.1節](https://arxiv.org/pdf/2502.02631#page=8) によると、埋め込みと出力層を量子化から外し、3・4ビットは16 GPUで4万反復。著者は[公開実装](https://github.com/facebookresearch/ParetoQ) で、論文の結果を得たMeta社内実装と公開の再現版の違いを説明している。

### 低ビットの生徒に元のモデルの出力を学ばせる

[EdgeRazor、表10](https://arxiv.org/pdf/2605.04062#page=23) は、Qwen3-0.6Bの重みだけを圧縮し、活性とKVを16ビットにした条件を含む。蒸留では出力分布に加え、内部の特徴量を教師に近づける。平均は14課題、最後の列は[表18](https://arxiv.org/pdf/2605.04062#page=26) の圧縮倍率。

| デコーダー部の幅 | 14課題平均 | 指示追従 IFEval | 数学 GSM8K | コード HumanEval | 原版容量 ÷ 圧縮容量 |
|---|---:|---:|---:|---:|---:|
| BF16 | 47.35 | 58.41 | 41.54 | 37.20 | 1.00倍 |
| 4ビット | 47.83 | 53.42 | 42.00 | 34.15 | 3.94倍 |
| 2.79ビット | 44.17 | 51.39 | 26.69 | 31.10 | 5.05倍 |
| 1.88ビット | 41.60 | 42.51 | 25.09 | 23.17 | 6.41倍 |

4ビットで平均が0.48ポイント上がっても、IFEvalでは4.99ポイント下がる。2.79ビットは4ビットと三値重みを半々にした公称値。[第4節・表1](https://arxiv.org/pdf/2605.04062#page=6) と [付録D.4](https://arxiv.org/pdf/2605.04062#page=25) によると、埋め込み・出力層は4ビットで、Qwen3のグループは256個。著者の圧縮倍率5.05倍を16ビット基準で換算すると約3.17ビット相当になる。学習はA100 80 GBを8枚、0.6Bの4ビット条件で2,000ステップ、2.79ビット条件で1エポック。

### 実際の配布形式に近い事例

[MobileLLM-Pro、表3・第7.1節](https://arxiv.org/pdf/2511.06719#page=8) のCPU版は、1B級モデルを事前学習する最終段階で、直前の高精度モデルを教師にした。重み・埋め込みは32個単位の4ビット、活性とKVは動的8ビット。入出力表を共有したCPU版は2.2 GBから590 MB、共有しないアクセラレータ版は720 MB。[CPU版の配布元](https://huggingface.co/facebook/MobileLLM-Pro-base-int4-cpu) も確認した。

[表16・17](https://arxiv.org/pdf/2511.06719#page=16) ではCPU版の平均点が高精度版に比べ単純な丸めで17ポイント下がり、QATで差は0.4ポイントまで縮んだ。別の比較で自己蒸留なし58.61、あり61.04。二つの表を一続きの前後測定として足すことはできない。「学習量の約5%」という規模は[800億トークン](https://arxiv.org/pdf/2511.06719#page=9) で、少量データによる事後修正とは条件が違う。

## 3　少量の回復学習で、どの課題まで戻るか

### 0.5Bの実例で見える限界

[Li らの論文、付録Fの表9](https://arxiv.org/pdf/2505.11574#page=27) は、数学の解法で初めに誤ったステップから修正するデータを用いた。下表はQwen2.5-0.5B-Instructの正答率（%）。原表ではBFが回復前、AFが回復後を示す。ここでのBFはBF16の略ではない。

| 課題 | 高精度 | AWQ 4ビット・前 | AWQ・後 | GPTQ 4ビット・前 | GPTQ・後 |
|---|---:|---:|---:|---:|---:|
| GSM8K | 42.99 | 27.90 | 26.38 | 25.02 | 25.93 |
| MATH500 | 16.60 | 8.20 | 9.40 | 8.60 | 8.40 |
| MMLU | 45.49 | 42.65 | 43.99 | 42.91 | 44.15 |

同じ表で3B版のGPTQはMATH500で39.00→31.20→40.60となり、元を上回る。0.5B版には当てはまらない。著者が報告した[最小332例、GPU 1枚で3〜5分](https://arxiv.org/pdf/2505.11574#page=1) は選別したデータでの追加学習で、全条件に共通する費用としては扱えない。研究には[出力形式を揃えるためのLoRA・QLoRA学習](https://arxiv.org/pdf/2505.11574#page=4) や、正答・誤答の生成と選別も含まれる。

### 同じ原版から4ビット版を作り直した場合

[MetaのLlama 3.2公式モデルカード](https://huggingface.co/meta-llama/Llama-3.2-1B-Instruct#instruction-tuned-models) によると、1B Instructでは以下の差がある。

| 方法 | MMLU | IFEval | GSM8K | GPQA | 多言語MGSM |
|---|---:|---:|---:|---:|---:|
| BF16 | 49.3 | 59.5 | 44.4 | 27.2 | 24.5 |
| 単純なPTQ（比較専用） | 43.3 | 51.5 | 33.1 | 25.9 | 13.7 |
| SpinQuant | 47.3 | 58.4 | 40.6 | 26.3 | 18.2 |
| QAT＋LoRA等（表中のQLoRA） | 49.0 | 55.6 | 46.5 | 25.9 | 24.4 |

[学習手順](https://huggingface.co/meta-llama/Llama-3.2-1B-Instruct#quantization-aware-training-and-lora) は、教師あり微調整済みのBF16からQATで再度微調整し、本体を固定してLoRAを学習した後、本体と追加行列を選好データで再調整する。単純なPTQ版にLoRAを足しただけの比較ではない。量子化は本体の重み4ビット、活性8ビット、入出力の語彙表8ビット、LoRAはBF16。1B版QLoRAの学習時間欄は約1,300 GPU時間。GSM8Kでは元より上がった一方、GPQAはPTQから変化せず、指示追従ではSpinQuantの方が高い。MGSMは多言語の集計で、日本語単独の点数は示されていない。

### 訓練データと、どの段階で使ったか

[『Beyond 4 bits』の付録、表25](https://arxiv.org/pdf/2610.28537#page=27) は、2ビット級YAQAで量子化したPhi-4-miniの本体と索引を固定し、索引の参照先となる代表ベクトルだけを更新した。校正に使った文章と回復に使った文章を別々に変えた点が重要。表はGSM8KとHumanEvalの平均（AvgGen）。著者による3回の回復学習の平均±標準偏差。

| 校正に使用 | 回復前 | ウェブ文で回復 | 数学文で回復 |
|---|---:|---:|---:|
| ウェブ文 | 12.2 | 18.9 ± 0.5 | 24.0 ± 0.4 |
| 数学文 | 37.4 | 45.7 ± 0.1 | 42.3 ± 1.0 |

[この比較の条件](https://arxiv.org/pdf/2610.28537#page=26) は4ビット教師、3,200系列×1,024トークン。ウェブ校正なら数学での回復が5.1ポイント上、数学校正ならウェブでの回復が3.4ポイント上になった。二つの差の差は−8.5ポイントで、著者の95%区間は−12.6〜−4.3。最良の45.7でも、[元のBF16の73.2](https://arxiv.org/pdf/2610.28537#page=7) には届かない。本文にあるBF16教師の標準条件と、表25の4ビット教師の条件は異なる。

## 4　教師のモデルが大きければ有利か

### 日本語GSM8KでのSarashina系列

[山下・内出・斉藤、言語処理学会2026、表1](https://www.anlp.jp/proceedings/annual_meeting/2026/pdf_dir/C8-7.pdf#page=3) と [付録A〜D・表2、3](https://www.anlp.jp/proceedings/annual_meeting/2026/pdf_dir/C8-7.pdf#page=6) の結果を並べた。英語GSM8Kを日本語に訳し、4種類の教師全てが正解した共通5,000問の解答過程で、生徒の全パラメータをBF16で2エポック更新。生徒の学習にはA100を1枚使用し、日本語のテスト問題で最終数値の正答率を測った。

| 教師（Qwen2.5-Instruct） | 教師自身 | 生徒 sarashina2.2-1b | 生徒 Qwen2.5-0.5B |
|---|---:|---:|---:|
| 7B | 79.98% | 47.71% | 33.30% |
| 14B | 84.47% | 46.49% | 32.09% |
| 32B | 86.16% | 44.15% | 30.21% |
| 72B | 89.43% | 41.35% | 30.96% |

教師自身は72Bが最高だが、Sarashinaの蒸留後は7Bを教師にした方が6.36ポイント高かった。[第3節の条件](https://www.anlp.jp/proceedings/annual_meeting/2026/pdf_dir/C8-7.pdf#page=2) では、未蒸留のSarashinaの46.77%は例示4件・反復ペナルティ1.1、蒸留後は例示なしの貪欲生成なので、学習前後の単純差を蒸留効果とみなせない。生徒は1Bベース版。日本語算術に関する蒸留の研究であり、pi-llmが使う0.5B指示調整版の量子化誤差を測った結果ではない。この大会論文は査読なし。

### 高精度の同一モデルを教師にする自己蒸留

[BitDistiller、表1・3](https://aclanthology.org/2024.acl-long.7.pdf#page=6) はLLaMA-2-7Bの一般言語課題で、高精度モデルの語彙分布に近づける。グループ128の3ビット版では、MMLUの正解率が非対称な量子化・クリッピング直後42.90%から蒸留後43.65%へ改善。原版は46.45%。2ビット版では26.75→29.25%にとどまる。[表6](https://aclanthology.org/2024.acl-long.7.pdf#page=8) で教師を同じ7Bから13Bに替えると、2ビット版のMMLUは29.25→28.27%と下がった。上の日本語研究と同様、教師を大きくしただけで生徒が向上するとは限らない。

[表7](https://aclanthology.org/2024.acl-long.7.pdf#page=9) の計3.02時間という数値は、別モデルのWizardCoder-7Bで2千例、A100 80 GB 1枚の測定。データ生成1.47時間、量子化の準備0.63時間、QAT 0.92時間の合計。[著者実装](https://github.com/OpenBitSys/BitDistiller) でも、クリッピングと量子化の初期値を作る工程が学習と区別されている。

## 5　学習する範囲と計算量が異なる例

| 研究 | 訓練で変えるもの | 元の成績との差や限界 |
|---|---|---|
| [LLM-QAT、表1](https://aclanthology.org/2024.findings-acl.26.pdf#page=5) | 元モデルの生成データを使い、出力スコアを自己蒸留。LLaMA-7Bの重み4・活性8・KV8ビット | 8課題平均は16ビット66.2、単純な丸め61.8、QAT 64.8。学習元データ不要でも[第3.4節](https://aclanthology.org/2024.findings-acl.26.pdf#page=7) の10万例の生成にA100を16枚で約2.5日、7Bの調整に8枚で約0.7日を要した |
| [EfficientQAT、表1](https://arxiv.org/pdf/2407.11062#page=6)・[実装](https://github.com/OpenGVLab/EfficientQAT) | 各ブロックでは全パラメータを更新し、モデル全体を通す段階では量子化用パラメータを調整 | Llama-2-70Bの2ビット・64個単位で5課題平均72.41→69.48。[A100 80 GB 1枚、41時間](https://arxiv.org/pdf/2407.11062#page=2) の条件。同じ設定の7Bは64.86→60.14 |
| [Reasoning-QAT、表3](https://arxiv.org/pdf/2601.14888#page=8) | PTQで初期化して高精度版から蒸留し、数学の問題で強化学習を追加。[第4.1節](https://arxiv.org/pdf/2601.14888#page=7) | Qwen3-0.6Bの5課題平均はBF16で41.10、3ビットGPTQで12.61、3ビットQATで31.67。2ビットQATは15.27。3ビットでもLiveCodeBenchは12.94→1.87 |
| [OnlineQAT、表1](https://arxiv.org/pdf/2610.09346#page=4) | 生徒自身が生成した文脈で教師を参照。Qwen3-1.7B、3ビットで同じ初期化から第2段階を比較 | 6課題平均はBF16で67.17、第1段階後52.02、固定文脈での蒸留53.67、自身で生成した文脈で57.28。2ビットでは初期18.12→32.52だが、IFEvalは33.20→32.49に低下 |

[OnlineQATの第4.1節](https://arxiv.org/pdf/2610.09346#page=3) では埋め込みと出力層は浮動小数点のまま。第1段階は4,096系列×2,048トークンを2エポック、第2段階は8 GPUで3ビット40ステップ、2ビット150ステップ。生徒の文脈を作る費用があり、蒸留の損失関数も変更しているため、ステップ数だけでは全体の効率を比較できない。

また、[BitNet b1.58 2B4T、第1〜2節](https://arxiv.org/pdf/2504.12285#page=2) は2B級を4兆トークンで当初から三値重みを使って学習した例。元の高精度チェックポイントを量子化して、そのモデルの予測を取り戻す手法とは比較の出発点が異なる。

## 確認した資料

論文・技術報告13件と公式モデルカード1件。前回の文献80件に対して追加11件、既出3件。既出分は本文の比較表まで確認した。モデル・タスク・推論方式の違う表同士はランキングにせず、同じ研究内の対照を示した。本文中の数表の参照先は論文が公開するPDFのページで、査読前の原稿も含む。数値は各著者の報告と、明記した単純換算に限る。今回のための再実験・学習は行っていない。

| 文献（原題を一次資料にリンク） | 前回80件との関係 | 確認箇所 |
|---|---|---|
| [LLM-Pruner: On the Structural Pruning of Large Language Models](https://arxiv.org/abs/2305.11627) | 追加 | 表1〜3・実装 |
| [ParetoQ: Improving Scaling Laws in Extremely Low-bit LLM Quantization](https://arxiv.org/abs/2502.02631) | 追加 | 第5.1節・表4、5・実装 |
| [EdgeRazor: A Lightweight Framework for Large Language Models via Mixed-Precision Quantization-Aware Distillation](https://arxiv.org/abs/2605.04062) | 追加 | 表1、2、10、14、18・付録D |
| [MobileLLM-Pro Technical Report](https://arxiv.org/abs/2511.06719) | 追加 | 第7.1節・表3、16、17・配布元 |
| [Quantization Meets Reasoning: Exploring and Mitigating Degradation of Low-Bit LLMs in Mathematical Reasoning](https://arxiv.org/abs/2505.11574) | 既出 | 第4.3〜4.4節・表2、9 |
| [Llama 3.2 Model Card](https://huggingface.co/meta-llama/Llama-3.2-1B-Instruct) | 追加 | 公式モデルカード・量子化手順・学習時間・指示調整版の表 |
| [Beyond 4 bits: Data-Centric Post-training Quantization and Recovery](https://arxiv.org/abs/2610.28537) | 既出 | 第4節・表3、25、26 |
| [大きなモデルは小さなモデルの良い教師となり得るか？ ―日本語算術タスクにおける検証―](https://www.anlp.jp/proceedings/annual_meeting/2026/pdf_dir/C8-7.pdf) | 追加 | 第3節・表1〜3・付録A〜D |
| [BitDistiller: Unleashing the Potential of Sub-4-Bit LLMs via Self-Distillation](https://aclanthology.org/2024.acl-long.7/) | 追加 | 表1、3、6、7・実装 |
| [LLM-QAT: Data-Free Quantization Aware Training for Large Language Models](https://arxiv.org/abs/2305.17888) | 既出 | Findings of ACL 2024版の表1・第3.4節 |
| [EfficientQAT: Efficient Quantization-Aware Training for Large Language Models](https://arxiv.org/abs/2407.11062) | 追加 | 表1・実装 |
| [What Makes Low-Bit Quantization-Aware Training Work for Reasoning LLMs? A Systematic Study](https://arxiv.org/abs/2601.14888) | 追加 | 第4.1節・表3 |
| [OnlineQAT: On-Policy Distillation for Ultra-Low-Bit Large Language Models](https://arxiv.org/abs/2610.09346) | 追加 | 第4節・表1 |
| [BitNet b1.58 2B4T Technical Report](https://arxiv.org/abs/2504.12285) | 追加 | 第1〜2節 |
