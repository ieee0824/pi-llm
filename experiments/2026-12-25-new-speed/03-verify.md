# 03　単一要求で複数トークンを確定する方法

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [文献表](papers.csv)

2026年12月25日 JST。2026年12月24日 UTC までに公開された論文から、[前回の投機生成調査](../2026-12-24-llm-speed-literature/02-speculative-decoding.md)・[接尾辞検索の調査](../2026-12-24-competitive-suffix.md)を含む既存の記録に未収録の25件を選んだ。対象は候補を安く作る方法、候補の数と検査費用を調整する方法、外れた候補から情報を回収する方法。既存モデルや進行中の検証には触れず、公開資料と既存記録を照合した。

**小型モデルでは、1回に確定できる個数が増えても遅くなる場合がある。** 例えば [EACL 2026 の小型モデル比較・表1](https://aclanthology.org/2026.eacl-long.255.pdf#page=5)では、Qwen2.5-1.5B が別の 0.5B モデルを使うと平均2.39個で通常生成の0.83倍。入力から続きを拾う PLD は平均1.70個で1.52倍だった。同じハードウェアでも、候補を作る費用とまとめて検査する費用が順位を変える。

## Pi Zero W の既存記録から分かる条件

[Qwen2.5-Coder-0.5B-Instruct の QW41 C での確認群](../2026-12-25-qwen-5tps.md#L125-L140)では、最初の予測を除いて423個を66.060670秒、1個平均156.17 ms。最初の予測を含む432個について、最尤・次点の ID と両スコアの FP32 ビットが一致した。以下の論文で報告される greedy の生成列一致は、次点 ID や両スコアのビット一致までは保証しない。

1回の検査で必ず1個、候補が当たればもう1個確定する単純な場合を考える。末尾での打ち切りを除き、追加の1個が当たる割合を p、候補作成・検査・状態更新を含む1回の平均経過時間を T ms とすると、継続生成は 1000 × (1 + p) / T token/s。10 token/s に達する条件は **T ≤ 100 × (1 + p) ms** となる。仮に T が156.17 ms のままでも p は56.17%以上必要で、T が200 ms を超えれば全候補が当たっても届かない。これは2個まで確定する場合の算術上の条件で、Pi が2位置を同じ時間で計算できるという測定結果ではない。

[既存の2位置検査の実測](../2026-12-25-qwen-10tps.md#L70-L73)では、C が4/58、Go が2/57の採択で、合計4.645522 token/s。最尤・次点 ID と両スコアは124件全てで一致した。C の内訳は本体が1組約188 ms、出力層が1位置35.85 ms。単純合計は1組約260 ms となり、全て採択しても約7.7 token/s に相当する。この構成では、候補の的中率だけで埋まらない差がある。

[既存の接頭辞だけを使った再生](../2026-12-25-qwen-10tps.md#L41-L42)では、調べた方式の範囲で、複数位置の検査も1位置と同じ費用と置いた短問の最高が 141/123＝1.146倍、C・Go が 122/116＝1.052倍、長い LRU が 511/318＝1.607倍。これらは確定個数から見た比率で、実時間の倍率ではない。リポジトリ内の既存コードを参照する場合や、編集前とほとんど同じ関数を出す場合とは、候補の供給源が異なる。以下の値を Sarashina や QW41 の予想速度には換算できない。

## 特に違いが見える3件

### 1　幅ごとの時間を測り、投機を止める選択も残す

[WebGPU の研究・§3.5、表2、§5](https://arxiv.org/pdf/2610.39761#page=5)では、読込時に候補木の大きさごとの所要時間を測り、最近の一致の長さから確定個数を予想する。1 ms あたりの確定個数が最大になる幅を選び、通常生成を続けた後もときどき幅を広げて推定を更新する。候補の見つけ方に加え、同じ候補でも端末次第で検査する数を変える点が新しい。

RTX PRO 5000 上の Qwen2.5-0.5B で、最大128個を生成する220問の1個あたりの時間は、毎回 CPU に戻すと4.59 ms、GPU 内で通常生成を繰り返すと2.13 ms、さらに投機を加えると1.44 ms。**同じ実行系に投機を加えた差は約1.48倍**。表の8.5倍は WebLLM の12.17 ms を基準とし、整数演算と CPU への読み戻し削減の効果も含む。統合 GPU の Llama-3.2-1B では、8ノード固定で22.59 ms から61.02 ms に悪化した。生成 ID は同じ W4A8 実行系で決定的に計算した greedy の列と一致した。Qwen の比較に使った重みは一般向けの Qwen2.5 Instruct 版で、QW41 の Coder 版とは異なる。

### 2　4ビットの0.3Bでも、採択長がほぼ同じ端末で倍率が変わる

[MNN-Pocket-0.3B・§5.3、表5–6](https://arxiv.org/pdf/2611.12311#page=14)は、本体と埋め込み・出力行列を共有する DFlash2 で1ブロックの候補を一度に作る。本体と候補モデルが INT4、ブロック長8、単一要求、greedy、最長256個の条件。候補モデルの訓練にはフル精度版の本体を使っている。

HumanEval の1回あたり平均採択長は iPad Pro M5 で5.73、Snapdragon 8 Gen 5 で5.72。ところが前者は435から895 token/s、**2.06倍**、後者は135から186 token/s、**1.38倍**。同じ Android でも MT-Bench では採択長3.49で135から119 token/s、**0.88倍**に下がった。小型の量子化済み本体でコードと会話の差を分けて読める。候補モデルは別途50万例で訓練しており、既存の QW41 ファイルだけでは同条件にならない。

### 3　外れた枝を、次の候補を作るための教師データにする

[Just-in-Time Speculative Decoding・§4、表1](https://arxiv.org/pdf/2612.35758#page=10)は、生成中に本体が返した内部表現から次の内部表現を予測するカーネルリッジ回帰を逐次更新する。採択した枝と棄却した枝の例を別々のキューに保管し、両方で候補の予測器を更新する。例えば候補の途中で変数名が外れたとき、外れた変数名の後ろの状態は、その変数名を仮定した場合の例として役立つ。確定した変数名が異なると、以降の KV は改めて計算する必要がある。

[表3の除去比較](https://arxiv.org/pdf/2612.35758#page=11)では、Qwen3-8B、深さ6、HumanEval で、棄却例を捨てると通常生成比2.05倍、含めると2.72倍。**同じ条件で棄却例を加えた差は約1.33倍**。別の Qwen3-0.6B では深さ8で3.04倍、1回4.74個を確定した。後者は H100 で最大59候補を扱う木、BF16、温度0.6、入力処理込みで、追加の1個も確定個数に含む。検査は標本分布を保存する方式。著者によると、単精度では1,000–2,000組の更新で逆行列計算が不安定になる。論文の実装は倍精度の行列を保持し、メモリ使用量は隠れ幅の二乗に比例する。短い出力では例が少ない。

論文の [§6.1](https://arxiv.org/pdf/2612.35758#page=8) と同じく保持する例の上限を隠れ幅の2倍と仮定すると、[Qwen2.5-Coder-0.5B の幅896](../../internal/qwen/model.go#L17-L24)では1,792例。上限まで使う場合、倍精度の正方行列1枚だけで 1,792 × 1,792 × 8 B ＝ **24.5 MiB** になる。[既存の4,096位置の BF16 KV](../2026-12-25-qwen-5tps.md#L156) は48 MiB。記録した入力・出力例や作業領域を含める前の容量比較である。

## コードの流用と精度の読み方

- [FastCoder の著者実装](https://github.com/whisperzqh/FastCoder/blob/main/evaluation/deveval_test.py#L145-L166)では採択済みの列を検索用の記録に追加する。共有コード、個々のリポジトリ、今の生成履歴が候補源になる。[EfficientEdit の著者実装](https://github.com/zhu-zhu-ding/EfficientEdit/blob/main/inference_example.py#L61-L83)が扱う編集前コードの再利用は、変更箇所が少ない編集問題で特に有利。初めて書く関数の生成倍率とは分けて読む。
- [RACER の著者実装](https://github.com/hkr04/RACER/blob/main/racer/automaton/src/automaton.cpp#L650-L693)では検索候補をまとめ、空いた枠をモデルの出力候補で補う。候補としての再利用なら最終判断を本体に残せる。以前の確率をそのまま正解として使えるのは、同一モデル・設定で接頭辞全体も同じ位置に限られる。
- **greedy 一致**は、本体が同じ接頭辞で選ぶ最尤 ID を順に確定すること。並列化で丸め順が変わると不一致が起きうる。**標本分布の保存**は、繰り返し抽出したときの出力分布の性質で、同じ乱数種での列一致を約束しない。**評価値の同等性**は Pass@1 などの集計結果に限られる。検査基準を緩めて採択数を増やすと、集計精度も下がる例がある。

## 一次資料25件

年は arXiv 初出年、会議論文のみのものは掲載年。改題前の CodeSwift と FastCoder、Reuse or Generate? と EfficientEdit はそれぞれ1件にまとめた。表の AR は論文内で対照にした通常の自己回帰生成。倍率は特記がなければ各論文の AR 比で、論文をまたいだ順位を示さない。採択個数や本体の呼び出し回数だけを比べた数値は、実時間と区別した。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2026 | [GPU-Resident Speculative Decoding for In-Browser LLM Inference with WebGPU](https://arxiv.org/pdf/2610.39761#page=5) | 重み4ビット・活性8ビットの決定的な小バッチ検査と、幅ごとの実測時間に基づく制御を併用。 | 表2・§5。Qwen2.5-0.5B、RTX PRO 5000 の GPU 内通常生成2.13→投機1.44 ms/個。GTX 1650 は4.22→3.75。 | 220問で同じ実行系の greedy 列と一致。幅8固定で2.7倍遅くなる統合 GPU の例もある。 |
| 2026 | [MNN-Pocket-0.3B Technical Report](https://arxiv.org/pdf/2611.12311#page=14) | 小型量子化モデルで候補生成を並列化し、埋め込みと出力行列を共有。 | §5.3 表6。MNN-INT4、候補も INT4、単一要求。HumanEval は M5 で2.06倍、8 Gen 5 で1.38倍。 | greedy。Android の会話は0.88倍。量子化前後の同一性やスコア一致は示さない。 |
| 2026 | [Just-in-Time Speculative Decoding](https://arxiv.org/pdf/2612.35758#page=10) | 採択例と棄却例を分けて保持し、生成中に回帰で候補を学ぶ。 | 表1・3。H100、HumanEval。Qwen3-0.6B は PLD 1.46倍、SAM-D 1.42倍、深さ8の本手法3.04倍。 | 温度0.6の標本分布を保存。幅広い候補木、倍精度の回帰行列、入力処理込みの評価。 |
| 2026 | [Towards Green Text Generation: Memory-Based Speculative Decoding](https://arxiv.org/pdf/2611.16714#page=5) | 直前4トークンに対応する次のトークンを CPU の辞書で引き、先頭候補だけは直前の出力スコアで先に照合。 | §3・表1–2。Mistral-7B、Mac の MPS、EU 法文。8個提案で KV キャッシュなし2.43倍、キャッシュあり1.16倍。後者の5個提案は1.26倍。 | greedy 判定でも FP16 丸め差により別実行との差が残る。辞書は最小145 MB、最大4.6 GB。 |
| 2025 | [Accelerating Mobile Language Model via Speculative Decoding and NPU-Coordinated Execution](https://arxiv.org/pdf/2510.15312#page=10) | 入力処理時のスコアで検索候補を評価し、棄却した末尾のうち確信度の高い部分を再提案する sd.npu。 | §4.3–4.4・図11。Android 3機種、Qwen2.5-0.5B など3モデル、4タスク。mllm の NPU 経路に対し1個あたり1.14–3.81倍高速。 | 本体で再検査。著者は個別の精度実験を省略。NPU 用実行グラフ等を含む総合効果。 |
| 2024 | [Lossless Acceleration of Large Language Model via Adaptive N-gram Parallel Decoding](https://arxiv.org/pdf/2404.08698#page=6) | ANPD は長い n-gram から短いものへ順に戻り、確定した語で表を更新する。 | 表1。HumanEval、例示なし、CodeLLaMA-7B、RTX 3090 1枚で3.5985倍。13B は4枚で3.6665倍。 | 最初の不一致で本体の出力を採用。並列検査の追加時間が小さい GPU が前提。 |
| 2024 | [Adaptive Draft-Verification for Efficient Large Language Model Decoding](https://arxiv.org/pdf/2407.12021#page=5) | ADED は直近の生成から三つ組の遷移を更新し、モンテカルロ木探索で候補を配分。 | 表1–2。Vicuna-7B、A6000、HumanEval、greedy。AR 25.49、REST 14.90、ADED 11.24 ms/個。 | MT-Bench の検索用データだけで574 MB。Pi Zero W の RAM 全量を上回る。 |
| 2026 | [Task-Centric Acceleration of Small-Language Models](https://arxiv.org/pdf/2602.24174#page=8) | TASC-spec は用途別コーパスと今の入力の n-gram を混合する。 | §6.2 表3。各タスク50例、混合係数0.75、ビーム幅1。EUR-LEX でコーパス単独1.49倍、混合2.17倍。 | 本体が検査。語彙を変更する TASC-ft とは別の比較。コード生成やスコア一致の報告ではない。 |
| 2024 | [PLD+: Accelerating LLM inference by leveraging Language Model Artifacts](https://arxiv.org/pdf/2412.01447#page=5) | 複数箇所に同じ語列がある場合、隠れ状態か注意の値でコピー元を順位付け。 | 表1。Vicuna-7B、A100、greedy、コード編集。PLD 2.43倍、注意を使う版3.69倍、隠れ状態版3.83倍。 | 本体の中間値を参照する費用がある。編集元を入力で与えている。 |
| 2025 | [LogitSpec: Accelerating Retrieval-based Speculative Decoding via Next Next Token Speculation](https://arxiv.org/pdf/2507.01449#page=7) | 次の確定語を除く上位候補を、さらに次の語を探すための検索キーにする。 | §4 式4・表1。Vicuna-7B、HumanEval、単一要求、温度0。PLD 1.65倍、LogitSpec 2.24倍、平均採択2.62個。 | 既存の上位2 ID から得られる代替語は1個。論文の複数候補と条件が異なる。 |
| 2026 | [RACER: Retrieval-Augmented Contextual Rapid Speculative Decoding](https://arxiv.org/pdf/2604.14885#page=6) | 検索した続きと、過去に出力スコアが高かった語のつながりを同じ木に入れ、余った枠を補う。 | 表1。Vicuna-7B、RTX 4090、CPU 20コア、単一要求、greedy、HumanEval。Token Recycling 2.17倍、RACER 2.29倍。 | 本体が検査。検索と木の構築を行う CPU の余力に依存。 |
| 2026 | [AdaPLD: Adaptive Retrieval and Reuse for Efficient Model-Free Speculative Decoding](https://arxiv.org/pdf/2606.05742#page=6) | 完全一致しない位置も隠れ状態の類似度で検索し、他の有望な続きを後の候補に残す。 | 表2。CodeEditorBench、温度0。Vicuna-33B は PLD+ 2.90倍、AdaPLD 3.10倍。7B は AdaPLD 2.00倍、LogitSpec 2.08倍。 | 類似は候補作成に限定。小さい本体では順位が逆転する。 |
| 2025 | [FastCoder: Accelerating Repository-level Code Generation via Efficient Retrieval and Verification](https://arxiv.org/pdf/2502.17139#page=8) | 共通コード・対象リポジトリ・今の生成列の3種類を検索し、重み付きの木にまとめる。 | 表I。DevEval、DeepSeek-Coder-1.3B、RTX 4090、単一要求、greedy。AR 20.00、REST 12.10、FastCoder 8.71 ms/個。 | 共通索引約0.9 GB、リポジトリ別60 KB–289 MB。最大64ノードの検査と CPU 28コアの条件。 |
| 2025 | [EfficientEdit: Accelerating Code Editing via Edit-Oriented Speculative Decoding](https://arxiv.org/pdf/2506.02780#page=8) | 元のコードを再利用する区間と新たに生成する区間を分ける。検査規則を固定した比較がある。 | 表II。CodeIF-Bench L2、Qwen2.5-Coder-32B と候補7B。greedy のまま元コード再利用を加えると1.77→6.93倍。Pass@1 は両方4.2。 | 別のエントロピー判定版は8.26倍、Pass@1 は4.5。判定も候補モデルも異なり、greedy 一致を主張できない。 |
| 2026 | [Native Draft Architectures for Speculative Decoding in the Coding Era](https://arxiv.org/pdf/2612.05048#page=6) | Spancast は再帰的な状態とマスク位置の並列予測を組み合わせる。採択数と遅延の逆転を示す。 | 表1。H100、Qwen3-8B、単一要求、greedy、HumanEval+。DFlash は9.12個で1.00 ms/個、Spancast は10.17個で1.13 ms/個。 | 専用の98.6M候補モデルが必要。採択が増えてもこの比較では遅い。 |
| 2026 | [PACER: Blockwise Pre-verification for Speculative Decoding with Adaptive Length](https://arxiv.org/pdf/2602.01274#page=7) | 軽い予測器で候補をブロック単位で先に評価し、伸ばすかを決める。 | 図3・表6。HumanEval、DeepSeek-Coder 1.3B が候補、33B が本体。通常の投機2.07倍、PACER 2.31倍。固定長の最適条件と比べ本体呼び出し3,047→2,368回。 | 予測器が判断するのは候補作成を続けるかどうか。最終判定には本体が必要。 |
| 2024 | [Draft Model Knows When to Stop: Self-Verification Speculative Decoding for Long-Form Generation](https://arxiv.org/pdf/2411.18462#page=6) | SVIP は候補モデルの出力エントロピーから提案を止める位置を決める。 | 表2。Vicuna-7B、MT-Bench、文脈4K で EAGLE-2 の1.24倍から併用時1.41倍。128では2.70倍から2.80倍。 | 候補モデルの分布を使う。上位2件だけではエントロピーを復元できない。 |
| 2026 | [SMART: When is it Actually Worth Expanding a Speculative Tree?](https://arxiv.org/pdf/2604.09731#page=13) | 候補木に枝を増やしたときの追加採択数と追加費用を、現在の木全体の効率と比べる。 | 表3。RTX Pro 6000、画像を含む3タスク平均。MSD に追加するとバッチ32は0.82→1.39倍、バッチ1は2.20→2.17倍。 | 検査規則を維持。多要求での改善は単一要求では逆転。テキスト専用モデルの数値でもない。 |
| 2026 | [SplitVerify: CPU-GPU Speculative Verification for Exact Long-Context Decoding](https://arxiv.org/pdf/2611.39543#page=7) | 長い KV を CPU と GPU に分け、複数候補のクエリで同じ KV を一緒に読む。 | 表4・§7.2。Llama-3.1-8B、PG-19、128K、H100 を23.8 GiB に制限、CPU 64コア。候補作成と検査を重ねた SD+Offload 比で decode 1.87倍、準備込み1.42倍、入力処理込み1.14倍。 | 全 KV を使う検査。分割集約での FP32 ビット一致は未保証。ホストと GPU の別メモリを前提とする。 |
| 2026 | [Understanding Target Probability Reuse in Speculative Decoding](https://arxiv.org/pdf/2610.29210#page=7) | 接頭辞全体が一致する木の根で本体の確率を取得し、候補の順位付けに使える範囲を切り分ける。 | 表5。Qwen3-8B、greedy、出力上限1,024で最初の256個以降。候補側の順位付け比で期待採択数が予算8で22.6%、59で7.6%増加。 | 根の評価にも費用がある。数値は実時間の短縮率ではない。他の接頭辞に対応する確率を直接採用できない。 |
| 2026 | [ReTrace: Rejected-Trajectory Conditioning for Speculative Decoding](https://arxiv.org/pdf/2608.29748#page=7) | ReTrace は棄却された候補モデル側の隠れ状態を、本体の訂正情報を基に選択して次の提案に使う。 | 表2。Qwen3-4B、HumanEval、温度0、幅16。DFlash 4.15倍、ReTrace 4.27倍。 | 再利用は提案側に限定。修正後の本体の KV は別に必要。 |
| 2026 | [ReAnchor: Reusing Rejected Verifier States for Diffusion Drafting](https://arxiv.org/pdf/2610.26531#page=6) | ReAnchor は棄却された本体側の隠れ状態を位置合わせし、訓練済み DFlash の追加提案に使う。 | 表2・§4.2。H100、単一要求、4本体×8タスク。温度0では DFlash 比で速度が平均13.4%向上。温度1では平均6.9%。 | 温度1で速くなったのは32条件中27条件。誤った枝の状態で正しい履歴の KV を置き換えない。 |
| 2026 | [DEdit: Iterative Draft Editing for Speculative Decoding](https://arxiv.org/pdf/2609.38510#page=6) | 本体に送る前に候補ブロックを双方向の情報を使って2回編集し直す。 | 表1。Qwen3-4B、H100、単一要求、greedy、7評価の単純平均。DFlash 4.81倍、Domino 5.30倍、DEdit P3 5.72倍。 | 比較手法の幅16に対し DEdit は幅32で継続学習済み。編集回数だけの効果とは言えない。 |
| 2026 | [Revisiting Lossy Verification in Speculative Decoding: Mechanisms, Trade-offs, and Failure Modes](https://arxiv.org/pdf/2607.26627#page=6) | 検査を緩めた場合、採択数と正答率が逆向きに動く例を分離。 | §4.2 表2。判定器の訓練データを GSM8K 対 LiveCodeBench で9対1から1対9に変えると、MBPP+ の4閾値平均で1回の採択数5.82→8.34、Pass@1 は76.72→57.87。 | 分布を変える検査。採択数は速度ではなく、精度を保つ手法には数えられない。 |
| 2026 | [An Empirical Study of Speculative Decoding for Small Language Models](https://aclanthology.org/2026.eacl-long.255.pdf#page=5) | 小型本体で、候補を多く通せる別モデルが安い検索に負ける条件を同じ実行系で比較。 | 表1。A5500、FP16、Qwen2.5-1.5B、単一要求、SpecBench 6タスク、3回。外部0.5B は0.83±0.02倍、PLD は1.52±0.02倍、EAGLE-2 は1.70倍。 | greedy 条件。外部モデルとのサイズ差や訓練の有無に依存し、Pi の0.5B本体とは異なる。 |
