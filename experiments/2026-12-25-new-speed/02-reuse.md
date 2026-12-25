# 02　前の計算をどこまで使い回せるか

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [文献表](papers.csv)

2026年12月25日 JST。対象は自己回帰型LLMの中間表現、FFN、層の実行判断。転用できる範囲を明確にするため、拡散言語モデルからも1件を含めた。[前回の活性と深さの調査](../2026-12-24-llm-speed-literature/03-sparsity-depth.md)にあるCATS、TEAL、SkipDecode等と、今回見つけた手法の差を調べた。計算例の根拠は公開論文とこのリポジトリの実装・既存記録であり、Piで追加の計測はしていない。

**再利用の価値が大きいのは、入力が近いと分かった時点で、重い行列を読み始めずに済む場合。** 同じIDに対して必ず同じ値が得られる範囲は狭い。深い層では前後の文脈に応じて値が変わるので、近似してよいかが論文ごとに異なる。

## Pi Zero Wで何の読み込みを省けるか

[Qwen2.5-Coder-0.5B-InstructのQW41](../../internal/qwen/model.go#L17-L30)は隠れ幅896、FFN幅4,864、24層。元の4ビット重み32個とFP32倍率1個で20 B。[各層にあるgate、up、downの3行列](../../internal/qwen/model.go#L85-L90)だけで、1層あたり 3 × 896 × 4,864 × 20 / 32 ＝ **8,171,520 B**。24層で196,116,480 B、[モデル全体309,012,032 B](../2026-12-25-qwen-10tps.md#L29)の約63.5%に相当する。

どのタイミングで不要と判断したかが効く。全行列を1回ずつ読み、対象部分だけを完全に省けると仮定した場合の、1回の継続生成に相当する重みデータ量を下に示す。

| 判断ができる時点 | 対象に残る行列 | 24層で対象の半分を省いた場合 |
|---|---|---:|
| attentionの出力を得た直後 | gate・up・down | 98,058,240 B |
| gateの全出力を得た後 | up・down | 65,372,160 B |
| gateとupの積を得た後 | down | 32,686,080 B |

いずれも独立した仮定で、足し合わせない。行・列の選択に使う表の費用や、散らばった読み出し、32個の重みに共通な倍率の読み出し、先読みは未算入。[現行の実行経路](../../ja/sarashina/src/qwen/net.rs#L434-L455)にはgateとupをまとめる処理があり、gateを見てから判断する費用は無視できない。[旧計測](../2026-12-25-qwen-5tps.md#L95)でも、GPUと重ねたCPUの処理が32.69から23.51 msへ短くなった一方、GPU待ちは94.41から103.70 msに延びた。表の数字を速度向上率には換算できない。

[Sarashinaの4ビット＋rANS](../../ja/sarashina/README.md#L11-L15)では、使うタイルを順次復号する版と、起動時にGPU向けの4ビット表を一度作る版がある。前者は[フレーム単位の復号](../../ja/sarashina/src/sfm.rs#L1)を丸ごと省ける場合と、同じフレーム内の一部だけを使う場合で費用が違う。後者は生成のたびにrANSを復号する費用がそもそもない。上のQW41のバイト数はどちらにも流用できない。

## 3件を詳しく読む

### 1　LaCacheから分かる、同じトークンIDで共有できる境界

[LaCache §3.3と表3](https://arxiv.org/pdf/2607.16339#page=4)は、拡散言語モデルで同じブロックを復元する間にIDも位置も変わらないトークンに着目した。最初の層のattentionまでに行う埋め込み、正規化、QKV射影、位置回転を再利用する。第1層のattention内部でも、不変な領域の集計値を再利用する。これらのキャッシュを全て使い、FP8を使わなかったとき、GSM8Kでは10.59秒から10.54秒、HumanEvalでは13.4秒から13.0秒だった。表題の「Exact」が適用されるのは不変な計算の再利用部分である。

QW41に読み替えると、[最初の射影](../../ja/sarashina/src/qwen/net.rs#L395-L430)までの入力はIDとモデルで決まる。異なる位置で同じIDが再登場した場合も、同じ計算経路と精度で得た**位置回転前**のQKVなら共有できる。[位置に応じて変わる回転](../../ja/sarashina/src/qwen/net.rs#L120-L154)や、履歴を読んだ後のFFNはこの範囲に入らない。これは本リポジトリの数式からの帰結で、原論文がQW41を測った結果ではない。

- 出力をFP32で残す場合、1 ID当たり (896＋2 × 128) × 4 ＝ 4,608 B。256 IDなら1,179,648 B、全151,936 IDなら700,121,088 B。索引は別。
- 省ける最初のQKVの重みは、ヒット時でも 1,152 × 896 × 20 / 32 ＝ 645,120 B、モデル全体の約0.21%。2層目以降は入力が文脈に依存するため、全24層分に拡大できない。別の入力数を処理するカーネルの丸めが同じかどうかも別問題になる。

### 2　MLP Cacheは近い入力に対する小さな関数を保存する

[MLP Cacheの表3・4](https://arxiv.org/pdf/2612.02874#page=8)は、既存のQwen3.5-9Bを固定したまま、入力領域ごとの小さな予測器を作る。過去の出力ベクトルをそのまま使い回す方法と違い、現在の入力から出力を近似する。評価はマルチモーダルのMME-Coarse、キャッシュ対象28層、バッチ1での継続生成。表の数値は1トークン当たりのミリ秒。

| 構成 | 表なし ms/個 | 小さい表（1 GiB/層） | 大きい表（4 GiB/層） |
|---|---:|---:|---:|
| M5 Pro、BF16 | 60.60 | 50.66 | 43.83 |
| M5 Pro、4ビット | 21.18 | 20.54 | 18.94 |
| A100、BF16 | 16.19 | 14.85 | 14.02 |
| A100、GPTQ W4A16 | 9.41 | 9.76 | 9.44 |

M5 Proの4ビット版で小さい表は、SSD上の表に対してウォームアップ後1.2 GiBをメモリに保持した。1個当たりは短縮したものの、初回までが211.5から216.2 ms、全体が232.7から236.7 msへ延びた。大きい表では8.1 GiBを保持し、正答率は91.25%から87.92%へ低下。A100のGPTQでは両方の表で継続生成まで遅くなる。著者は全検索を意図的に外した場合の時間も計り、**ヒットで省けた時間の合計が、ヒットしない場合にも発生する固定費を超えるか**を切り分けている。量子化済みの1件生成でこの点は重要になる。

### 3　DiffSkipはattentionで生じた変化からFFNの要否を予測する

[DiffSkip §3・表1・2](https://aclanthology.org/2025.findings-acl.377.pdf#page=3)は、attentionを通す前と後の隠れ状態の差を利用する。次のFFNの出力を計算する前に、軽い判定器がトークンごとに通すかを選び、省いた場合は補正用の小さなネットワークを通す。attentionを計算するので、層ごと省いた場合に生じるKVの欠損を避けられる。以降の値は近似であり、元モデルと生成が一致する保証はない。

Llama-3-8B-Instructでタスクごとに目標省略数に合わせた設定を選ぶと、8個省略時の平均性能維持率は91.3%。一方、同じペナルティで評価した表2では、GSM8Kは平均9.6個を省き67.9から57.2へ低下し、XSumでは5.1個を省き12.2から12.8に上がった。学習で凍結するのは本体で、判定器と補正器の学習は必要。省いた個数は所要時間の測定値と異なる。

## 「省ける」と「速くなる」を区別する手がかり

- **直前のトークンとの差だけ更新する研究**では、[LoRA-Dropの§IIIと付録A](https://arxiv.org/pdf/2601.02569#page=4)が分かりやすい。対象層の直前の出力を残し、現在の入力に応じた低ランクの補正を加える。周期的に元の層を実行するが、省略した時点の過去のKVや既に出力した語を全て復元したとはいえない。§IIIの説明には全層を使う周期が `k` と `k+1` の両方で現れ、付録も記号を使い分けている。表IIIで `k=1` でも速度差が出るため、表の `k` はそのまま記し、実行した層数への逆算は避けた。
- **モデルの大きさが近い比較**では、[LayerRoute §3.4と表1〜2](https://arxiv.org/html/2609.13682v1)がQwen2.5-0.5B-Instructの中間9層を省略候補にした。これらの層には初めから省略に有利なバイアスを設定している。全シードで同じ9層が候補になっても、どのトークンでも9層を省けたことや、Coder版で自発的に同じ9層が選ばれることを意味しない。実時間の平均は1.04倍だった。
- **一つのタスクの正答率だけでは判別できない例**は[Continual LLM Upcyclingの表2](https://arxiv.org/pdf/2606.10722#page=6)。コード生成でもMBPPでは同点、LiveCodeBenchでは7.5ポイント差がある。[手元のQW41で重みを1%枝刈りした別の記録](../2026-12-24-qwen-fmatrix.md#L110)でも、正答は1,559から1,562へ増えた一方、最有力候補は3,072位置中58位置で変わった。今回調べた近似法で、手元の4ビット版と同一の出力を保証しているものは見当たらない。

## 追加文献19件

年は原則としてarXiv初出年。SPONの[ICML採録版](https://proceedings.mlr.press/v306/xu26bw.html)は題名の一部が「Activation Sparsity」に変わったため、同じ1件として扱った。速度・正答率は各論文の報告で、別の論文の倍率どうしは比較していない。PPLは低いほどよい。TTFTは最初のトークンまで、TPOTは継続生成の1トークン当たりの時間を表す。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2026 | [MLP Cache: A Post-Hoc Memory-Compute Trade-off for Transformer Inference](https://arxiv.org/pdf/2612.02874#page=8) | 入力の近傍ごとにFFNの近似関数を保存。全件ミス時の固定費も分離。 | 表3・4、Qwen3.5-9B、バッチ1、小さい表でM5 Proの4ビット版は21.18→20.54 ms、A100のGPTQは9.41→9.76 ms。 | M5では小さい表でも1.2 GiBが常駐。継続生成の短縮とリクエスト全体の短縮が逆転する。 |
| 2025 | [LLMCache: Layer-Wise Caching Strategies for Accelerated Reuse in Transformer Inference](https://arxiv.org/pdf/2512.16843#page=4) | 入力の特徴が近い別のリクエストからも層の出力を検索する。 | 表I、GPT-2 small、A100、バッチ1、長さ128。キャッシュなし304.8、KVのみ177.3、提案法112.5 ms。 | 近似照合でヒットする入力が前提。同一リクエストの隣接トークンだけで同じ短縮が得られるとはいえない。 |
| 2026 | [LoRA-Drop: Temporal LoRA Decoding for Efficient LLM Inference](https://arxiv.org/pdf/2601.02569#page=6) | 直前の同じ層の出力に低ランクの更新を加え、定期的に全層を通す。 | 表I・III・IV、Qwen2.5-7B、対象50%、k=3。著者報告1.73倍、HumanEval 39.5→39.3。別指標の1トークン中央値は12.5→8.2 ms。 | 学習済みの補正が必要。時間の比と論文の倍率は同じ数値にならず、周期の表記にも揺れがある。 |
| 2026 | [LaCache: Exact Caching and Precision-Adaptive Inference for Diffusion Large Language Models](https://arxiv.org/pdf/2607.16339#page=7) | 拡散の反復間でIDと位置が不変な最初の射影を正確に再利用し、FP8の効果と分離。 | 表3、HumanEval、0-shot。元13.4秒、キャッシュのみ13.0秒、FP8併用12.18秒。 | 自己回帰型の異なる位置では位置回転の前まで。深い層では履歴が異なる。 |
| 2025 | [R-Sparse: Rank-Aware Activation Sparsity for Efficient LLM Inference](https://arxiv.org/pdf/2504.19449#page=9) | 大きな活性は元の重みで計算し、小さな活性の寄与を低ランク行列で補う。 | 図6、A6000の専用Triton実装で50%を疎にし、Llama-2-7BとLlama-3-8Bの生成速度が最大42%・40%向上。表2のGPTQ INT4併用時は4課題平均67.32→65.76。 | 図6の速度は表2の4ビット条件で確認された値とは限らない。補正行列の読出しが加わる。 |
| 2025 | [Resting Neurons, Active Insights: Robustifying Activation Pruning in LLMs via Spontaneity](https://arxiv.org/pdf/2512.12744#page=4) | SPONは切り捨てた活性の影響を入力に依存しない学習済みバイアスに吸収する。 | 表1、Llama3-8B、WikiTextのPPL。元6.75、50%を疎にしたTEAL 8.34、同率のSPON 7.83。 | 元のPPLには戻らない。§3.6の最大1.6倍はTEALによる効果を含む。 |
| 2026 | [SGA-Sparse: Training Native SwiGLU Gates for Activation-Sparse and Low-Bit LLMs](https://arxiv.org/pdf/2611.11223#page=7) | SwiGLUのgateそのものを選択器に育てる。図2では追加学習前のLlama-3.2-3B、85%省略でupによる選択がgateを9.8ポイント上回る。 | 表3、Llama-3.2-1B、75%省略、4ビット。350億トークン学習後のGPTQはPPL 13.0、平均正答率54.1。最後の50億を量子化対応学習にすると12.6、54.9。 | 元モデルを改変する。4ビットの品質比較だけでは生成速度は分からない。 |
| 2026 | [Continual LLM Upcycling: A Predictor-Gated Bank-Wise Sparsity Training Recipe for Dense-to-Sparse LLMs](https://arxiv.org/pdf/2606.10722#page=6) | 専用の予測器でFFNの64チャネルごとに16個を先に選び、読み出しの偏りを抑える。 | 表2、自前学習のQwen2.5系8B。通常版から疎な版へ、MBPP 72.6→72.6、LiveCodeBench 34.4→26.9。 | §3.4の実装はgateとupの全出力を計算してからマスクを掛ける。16/64は4倍速を意味しない。 |
| 2026 | [Sparse Inter-Layer Dependencies of Transformer FFN Neurons](https://arxiv.org/pdf/2607.11990#page=8) | 下流ニューロンごとに、重みの向きと活性分散を使って依存する上流の成分を選ぶ。 | §5.3・図4、幅896、FFN幅4,864のQwen2.5-0.5B。選外を平均値に置くと、残す割合25〜15%付近でPPL悪化が加速し、分散だけで選んだ場合との差が縮む。 | 論文のsparsity levelは残した割合。解釈のための介入であり、出力ごとに異なる入力を読む時間は未評価。 |
| 2024 | [Activation Sparsity Opportunities for Compressing General Large Language Models](https://arxiv.org/pdf/2412.12178#page=6) | 類似プロンプト間で、活性の大きい場所のパターンを共有できるか調べた。 | 表II、Llama-3-8Bの第1層、入力類似度70%。12例中9例でパターン一致率100%、残りは53%か57%。 | 同じ位置が活性化しても値の一致は保証されない。類似した別入力と連続生成の違いもある。 |
| 2026 | [LayerRoute: Adaptive Layer-Skipping with LoRA-Preserved Quality for Efficient LLM Inference](https://arxiv.org/html/2609.13682v1) | 層を実行するか二値で決める判定器と、attentionを補正するLoRAを同時に学習する。 | §4と表1〜3、Qwen2.5-0.5B-Instruct、10シード、各100件。学習後に全判定を実行側に固定した場合に比べ実時間で1.02〜1.06倍。 | PPLの比較は元モデルに対して行われ、LoRAの効果も含む。Coder版のコード生成品質は未確認。 |
| 2026 | [A Rigor-Matched Audit of Periodic-Step Layer Skipping for Efficient LLM Inference: ConfLayers versus SWIFT, with a Supplemental Analysis of Trained Routing Alternatives](https://arxiv.org/html/2608.28846v1) | 周期的に層を省くときの選択時間と推論時間を切り分け、学習済みの経路選択とも比較。 | 表4、Qwen2.5-0.5B、GSM8K各100件、3シード。LayerRoute 1.08倍、正答率13.7%。LayerDrop 1.30倍、1.0%。 | 表3のCNN-DM、0.5B、ConfLayersは推論のみ10,889 msが総時間10,231.4 msを超える。時間内訳の解釈を保留。 |
| 2024 | [FiRST: Finetuning Router-Selective Transformers for Input-Adaptive Latency Reduction](https://arxiv.org/pdf/2410.12513#page=8) | 入力ごとに生成中を通して使う層の集合を決め、毎トークンの判定を避ける。 | 表1・4、Llama-3-8B、英独翻訳、層の15%を省略。LoRAを学習した全層版に比べTPOTは0.90倍、COMETは93.00→82.14。 | 判定器の後にLoRAを学習。生成途中で重要な層が変わっても選択は固定。 |
| 2025 | [What Layers When: Learning to Skip Compute in LLMs with Residual Gates](https://arxiv.org/pdf/2510.13876#page=5) | GateSkipでは残差に掛ける係数を学習し、attentionとFFNを別々に省略する。 | 表1、Llama-3.2-1B、CommonsenseQAとGSM8Kの生成評価平均。通常版30.97、GateSkipで削減0%は23.53、15%は22.14。 | 省略を無効にしても学習方法で差が出る。所定の削減率でのスコアは補間値で、実測の時間短縮率ではない。 |
| 2025 | [DiffSkip: Differential Layer Skipping in Large Language Models](https://aclanthology.org/2025.findings-acl.377.pdf#page=6) | attentionによる変化からFFNを読む前に判定し、実行しない場合は小さな補正器を使う。 | 表2、Llama-3-8B-Instruct、同一ペナルティ。GSM8Kは平均9.6個省き67.9→57.2、XSumは5.1個省き12.2→12.8。 | 省略数は入力やタスクで変動。既存のモデルを固定しても判定器と補正器の学習が要る。 |
| 2024 | [FFN-SkipLLM: A Hidden Gem for Autoregressive Decoding with Adaptive Feed Forward Skipping](https://arxiv.org/pdf/2404.03865#page=6) | 中間層でFFN前後のコサイン類似度を追い、以降のFFNを省く。attentionは残す。 | 表3、FreebaseQA、約25%省略。全層79.02%、ランダム省略49.22%、提案法78.09%。 | 判定材料を得たFFN自体は既に計算済み。知識問題での近いスコアからコード生成の一致は言えない。 |
| 2024 | [Accelerating Inference in Large Language Models with a Unified Layer Skipping Strategy](https://arxiv.org/pdf/2404.06954#page=8) | 系列に共通の固定した省略パターンを選び、実行順序がトークンごとに変わる費用を抑える。 | 表4、A100、BLOOMZ-7B、WMT2022、バッチ1、ビーム幅4。目標2倍に対して51→90トークン/秒、BLEU 23.81→21.23。 | ビーム探索を用いる翻訳での結果。単一候補の生成では演算量とメモリの関係が変わる。 |
| 2025 | [AdaSkip: Adaptive Sublayer Skipping for Accelerating Long-Context LLM Inference](https://arxiv.org/pdf/2501.02336#page=6) | attentionとFFNを別々に評価し、入力処理と生成時の類似度で省く部分を変える。 | 表3、Llama-3.1-8B-128k、目標8サブ層省略。生成は1.15倍、ROUGE-LはGovReport 34.2→30.9、MultiNews 25.8→24.0。 | 両タスクの平均入力が8千トークンを超え、QW41の上限4,096より長い。 |
| 2026 | [Probe and Skip: Self-Predictive Token Skipping for Efficient Long-Context LLM Inference](https://arxiv.org/pdf/2601.13155#page=6) | SPTSでは低ランクの予測器でFFNによる変化を見積もり、attentionとは別にトークンを選ぶ。 | 表1、Qwen2.5-7B-Instruct、A800、9〜24層。TTFTは1.36倍に高速化、LongBench平均47.76→47.50、RepoBench-P 66.84→65.47。 | 長い入力の処理が対象。継続生成の時間や、コード補完の一致を保証する結果ではない。 |
