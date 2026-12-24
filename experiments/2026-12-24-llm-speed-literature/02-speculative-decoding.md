# 02　1回の検証で何トークン確定できるか

2026-12-24 JST。Pi Zero WでSarashina2.2 0.5Bを1系列ずつ生成する場合を中心に、投機的デコード、入力からのコピー、複数トークン予測、早期退出、木の検証を調べた。年は原則として初版の公開年。原論文の報告、リポジトリ内の既存測定、そこからの試算を分けた。新規実験・ビルドは行っていない。

**最初の候補は、入力か確定済み出力の続きを1個または3個だけ借り、2位置または4位置をまとめて貪欲照合する方式。** 最初に知りたいのは、候補が全部当たったと仮定してさえ、全位置で出力射影する費用を取り戻せるか。ここで負ける幅は候補器を工夫しても救えない。日本語の自由回答でコピー元が見つからないときは、通常の1位置生成を維持する。

## 現状と、速度を決める量

- [通常経路](../../ja/sarashina/src/net.rs#L542-L598)は1系列の連続位置を最大16個までまとめて24層に通す。[出力語彙](../../ja/sarashina/src/lib.rs#L14-L18)は102,400。最後の区間だけ、**最後の1位置**を正規化して全語彙に射影する。直前の15位置が正しかったかは返ってこない。16位置という入力上限を、16並列の検証器や16リクエストの同時処理として数えられない。
- [USB生成ループ](../../ja/sarashina/src/usb.rs#L388-L482)は貪欲選択で上位2 IDと生スコアのビット列を返す。次の入力となるのは選んだ1 ID。[既存のprefix再利用](../../ja/sarashina/src/prefix.rs#L29-L61)は同じセッションとモードの入力部分だけを保存する。文字列が似ていれば候補を提案する仕組みと、入力の先頭が一致した分だけKVを再利用する仕組みは独立している。
- [実機Yの既存比較](../2026-12-24-sarashina-y-bottleneck.md#L77-L94)では7入力と2,041入力で同じ出力の2〜6個目を比べて、1個当たり381.72 msと4,030.17 ms。うち注意計算は約42.33 msと3,690.47 ms、残りは339.40 msと339.70 ms。長問は「猫。」を繰り返した後に同じ首都の質問を置いたもの。入力の反復数は、回答で正しくコピーできる数を示さない。これは後述の高速化版が入る前の測定。
- [既存の初見長文](../2026-12-24-sarashina-kv2048-ram.md#L87-L94)は2,047入力・1出力で2,749.576秒、同文再送は2,046位置を再利用して4.070秒。以下の案は1個目を出してから動く。1出力だけの呼び出しでは節約はゼロ。対話では最初の出力まで、2個目以降、全体の3つを別に測る。

### どこで損益が分かれるか

1回に提案する長さを K、対象モデルに通す位置数を m = K+1、先頭から連続して採れた候補数を r とする。打ち切りやEOSがなければ、対象モデル自身が確定する訂正または次の1個を含め、確定数 C = 1+r。途中に誤りがあれば、その後に偶然正解と同じIDがあっても数えない。

- 平均確定数は E[C] = 1 + Σ（i = 1…K）Pr(r ≥ i)。各段階で直前までの一致を条件とした確率を一律 α と仮定したときだけ 1 + α + … + αᴷ になる。実用上は r のヒストグラムと「候補なし」の頻度を見る。
- 一巡の時間は検索、候補生成、対象モデルの m 位置の検証、上位選択、KVの修正、同期・送信の合計。重ねて動かす処理は重複計上しない。長さが変わる実測では、同じ確定列を逐次生成した時間の総和を、空振りや通常経路も含めた提案方式の総時間で割る。候補の採用率だけでは速度を判定できない。
- 1位置の時間を T₁ としてほぼ一定なら、一巡の費用が E[C] × T₁ 未満で得をする。例えば K=3、α=0.50 / 0.75 / 0.90 なら上限は 1.875 / 2.734 / 3.439 倍。既存Yの短文381.72 msを仮に使うと、α=0.75で全費用を約1,044 ms未満に抑える必要がある。**これは許容時間の例で、検証器の実測値ではない。**

より新しい[実機の1層比較](../2026-12-24-sarashina-k8v7-fast/board-check.txt#L14-L15)では、終端2,047位置、各6対の高速版で注意計算の1位置112.595 ms、16位置1,443.335 ms。後者は前者の約12.82倍。終端を固定した概算では、注意計算単独で元を取るのに16位置照合から平均12.82個超を確定する必要がある。仮に一様な条件付き採用率なら約97%が要る。全採用でもこの部分の倍率は約1.25倍。実際の逐次16回は参照長が少しずつ違ううえ、線形層の重み共有、全位置の出力射影、検索を含まない。**全体の上限でも、2・4位置に対する予測でもない。** [同じ記録](../2026-12-24-sarashina-k8v7-fast.md#L100-L114)でQEMUと実機の16位置の傾向が異なることも、Piで測り直す理由になる。

## 正しさを三つに分ける

| 比較の基準 | 条件 | 破綻する例 |
|---|---|---|
| 貪欲列の一致 | 各候補を対象モデルの同じ接頭辞のargmaxと比較し、最初の不一致を対象側のIDに置換。全一致なら末尾でもう1個採る | 同点を別の順で選ぶ、丸めの違いで順位が入れ替わる。IDが合ってもUSBの第2候補やスコアが違うことがある |
| サンプリング分布の一致 | 対象を p、候補を q とし、候補 d を min(1, p(d)/q(d)) で採用。棄却時は正部分 max(p−q, 0) を正規化して引き直す。制約、温度、top-p適用後の実際の分布を使う | 乱数の消費順、演算精度が異なれば同じseedでも列は異なりうる。木では提案順や条件付き分布も扱う必要がある |
| 品質を指標で許容 | 近い順位なら採用、確信の高い早期退出だけで確定、元の本体も再学習する、など | 文章評価の差が小さくても元のモデルとのID一致・確率分布同一は導けない。再学習後の本体に対する厳密検証は別途可能 |

決め打ちのコピー候補は q が1点に集中した場合に相当する。対象分布から直接引いて候補と同じなら先へ進み、異なれば引いたIDで打ち切る方法も使える。Piの現状は第1行。貪欲一致を守るだけなら候補生成器を近似してもよいが、検証側まで近似すると比較対象が変わる。以下の「厳密」は各論文の対象モデルと検証規則に対する性質で、Piのビット一致を保証する語ではない。

## 1　基礎、受理規則、候補長の調整

| # | 年 | 原典 | 仕組み、測定条件、限界 |
|---|---|---|---|
| 01 | 2018 | [Blockwise Parallel Decoding for Deep Autoregressive Models](https://arxiv.org/pdf/1811.03115) | §3で複数位置を提案し、対象モデルが並列に照合して最長一致部分を確定。§4の緩和規則は別扱い。p.9の翻訳例では蒸留Transformerの貪欲BLEU 29.11に対し k=8 で27.88、3.31倍。この倍率を完全一致の根拠には使えない。 |
| 02 | 2022 | [Fast Inference from Transformers via Speculative Decoding](https://arxiv.org/pdf/2211.17192#page=6) | Algorithm 1と表2。TPU v4×1、バッチ1、T5-XXL 11Bの英独翻訳。T5-Small、K=7で貪欲 α=.75、3.4倍。温度1は α=.62、2.6倍。より大きなT5-Largeは貪欲で α=.82まで上がるのに1.7倍。候補生成の費用が逆転要因。 |
| 03 | 2023 | [Accelerating Large Language Model Decoding with Speculative Sampling](https://arxiv.org/pdf/2302.01318#page=6) | 表1。Chinchilla 70B、16 TPU v4の構成、バッチ1、K=4。XSum貪欲14.1→7.00 ms/個、HumanEval 100-shot、top-p=.95、温度.8で14.1→5.73 ms/個。棄却時に分布の差分から再抽選する。貪欲照合でも演算精度による差に注意。 |
| 04 | 2024 | [Dynamic Speculation Lookahead Accelerates Speculative Decoding of Large Language Models](https://arxiv.org/pdf/2405.04304) | DISCOは候補を出すたびに小型分類器で継続を判定。4データセットで最良の固定長からさらに平均10%改善との報告。Piでは分類器の再学習より先に、接尾辞長と直近の一致数による打ち切りを比較する価値がある。 |

第02報と第03報が共有する要点は、候補の質と費用を同時に扱うこと。第02報の表3にある固定unigram・bigram分布の英独翻訳の採用率は貪欲で約.08・.20。入力に出てきた固有名詞を接尾辞で探して続きごとコピーする次節の方法とは条件が異なる。

## 2　学習不要の候補作成、入力と履歴の利用

[Prompt Lookup Decodingの原実装](https://github.com/apoorvumang/prompt-lookup-decoding)は論文数に含めていない。既知のID列の末尾と同じ n-gram を過去から探し、直後のIDを候補として返す。原実装の例は最長3-gram、最大10候補。[Transformersの候補作成](https://github.com/huggingface/transformers/blob/main/src/transformers/generation/candidate_generator.py#L946-L1055)と[受理・キャッシュの短縮処理](https://github.com/huggingface/transformers/blob/main/src/transformers/generation/utils.py#L3816-L3874)、[llama.cppの各種ngram方式](https://github.com/ggml-org/llama.cpp/blob/master/docs/speculative.md#L157-L233)も比較先になる。上限2,048なら、索引を常駐させず既存のID配列を後ろから走査する実装を最初の比較先にできる。

| # | 年 | 原典 | 候補源、費用、反例 |
|---|---|---|---|
| 05 | 2023 | [Inference with Reference: Lossless Acceleration of Large Language Models](https://arxiv.org/pdf/2304.04487#page=6) | LLMAは検索文書や既存の参照文を使い、対応する続きだけを照合。表3、V100 32 GB×1、LLaMA 7B FP16、検索補強の100件を3回測った合計時間の平均で511.2→206.0秒、2.48倍。回答が参照を言い換えると連続一致が途切れる。 |
| 06 | 2023 | [REST: Retrieval-Based Speculative Decoding](https://arxiv.org/pdf/2311.08252#page=8) | 外部コーパスから複数の続きを集めて木で検証。[実装](https://github.com/FasterDecoding/REST)。表2、A6000、CodeLlama 7B、HumanEval貪欲、0.9 GBの索引で1.83倍、27 GBで2.36倍。検索自体は0.2→0.7 msだが、小さい構成でもPiのメモリ予算を超える。 |
| 07 | 2024 | [Break the Sequential Dependency of LLM Inference Using Lookahead Decoding](https://arxiv.org/pdf/2402.02057) | Jacobi反復で将来位置のn-gramを集める枝と、蓄えた候補を検証する枝を並行に処理。[実装](https://github.com/hao-ai-lab/LookaheadDecoding)。外部モデルは不要。反復側でも本体の位置を消費するため、16位置をすべて検証に使えるわけではない。 |
| 08 | 2024 | [Turning Trash into Treasure: Accelerating Inference of Large Language Models with Token Recycling](https://arxiv.org/pdf/2408.08696#page=6) | 検証で得た上位候補をトークンごとの隣接表に残し、幅優先で木を作る。[実装](https://github.com/Luowaterbi/TokenRecycling)。p.6のA100 80 GB、Vicuna 7B、Spec-Benchで逐次54.30、PLD 83.30、提案110.06個/秒。全位置の順位計算と隣接表が必要。 |
| 09 | 2024 | [SuffixDecoding: Extreme Speculative Decoding for Emerging AI Applications](https://arxiv.org/pdf/2411.04975#page=7) | 更新可能な接尾辞木で反復する過去の応答も利用し、長さと分岐を選ぶ。[実装](https://github.com/snowflakedb/ArcticInference)。pp.7–8のLlama-3.1-8B-Instruct、H100×1、バッチ1でAgenticSQL平均5.3倍、SWE-Bench 2.5倍。複数GPUのサービス全体の結果や、新規の単発質問と区別。 |
| 10 | 2024 | [SAM Decoding: Speculative Decoding via Suffix Automaton](https://arxiv.org/pdf/2411.10666) | 接尾辞オートマトンで履歴を逐次更新し、照合位置を償却定数時間で追跡。現在の会話、固定コーパス、別の候補器を切り替えられる。[実装](https://github.com/hyx1999/SAM-Decoding)。遷移表の割当やリセットがあるので、短い履歴では単純なID走査と比較する。 |
| 11 | 2025 | [CopySpec: Accelerating LLMs with Speculative Copy-and-Paste Without Compromising Quality](https://arxiv.org/pdf/2502.08923#page=4) | [実装](https://github.com/RazvanDu/CopySpec)。表1、A100、バッチ1、貪欲、Qwen2.5-7B。CNN/DMはコピー65.67%、25.25→47.15個/秒。MT-Benchは22.86%、39.98→46.85個/秒。全出力中のコピー比率と候補の条件付き採用率は別の量。 |
| 12 | 2026 | [Prompt-Based Speculative Decoding for Grammatical Error Correction](https://arxiv.org/pdf/2612.01605#page=7) | 入力の編集位置の推定で一致箇所を選ぶPAN-SD。表6、Qwen3-8B、A100 80 GB、vLLM、n=1、K=5→30。UA-GECのバッチ1は4.42→12.24倍、Falko-MERLINのバッチ128は1.07→0.62倍。校正での好例と過剰な提案の反例。データとバッチが両方違う比較になる。 |

**Piへの読み替え。** IDの一致と文字の一致は同じではない。UTF-8途中のバイト片、句読点、制御IDも候補の境界に影響する。照合はトークンIDで行い、候補の索引を作るなら同じリクエスト内の確定した履歴だけを入れる。別セッションの応答を蓄える方式は、現行の入力限定の再利用範囲を変えてしまう。[既存の反復例](../2026-12-23-sarashina-repeat.md)だけから日常の質問への効果は推定できない。既存の回答ループを速くしても、回答の質は改善しない。

## 3　木、ブロック、検証規則の設計

| # | 年 | 原典 | 利得を取り出す条件 |
|---|---|---|---|
| 13 | 2023 | [SpecInfer: Accelerating Generative Large Language Model Serving with Tree-based Speculative Inference and Verification](https://arxiv.org/pdf/2305.09781) | 複数の小型モデルが予測した共通接頭辞を木で共有し、本体が各枝をまとめて検証。枝の数を増やして当たりを広げられる。複数モデルのメモリと、祖先以外を隠す注意マスクが必要。 |
| 14 | 2024 | [Sequoia: Scalable, Robust, and Hardware-aware Speculative Decoding](https://arxiv.org/abs/2402.12374) | 動的計画法で木の形を決め、同じ候補を引かない提案規則と実機のプロファイルを組み合わせる。[実装](https://github.com/Infini-AI-Lab/Sequoia)。L40でLlama2-70Bをオフロードした場合の最良値は著者の逐次5.6→0.56秒/個。重み転送をまとめる余地が大きい条件。 |
| 15 | 2024 | [Block Verification Accelerates Speculative Decoding](https://arxiv.org/pdf/2403.10444) | 与えられた候補列を1個ずつ確率的に採る代わりに、ブロックの確率を使って一括で判定する。対象分布の制約下で一巡の期待生成数を最大化。通常の投機検証に対する追加の実時間改善は報告値で5〜8%。貪欲で既に最長一致を採る場合の改善ではない。 |
| 16 | 2026 | [Draft Less, Retrieve More: Hybrid Tree Construction for Speculative Decoding](https://arxiv.org/pdf/2605.20104) | Graftは学習済みの候補木を刈り込み、空いた位置に検索候補を接続する。EAGLE-3等の重い提案を減らす着想。追加学習が不要でも、元の候補器の学習済み重みと実行費用は残る。 |
| 17 | 2026 | [QuotaAccept: Exact and Optimal Sequential Verification for Multi-Candidate Speculative Decoding](https://arxiv.org/abs/2612.31275) | 独立に提案した同じ深さの複数候補を順に確認。各語への対象確率を後続の判定用にどれだけ残すか、1変数の求根で決める。SpecBenchの3モデル対でSpecInferより一巡の採用数が6.2〜13.8%増えたとの報告。計算を含む時間短縮率とは区別する。 |

直線なら一巡にK個の候補を照合して最大K+1個を返す。木なら必要な位置数は根を含む**総ノード数**、出力の上限は**最長経路の長さ**で決まる。例えば根、子3個、各子の子4個で計16位置を埋めても、返せるのは最大3個。兄弟間で情報が漏れないマスク、同じ深さに同じ絶対位置を与えるRoPE、採用した枝のKVだけを連続領域に移す処理が要る。既存の因果マスクに平坦化した木を渡すだけでは成立しない。

## 4　学習済みの複数トークン予測と候補器

| # | 年 | 原典 | 本体と追加計算の関係 |
|---|---|---|---|
| 18 | 2024 | [Better & Faster Large Language Models via Multi-token Prediction](https://arxiv.org/pdf/2404.19737) | 共有本体から独立なヘッドで未来の複数位置を予測する訓練目標。4トークン予測を訓練したモデルで推論最大3倍との報告。モデル品質や学習効率の変化も含む。現行の次トークン用射影を4回繰り返しても将来の4位置にはならない。 |
| 19 | 2024 | [DeepSeek-V3 Technical Report](https://arxiv.org/pdf/2412.19437#page=35) | §2.2と§5.4.3。埋め込み・出力層を共有しつつ次の深さの予測に進むMTP。2個目の採用率85〜90%、TPS 1.8倍との報告。タスク別の実測分解が乏しく、0.5Bに同じ採用率は仮定できない。 |
| 20 | 2024 | [Medusa: Simple LLM Inference Acceleration Framework with Multiple Decoding Heads](https://arxiv.org/pdf/2401.10774#page=5) | [実装](https://github.com/FasterDecoding/Medusa)。追加ヘッドを並列に出して木を検証。Medusa-1は本体を固定、Medusa-2は本体も学習。§2.3.1のtypical acceptanceは確率の閾値を使い、厳密な棄却サンプリングと異なる。 |
| 21 | 2024 | [Hydra: Sequentially-Dependent Draft Heads for Medusa Decoding](https://arxiv.org/pdf/2402.05109) | 予測位置間に依存を導入し、先に提案した語を後続の候補生成に利用。独立ヘッドの不整合を抑える一方、候補作成に逐次処理が増える。 |
| 22 | 2024 | [Recurrent Drafter for Fast Speculative Decoding in Large Language Models](https://arxiv.org/pdf/2403.09919#page=7) | ReDrafterは再帰型の候補器を蒸留し、ビーム間の共通部分を共有。[実装](https://github.com/apple-aiml-research/ml-recurrent-drafter)。表2、MLX、Vicuna 7B、バッチ1、長さ4で幅1→3→4の倍率はM1 Maxで1.32→1.29→0.94、M2 Ultraで1.43→1.52→0.75。幅を増やすと採用数が増えても遅くなる。 |
| 23 | 2024 | [EAGLE: Speculative Sampling Requires Rethinking Feature Uncertainty](https://arxiv.org/pdf/2401.15077) | 対象の隠れ状態と1位置ずらしたトークンを利用して特徴の不確実性を減らし、軽量な自己回帰候補器で木を作る。[3世代の実装](https://github.com/SafeAILab/EAGLE)。特徴の取り出し、候補器のKVと出力射影、検証まで含める必要がある。 |
| 24 | 2024 | [EAGLE-2: Faster Inference of Language Models with Dynamic Draft Trees](https://arxiv.org/pdf/2406.16858) | 候補器の確信度を採用見込みの指標とし、入力によって木の深さと幅を変える。初期の候補が不確実なら、その先の深い枝に位置を使わない。 |
| 25 | 2025 | [EAGLE-3: Scaling up Inference Acceleration of Large Language Models via Training-Time Test](https://arxiv.org/pdf/2503.01840) | 複数層の特徴を合わせ、特徴回帰の制約を外してトークンを直接学習。自分の予測を次段に渡す訓練も導入。著者の最大6.5倍と、SGLangのバッチ64での総スループット1.38倍は条件が異なる。 |
| 26 | 2026 | [DFlash: Block Diffusion for Flash Speculative Decoding](https://arxiv.org/pdf/2602.06036#page=7) | 対象の特徴を条件に、軽量なブロック拡散モデルがマスク位置をまとめて提案。[実装](https://github.com/z-lab/dflash)。表3、B200×1、SGLang、FA4、Spec-v2、Qwen3-8B、Math500。並行数1で230→1,175個/秒、32で5,694→16,076個/秒。後者は合計値。 |
| 27 | 2026 | [DSpark: Confidence-Scheduled Speculative Decoding with Semi-Autoregressive Generation](https://arxiv.org/pdf/2607.05147) | ブロック並列予測と軽い逐次依存を組み合わせ、確信度に応じて生成を調整。直前の語に条件づけるMarkovヘッドとRNNを比較。並列に予測した語同士が矛盾する問題を扱うが、専用の候補器を要する。 |

第22報の表2では、M1 Maxの一巡の生成数が2.15→2.44に増えるのに、幅4の速度は逐次を下回る。同論文本文のM1 Maxの記載は1.37倍だが、ここでは長さ4と明記された表の値を採った。第26報のように候補作成の逐次性を減らしても、対象側の各位置で出力を決める費用は残る。

## 5　対象モデルの一部を使う自己投機

| # | 年 | 原典 | 必要な学習と検証 |
|---|---|---|---|
| 28 | 2023 | [Draft & Verify: Lossless Large Language Model Acceleration via Self-Speculative Decoding](https://arxiv.org/pdf/2309.08168) | 層を間引いた同じモデルで仮生成し全層で検証。追加学習を避けられるが、飛ばす層の事前探索が必要。Llama-2系で最大1.99倍。候補側で異なる表現から作ったKVを、そのまま全層の履歴として残せない。 |
| 29 | 2024 | [LayerSkip: Enabling Early Exit Inference and Self-Speculative Decoding](https://arxiv.org/pdf/2404.16710#page=14) | [実装](https://github.com/facebookresearch/LayerSkip)。層ごとのdropoutと途中の損失で早期退出を訓練。途中までの状態を検証でも共有。H100、Llama2継続学習の表3と説明では、比較可能な条件でDraft & Verifyに対しCNN/DMは1.81対1.50倍、XSumは1.34対1.48倍。再学習前のモデルと出力一致を求める場合は注意。 |
| 30 | 2024 | [SWIFT: On-the-Fly Self-Speculative Decoding for LLM Inference Acceleration](https://arxiv.org/pdf/2410.06916) | [実装](https://github.com/hemingkx/SWIFT)。個々の入力に合わせて、出力途中で飛ばす層を探索・更新する。追加学習を省けても、短い応答では調整に使った計算を回収できない可能性がある。 |
| 31 | 2024 | [Kangaroo: Lossless Self-Speculative Decoding via Double Early Exiting](https://arxiv.org/pdf/2404.18911#page=7) | [実装](https://github.com/Equationliu/Kangaroo)。浅い層と訓練したアダプタで候補を作り、確信度で仮生成も終了。p.7のVicuna 7B、Spec-Bench、1系列の検証でQA 1.43倍、MT-Bench 1.68倍、平均1.50倍。モデル全体の複製を避けてもアダプタと候補の語彙射影は必要。 |

Piで層を半分にすれば仮生成が半額になる、という仮定は強すぎる。10万語彙への射影は残り、浅い層の確信が低いと候補を使えない。既存の本体で試すなら、途中出力だけで確定する近似と、全層で最終確認する自己投機を別に評価する。追加モデルがない点だけではコピー方式と同等の費用にはならない。

## 6　端末実装と負の結果

| # | 年 | 原典 | どこまで外挿できるか |
|---|---|---|---|
| 32 | 2024 | [EdgeLLM: Fast On-Device LLM Inference With Speculative Decoding](https://yinwangsong.github.io/files/tmc24xu.pdf#page=11) | IEEE TMCのオンライン初出は2024年、巻号は2025年。図15–16、IoT端末とスマートフォン計4台、Std比でそれぞれ2.9〜9.3倍と3.47〜4.67倍。端末に合わせた並列検証と候補作成を組み合わせた数値。生成文のROUGE-L評価だけでID列やスコアの完全一致は示せない。 |
| 33 | 2025 | [Speculative Decoding: Performance or Illusion?](https://arxiv.org/abs/2601.11580) | 初版投稿2025年12月31日、2026年改訂。vLLMでn-gram、EAGLE系、別モデル、MTPを比較。対象モデルの検証が時間の多くを占め、採用長は入力だけでなく出力位置でも変化。全体平均から固定長を選ぶ危険がある。 |
| 34 | 2026 | [Compiler-Assisted Speculative Sampling for Accelerated LLM Inference on Heterogeneous Edge Devices](https://arxiv.org/pdf/2602.08060#page=6) | 表II・IIIの費用モデルでは、系列長63、Cortex-A55の1コアで対象、Mali-G310で候補、α=.90、K=5で1.68倍。α=.17では有利な構成なし。図7の実測と表の推定を区別する。Piでは通常経路で既にARMとQPUを併用するため片方が空いているとは限らない。 |
| 35 | 2026 | [Lossless but Not Free: An Empirical Anatomy of Speculative Decoding on Consumer Hardware](https://arxiv.org/pdf/2607.17283#page=9) | 図3・表3、28プロンプト×128個、5構成のうち速いのは2つ。llama.cpp Metalを検証側とする3構成は逐次に負けた。表4の0.5B q8_0→3B FP16 MPS、8件×96個でK=2/4/6は1.55/1.52/1.61倍、ばらつきは重なる。K=6が普遍的に最適とはいえない。 |

## Piで実装を検討するときの手順

### 1. 直線の照合と巻き戻し

1. 初回の入力処理と最初の出力は現行どおり。確定して出力済みだが、まだKVに入っていない末尾の1 IDを x とする。KVが有効なのは添字 used 未満。
2. x を含む確定列の末尾と同じ長さ1〜3のID列を過去から探す。対応する続きがあれば d₁…dₖ とする。上限は 15、残りの出力枠−1、CTX−used−1 の最小値。残りが1個のとき、コピー元がないとき、見込みが低いときは K=0。対象モデルへの入力は x, d₁, …, dₖ。
3. 各行の上位2件を保持する。行0で d₁、行1で d₂ を検証し、先頭から r 個が一致したら d₁…dᵣ と行 r の第1候補を順に出力。r=0なら行0の訂正だけ、全一致なら最後の行が次の1個を決める。行 r より後の値には不正な接頭辞が混じるので破棄。
4. 有効KVの末尾を旧used + 1 + r にする。x と採れた候補までは入力済み。訂正または追加の1個は次の x になる。不採用のKVは以後参照せず次の計算で上書きする。例として候補が「A,B,C」、対象が順に「A,D」なら出力は「A,D」、残すKVは x と A、次の入力は D。
5. 各IDの送出前にEOS、上限、キャンセルを扱う。EOSのID 2が途中で確定したら後続の送出はしない。TOKENの両順位とスコア、PIECE順、成功時に入力だけを[保存する契約](../../ja/sarashina/src/usb.rs#L491-L515)を維持。リクエスト失敗時に仮の接尾辞を再利用させない。

### 2. 検証のメモリと並列度

| 物 | ローカルの根拠と試算 |
|---|---|
| 全行の出力 | [KV評価用の別経路](../../ja/sarashina/src/kv_eval.rs#L285-L365)に複数位置を全語彙へ射影する例がある。FP32で1行400 KiB、2行800 KiB、4行1.5625 MiB、16行6.25 MiB。評価経路そのままの常駐化は重い。 |
| タイル内上位2件 | [4,096語×25フレーム](../../ja/sarashina/src/net.rs#L650-L669)ごとに全内積を完了してから順位を更新すれば、4位置の1フレーム出力は64 KiB。ID昇順、厳密な大なり比較、非有限値の扱いを保つ。これは出力部分だけの試算で、転送の二重化などは別。詳細は[出力射影の調査](06-output-head.md)。 |
| 永続KV | [高速化版のメモリ記録](../2026-12-24-sarashina-k8v7-fast.md#L88)は24層×8ヘッド×2,048位置×158 B = 59.25 MiB。1位置全層分は30,336 B。直線の候補は未確定の末尾領域に置けるが、木は枝の保存と採用経路の選択が必要。 |
| 提案器 | 既存のID配列から走査すれば巨大な索引は不要。Token Recyclingを全語彙・8候補・ID各4 Bの密な表にするとIDだけで3.125 MiB。第2候補までに減らしても800 KiB。履歴に出たIDだけを持つ疎な表は別の方式として比較する。 |
| 配置制約 | 同記録のイメージ 4f5f3b00 で静的領域終端とモデル開始の間隔は2,110,848 B。スタックなども関係するので、全量を作業用に使えるとは見込めない。新しい領域の大きさと実際の配置は別々に確認する。 |

### 3. どこで候補を棄却するか

- **検証器の上限を先に測る。** [既存のQPU幅1・2・4](../2026-12-23-sarashina-prefill-tail.md)を踏まえ、m=1、2、4を中心にする。通常の入力処理時間に加えて、全位置の正規化、全語彙射影、順位選択を含める。同じ文脈で完全に正しい候補を与えても逐次 m 個より遅ければ、その幅を外す。正解を与えた結果は上限評価専用とする。
- **次は候補の採れ方を検証する。** 開発用と未使用の確認用を分け、文章校正・抽出、コードや定型文、自由質問、長い文脈からの回答を別集計。目の前の出力より先を検索に混ぜない。空振り率、連続一致長、1個目までと2個目以降の時間、出力の途切れ、総時間、追加RAMを記録する。長文の入力を繰り返すだけの例をコピー成功の証拠にはしない。
- **同じ比較対象を守る。** 同一のモデル、量子化、クロック、開始位置、prefix再利用、停止上限で逐次と交互に比較する。全ID、上位2件のIDとスコアビット、EOS、途中キャンセル後の再送を確認する。これらに差があれば現行互換の主張は棄却。候補検索を含む総時間で有利な用途が限定されるなら、その用途だけに絞る。
- **さらに複雑な方式に進む条件。** 直線照合は安いのにコピー候補が少ないときに限り、既に得ている上位2件から候補を再利用する案を検討する。16位置でも検証費用がほぼ位置数に比例する場合、木を太くしたり別モデルの重みを積んだりする優先度は下がる。

ここまでの結論は文献と既存ログに基づく次の仮説。Piで投機の倍率が実測されたわけではない。とくに確認が必要なのは、**2位置・4位置で最後の1位置しか採点しない現状から、全位置を採点する場合に増える実時間**と、**日本語の未使用データで空振りを含めて何個連続で採れるか**の2点である。
