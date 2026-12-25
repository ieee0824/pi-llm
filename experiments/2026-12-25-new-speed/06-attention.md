# 06　Attentionで履歴を読む量と、その待ち時間を分ける

[総覧](../2026-12-25-new-speed.md) ／ [検索](index.html) ／ [既存のKV調査](../2026-12-24-kv-cache-compression-literature.md) ／ [既存のAttention調査](../2026-12-24-llm-speed-literature/04-attention-prefill.md)

[Pi Zero WのQwen版](../../ja/sarashina/QWEN.md#L86-L94)は、Queryの14ヘッドに対し、KeyとValueはそれぞれ2ヘッドを持つ。同じKVを7本のQueryが使う。24層を通した履歴1位置分の保管量は `24 × 2 × 2 × 64 × 2 = 12,288 B`。したがって512位置は6 MiB、4,096位置は48 MiBになる。**保管量に重みの読み出し量を足しただけでは、生成時間は分からない**。共有するKVを何回読み、ARMとQPUがどの部分を重ねられるかも効く。

## 同じKVを使い、読み方を変える

[PersistentKV、表1・2](https://arxiv.org/pdf/2606.26666#page=5)は、長さや件数で処理を切り替える価値を測った。例として、要求1件を長さ別にまとめた合成トレースでは約1.40倍に改善するのに、8Kの単発呼び出しでは約4.5%時間が延びた。前者の計測区間には呼び出し間の処理も入る。32対8、ヘッド幅128で得た境界を14対2、幅64の機種に持ち込む根拠はない。

同じ式をタイルに分けても、足す順序を変えると最下位ビットが変わり得る。[MoA-Structured Decode](https://arxiv.org/pdf/2607.19456#page=7)の参照実装はここを分けて読める。行列全体を作る対照と比べて節約した容量を、既に最後の行だけ求める実装の新しい節約量に数えることもできない。

## 遠い履歴を粗く、必要な場所を詳しく読む

[Treecode Attention（BIRCH-TC）](https://arxiv.org/pdf/2612.18616#page=7)は、多数の点の影響を空間木の節にまとめるBarnes–Hut法を注意計算に持ち込んだ。あるQueryで重要な葉だけを開き、他の塊にも要約と補正項を通じて寄与を残す。**128Kで報告された19.4%は読み取ったKVの割合**で、保存するモデルとKVが合わせて約5分の1になったという意味はない。検索テスト3件の成功は、任意の入力で同じ出力になる根拠としても弱い。

[表2の同じQwen2.5-7B、128K、RTX 5090の行](https://arxiv.org/pdf/2612.18616#page=11)では、木を使うBIRCH-HPの継続生成は26.1→18.0 ms/個。木を作る4.53秒が丸ごと追加され、差がその後も8.1 ms/個のままと仮定すると、1回の構築費を回収するのは `4,530 ÷ 8.1 ≈ 559.3`、つまり**約560個の生成後**。128個では短縮分が約1.04秒にとどまる。これは論文値を使った単純計算で、構築と入力処理が重なる場合や同じ木を何度も使える場合は変わる。

[続編のBIRCH-TC-LRU](https://arxiv.org/pdf/2612.21735)は、必要になった葉をホストから運ぶ。KVを置ける別のメモリと転送経路がある場合の容量面の効果も加わる。Piで共有するRAMの総量は、このような配置で増えない。

## 逆転が起きる条件

[SparDA、表5](https://arxiv.org/pdf/2606.04511#page=10)では、同じ32K・同じオフロードで先読みを足すと、4件で約12%遅く、32件で約27%速くなる。転送が隠れるかどうかで比較の向きが変わる。さらに、[EntmaxKV](https://arxiv.org/pdf/2605.21649#page=8)や[Born Attention](https://arxiv.org/pdf/2612.02459)は、元のモデルがどの関数を計算するかを変える。個々の論文でいう「厳密」がどの関数に対するものかを表の末列に記した。

## 採録した原典

年はarXiv初出年。Bは同時に処理する件数。表の速度は論文内の比較で、Piでの予想値を含めていない。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2026 | [PersistentKV: Page-Aware Decode Scheduling for Long-Context LLM Serving on Commodity GPUs](https://arxiv.org/pdf/2606.26666#page=5) | PersistentKV はページ内の物理配置とKVヘッドの共有関係に沿って処理を分け、長さ・件数で分割法や元の実装を選ぶ。 | 表1・2、RTX 3060、FP16、32対8、幅128。5シードの長さ別B1トレースでFlashInfer比1.403±0.065倍。単発8Kでは所要時間が逆に1.045倍。 | 人為的に構成した履歴に対する注意処理の実時間。全層を通した生成速度ではない。B4では元の実装を選択。 |
| 2024 | [FastAttention: Extend FlashAttention2 to NPUs and Low-resource GPUs for Efficient Inference](https://arxiv.org/pdf/2410.16663#page=7) | FastAttention はNPU上で二段階のタイル分割、マスクのタイル化を行う。Voltaではデータの置き場所とCPUとの分担を変更。 | V100の注意処理でxFormersのFlashAttention比1.43倍。8台のV100では通常構成に対し最大1.46倍の全体高速化。 | 古いGPUでも個別の演算器に合う配置が必要。8 GPU環境とVideoCore IVでは常駐容量も命令も異なる。 |
| 2026 | [MoA-Structured Decode Attention DNF Derivation, KV-Cache Accumulation, GQA/MQA, and OpenACC Kernel](https://arxiv.org/pdf/2607.19456#page=7) | MoA-Structured Decode は単一のQに対して必要な配列の添字とGQAのアドレスを導き、不要な配列の生成を区別する。 | 表2、C/OpenACC、CPUで同一演算順のFP32参照と差0。4,096位置の表中の比較は2.10 MB対67.11 MB。 | 後者は二次サイズの配列を数えた対照。既に1行を計算する実装で32倍の追加削減や速度向上にはならない。 |
| 2026 | [FastTPS: An Optimized Method for LLM Token Phase for AI accelerators](https://arxiv.org/pdf/2607.11211#page=10) | FastTPS は複数の行列積をまとめ、結果を渡す場所をL3からL1へ移す。二つの回転処理も統合する。 | 表3、AMD Ryzen AI 300系NPU、BF16、非融合比でLlama 3.2が2.64倍、Llama 2が5.30倍、Phi 3が5.95倍。 | 非融合実装との差。既に複数の投射をまとめるQPUでは同じ部分を二重に数えられない。浮動小数点順序も要注意。 |
| 2025 | [HGCA: Hybrid GPU-CPU Attention for Long Context LLM Inference](https://arxiv.org/pdf/2507.03153#page=11) | HGCA は最近の密なKVと過去の疎なKVをGPU・CPUに分け、局所的な出力とlog-sum-expを結合する。 | 図13、GPT-NeoX-12B。比較元HFはA6000を2台使って2,048生成まで、混成構成は1台で4,096生成を完了。全GPU版HGCAより混成のスループットは少し低い。 | 部分和の合成は全要素を含めれば実数上で同じ。古いKVの選別は近似。ここでの利点は主に容量。 |
| 2025 | [FreeKV: Boosting KV Cache Retrieval for Efficient LLM Inference](https://arxiv.org/pdf/2505.13109#page=10) | FreeKV は必要なKVを先に予測し、細粒度の補正と二重バッファで回収の待ちを減らす。 | 図7の説明、Qwen2.5-7B、InfiniGen比で長入力3.2倍、長生成5.4倍。 | 取得・転送を行う方式同士の比較。全件が共有RAMに収まると、転送待ちと同じ機会はない。 |
| 2026 | [SparDA: Sparse Decoupled Attention for Efficient Long-Context LLM Inference](https://arxiv.org/pdf/2606.04511#page=10) | SparDA は次層のブロックを選ぶ小さな射影を1層先行させ、実際のQueryを待たずに転送する。 | 表5、H100、NOSA-8B、32K。同じオフロード条件のSparseからB4で244.0→214.7、B32で1,244.9→1,579.9 token/s。 | 追加学習と疎な選択がある。件数が少ない時に逆転し、最大バッチを増やした効果は単一要求に含められない。 |
| 2025 | [NOSA: Native and Offloadable Sparse Attention](https://arxiv.org/pdf/2510.13602#page=10) | NOSA は推論時と同じ疎な選択を学習し、移動対象のKVを絞って同時に処理できる件数を増やす。 | 表6、ShadowKV比で最大1.83倍の生成スループット。96K、EB 64のFullAttnとの比較では実バッチ数に16倍の差がある。 | 学習済みの注意機構と実行系を組み合わせた結果。オフロードによる収容件数増を含む。 |
| 2026 | [Unifying Sparse Attention with Hierarchical Memory for Scalable Long-Context LLM Serving](https://arxiv.org/pdf/2604.26837#page=9) | Spin は選択の粒度の異なる実装を共通ページに収め、局所性に応じてLRUと要求別メモリ枠を変える。 | A100、1秒1.5要求でvLLM比2.62〜5.66倍の全体スループット。 | 疎な選択そのものに加え、GPUとCPU間を往復する回数・件数の差を含む。 |
| 2026 | [OasisKV: Scaling In-Decode KV Cache Beyond HBM with Lookahead Sparse Prefetching](https://arxiv.org/pdf/2608.08097#page=1) | OasisKV は先読み量を転送帯域に収め、必要なKVだけをHBMへ段階的に配置する。 | 要旨・§1、常駐2,048トークン、推論課題でvLLM比1.86倍の生成スループット。評価平均の密な注意との差は0.61ポイント以内と報告。 | 常駐量と全履歴長は違う。別のメモリ階層と先読みが前提。 |
| 2026 | [Treecode Attention: Multipole Far-Field Approximations for Sub-Linear Long-Context LLM Decoding on GPUs](https://arxiv.org/pdf/2612.18616#page=11) | BIRCH-TC は重要な集合内だけ個別に計算し、残りは重心か、重心に二次の補正を加えた値で寄与を近似する。 | 表2、RTX 5090、Qwen2.5-7B＋YaRN、128K、B1。BIRCH-HPは読み取るKV量19.4%で26.1→18.0 ms/個。検索3/3、KLは0.0007。木の構築は4.53秒。 | 捨てた位置をゼロ扱いする場合に比べて近似誤差を抑える。全ての入力で正解やIDが一致する保証はなく、木の構築も必要。 |
| 2026 | [Virtualizing Long-Context KV Caches with Multipole Far-Field Approximations: Zero-Sync GPU-LRU Offloading Beyond VRAM Limits](https://arxiv.org/pdf/2612.21735#page=1) | BIRCH-TC-LRU は要約と最近のKVをGPUに置き、詳細が必要になった葉だけをホストから読み、GPU上で置き換える。 | 要旨、32 GB RTX 5090でLlama-3.1-8Bの128Kを22.7 GB、22.0 ms/個、LRUヒット率84.6%で処理。 | 全常駐だと41.6 GBを要した条件の収容例。近似を含み、PCIe転送や別VRAMがないPiとは事情が違う。 |
| 2025 | [Hardware-Efficient Attention for Fast Decoding](https://arxiv.org/pdf/2505.21487#page=11) | GLA は潜在表現を複数の組に分ける。1組当たりの幅を小さくし、GPUが並行して処理できる仕事の数を増やす。 | §5.3、H100、ページ長64。潜在表現が2組×256のGLAと1組×512のFlashMLAを比較。クエリ長1で約20%速く、長さ2で2倍超。 | 同じ要素数でも演算の形が異なる。潜在表現への変換を含む新しいモデル構造で、既存のGQAと互換ではない。 |
| 2026 | [EntmaxKV: Support-Aware Decoding for Entmax Attention](https://arxiv.org/pdf/2605.21649#page=8) | EntmaxKV はentmaxが確率をちょうどゼロにする性質を使い、分布から非ゼロ候補の範囲を推定する。 | §5.5・図5、履歴100万、選択を含めて注意処理3.6 ms。全件softmaxのFlashDecoding比2.88倍、全件entmax比5.5倍。 | 全非ゼロ項を含む場合はentmaxと同じ値を得られる。選択での取りこぼしや、短い入力での選択費用があり、softmaxの出力一致は保証されない。 |
| 2026 | [Born Attention is Linear: Exact Sub-Quadratic Attention and Constant-State Inference from Quantum Measurement](https://arxiv.org/pdf/2612.02459#page=1) | Born Attention は複素内積の絶対値の二乗を使い、過去の情報を次元の二乗に比例する大きさの状態にまとめる。 | 要旨、A100、GPT-2相当のヘッド構成、100万位置。1層の状態6.4 MB・0.12 ms/個、対するFlashAttention-2は3.2 GB・2.26 ms/個。 | 厳密なのはこの演算の変形。元のsoftmaxとは学習する関数が異なる。実数版GPTの比較では16Kで損失が0.77 nat大きい例がある。 |
| 2025 | [MoSKA: Mixture of Shared KV Attention for Efficient Long-Sequence LLM Inference](https://arxiv.org/pdf/2511.06010#page=4) | MoSKA は多くの要求で共有される長大な履歴を分け、ルータが選んだKVの専門ブロックだけにアクセスする。 | 実験節、DGX H200を2台、Llama 3.1 8B、FP8、75%を省ける条件などで収容件数とメモリ帯域から処理量を試算。 | 共有率が高いと同時に多くの要求を処理できるというモデル上の効果。単一要求の実測値や、同じ重みで選択の精度を確認した結果ではない。 |
| 2026 | [Hardware-Aware FP4 FlashAttention-4](https://arxiv.org/pdf/2609.04105#page=2) | Direct-P は注意の確率を低精度演算に渡す経路を短縮し、softmax周辺の変換コストを軽くする。 | GB200、非因果の順伝播を同論文のBF16実装と比べ最大2.13倍。 | 自己回帰で1個を生成する状況とは異なる。分散学習でPとVにMXFP4を用いた構成では学習過程が基準から外れた。QW41の4ビット整数重みとも別形式。 |
| 2026 | [KernelFlume: Elastic Core-Attention Scaling for Agentic Long-Context Decoding](https://arxiv.org/pdf/2606.29207#page=11) | KernelFlume は重みを処理する計算機の数を保ち、履歴長で負荷の変わる注意だけを増減させる。クエリを先に送る。 | 表の集計、6負荷、ServerlessLLM比で100万トークン当たり費用をA6000で21〜32%、H100で27〜61%削減。出力1個当たりの99パーセンタイルは各約74、34 ms。 | 負荷変動時も目標応答時間を守れるか、搭載台数を減らせるかを測る。費用減を1台の生成時間の減少率に読み替えられない。 |
