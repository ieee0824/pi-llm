# Hybrid CLS-v2の「固定27.19 MiB」と「100%」を検証資料から読む

2026年12月25日（日本時間）　[対象リポジトリ](https://github.com/Symbolia-Assurance/hybrid-cls-v2)　／　[v0.5.0のコミット a04ce55df8](https://github.com/Symbolia-Assurance/hybrid-cls-v2/commit/a04ce55df8183e02a0ca57994172657daa39e045)　／　[著者の技術報告](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/paper/PAPER.md#L166-L173)　／　[関連するAttention調査](2026-12-25-attention-speed-quality.md)

**長い文書を小さな状態に変えて質問に再利用する仕組み。** 実装には回答に失敗しそうな場合に原文からやり直す経路がある。Pi Zero Wで現在の4ビットモデルの出力を保ったままAttentionを高速化できる、という証拠は見当たらない。参考になるのは、コードの比較演算子や識別子を残す工夫と、情報を失った可能性を呼び出し側に知らせる設計。

確認範囲は公開ソース、README、技術報告、公開された3つの結果JSON。以下の件数は各質問の記録を集計した。計測値は著者の報告であり、モデルやベンチマークは実行していない。

## 保存するものと失うもの

1. [入力を区間に分け](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/router.py#L1024-L1107)、次トークンの確率から意外性や分布の偏りを求める。構文や文書の規則も使える。
2. [元の重みを凍結し、入力中にLoRAを更新する](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/neocortex.py#L740-L848)。文章を予測する損失から逆伝播し、対象の区間ごとに小さな追加行列を学習する。推論時にも有効な重みが変わる。
3. [重要な断片と末尾の原トークン](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/hippocampus.py#L337-L387)を別に保持する。[既定の上限は1,536個](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/config.py#L51-L66)。質問を受ける前に、この短い列からKVを作る。
4. [削除した識別子の記録や容量判定](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/spill_boundary.py#L229-L274)で危険を検出すると、[通常の配信経路では元の文脈を再計算する](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/serving_router.py#L294-L305)。その場合は原文または同等のデータにアクセスできる必要がある。

固定なのは、元の文書が長くなっても縮約した保存状態の上限が変わらないという点。前処理の一時配列には入力長に比例するものがあり、生成中も新しいトークンのKVが増える。任意の履歴を元どおりに復元する性質はない。

## 何問が圧縮状態から正解できたか

35Bの測定はQwen4-35B-A3B-TableFreeとNVIDIA L40S。長文検索は[自作のRULER形式の4問](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L952-L1013)を各長さで測る。コードは元と条件変更後の短答、契約書は同じひな型の改訂前後。[正答の判定](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L349-L389)は先頭行の記号や数値を正規化した後に行い、IDは先頭行内の一致も許している。全文の一致やプログラムの実行結果とは別の指標。

| 公開結果と条件 | CLS単独の正解 | 通常KVで正解 | 再計算が必要との判定 |
|---|---:|---:|---:|
| [長文検索、規則併用](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L949-L1576)、4K・16K・32K・64K | 16/16 | 16/16 | **16/16** |
| [長文検索、規則なし](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L938-L1564)、同じ4水準 | 9/16 | 16/16 | **16/16** |
| [コードQA、規則併用](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L18-L321)、16K | **6/8** | 8/8 | **8/8** |
| [契約書、規則併用](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L322-L845)、16K・32K | 16/16 | 16/16 | 0/16 |
| [契約書、規則なし](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L20-L535)、16K・32K | 16/16 | 16/16 | 0/16 |
| [フランス語とSQL、規則なし](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L536-L735)、16K、元と反転後 | 6/6 | 6/6 | 0/6 |

**判定と実行を区別した。** 各質問の `exact_match` と `escalated` を独立に数えた。判定フラグが立っても[ベンチマークはCLS側の回答を生成して記録する](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L851-L889)。このため正解と再計算判定が同時に成立する。

- [READMEの規則併用版は退避0件と記載](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/README.md#L48-L53)。一方、結果JSONの各長さは[4K](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L959-L962)、[16K](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1113-L1116)、[32K](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1267-L1270)、[64K](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1421-L1424)のすべてで4件ずつの判定。圧縮側で16問とも正答した点は確認できたが、退避0件という説明はJSONと一致しない。
- コードQAでは[判定が立つと、最終集計に通常KVの回答を使う](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L1543-L1562)。8問すべてが該当。条件を反転した3組で回答が切り替わったのは[圧縮単独で1組、通常KVを使うと3組](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L18-L35)。最終8/8から圧縮単独の品質は判断できない。
- 長文検索では[判定用のsymbolに正解そのものを設定](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L973-L1011)し、[質問文とは別に判定器へ渡す](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L1121-L1155)。モデルに正解を見せて生成させたという意味ではない。答えが未知の場面でも退避の必要性を検出できるかは、この比較から分からない。また、規則なし版の全問に判定が立つので、失敗した7件だけを見分けたことにもならない。
- [正解文字列をそのまま保持していたか](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L1190-L1201)を見ると、規則併用は16/16、規則なしは9/16。後者は識別子検索が5/12、3段の参照が4/4。今回の長文検索では保存できた位置と正解した位置がすべて一致した。実機35BでLoRA単独が何を覚えたかは切り分けられていない。[Issue #1](https://github.com/Symbolia-Assurance/hybrid-cls-v2/issues/1)にも両者の寄与を分ける比較が要望されている。

## 27.19 MiBに何が含まれるか

[16,384トークンでの速度測定のJSON](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1577-L1618)から、1セッションの保存と実行を分けた。MiBは2の20乗バイト。

| 内訳 | 容量 | 根拠 |
|---|---:|---|
| 保存用の固定長テンソル | 27.19 MiB | 28,509,200 Bの圧縮済み追加行列・倍率と6,292 Bの原トークン等。[registerの計上範囲](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/engine.py#L109-L118) |
| 質問用のKVと再帰状態 | 89.53 MiB | `session_kv_bytes = 93,878,000`。[HFの混成Cacheは複製を保持](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/hippocampus.py#L199-L231)。設定に4ビットとあっても全要素がINT4となるわけではない |
| GPUに展開した追加行列 | 約54.38 MiB | [130個の対象](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/paper/PAPER.md#L216-L218)と[展開処理](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/neocortex.py#L307-L332)に従い、追加行列が有効なとき `(28,509,200 − 130 × 8) × 2 B` と試算 |
| 通常KV側の比較対象 | 391.89 MiB | 同じJSONの `kv_cache_bytes = 410,931,440` |

[セッションは保存状態、展開済み行列、KVを持つ](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/engine.py#L581-L613)。全行列を有効と仮定して後二者は約143.90 MiB。[CPU上の圧縮済み行列](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/neocortex.py#L604-L606)など保存状態も含めると約171.10 MiB。これはCPUとGPUにまたがる主要テンソルの概算で、モデル本体、クエリごとの複製、作業領域は別。GPUメモリのピークを表す数値ではない。

[128Kの47.07倍と1,205倍](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/README.md#L70-L86)は、順にモデル形状から計算したFP8のKVと、別の参照構成のBF16のKVを保存用27.19 MiBで割った倍率。[比較元の計算](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/reproduce_o1_kvcache.py#L1020-L1045)と[結果](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_qwen4_35b_results.json#L213-L237)を確認した。128Kでの正答の確認方法は[記録した文字列の有無](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/reproduce_o1_kvcache.py#L765-L795)。生成による長文検索の成績は64Kまでで、128Kの任意の質問での品質を示すものではない。

## 通常KVとの速度比較

[16Kの実測](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1577-L1641)はL40S 1台。[コードQAの同じ質問](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L2185-L2197)をウォームアップ後に10回反復し、出力上限は24トークン。通常KVは複製後に計測し、CLS側は質問用キャッシュの準備も計測に含む。[両者のタイマー](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L809-L888)と[反復部分](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L2253-L2267)によると、CLSの値に通常KVでやり直す時間は入らない。

| 指標 | 通常KV | CLS-v2 |
|---|---:|---:|
| 入力処理 | 3.360秒 | 9.417秒 |
| 入力処理後のセッション展開 | — | 0.281秒 |
| 準備済みの質問1回、中央値 | 324.493 ms | 341.263 ms |
| 入力処理中のピーク割当 | 21.49 GiB | 34.46 GiB |

この条件で入力処理は約2.80倍の時間、質問の待ち時間は約5.17%増。著者が示す0.951倍は通常KVの時間をCLSの時間で割った値。

一方、[32K契約書の初回処理](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L396-L406)14.545秒に対して[43トークンの追記更新](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L519-L530)は0.883秒。16.48倍という値の分子は[CLS自身の文書全体の前処理](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L2045-L2060)。[更新後の再展開は計時外](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/bench_generative_suite.py#L2080-L2113)で、通常KVの末尾追加との速度差は分からない。

## pi-llmでの意味

- **既定の使い分け**　[初期設定](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/serving_router.py#L29-L36)と[自動選択](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/serving_router.py#L125-L155)では、保存済みのセッションがなく、入力8,192未満で質問1回なら通常KV。現行Piの[総上限4,096と接頭辞再利用](../ja/sarashina/QWEN.md#L13-L20)では、単発の問い合わせはこれに該当する。
- **0.5Bの根拠**　[Qwen2.5-0.5Bによる6文書の比較](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/paper/PAPER.md#L449-L464)は指定箇所を保持できたかを測る。複雑な選択法も単純な区間別の意外性も24/24。低い意外性の分岐に絞った別条件では単純法が最大2/5、提案法が5/5。コード用Instructの生成精度やPi上の速度は不明。
- **現行の寸法での試算**　[重み309,012,032 B、KV 48 MiB](../ja/sarashina/QWEN.md#L197-L203)、[出力行数151,936](../ja/sarashina/src/qwen/net.rs#L8-L15)。[既定の256トークン](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/config.py#L29-L45)を入力し、[公開コードのように全語彙の対数確率と確率を同時に持つ](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/router.py#L1060-L1085)と、FP32の表は各 `255 × 151,936 × 4 B = 147.80 MiB`。表2枚と現行の重みだけで約590.29 MiBとなり、初代Pi Zero Wの512 MiBを超える。区間長や集計法を変えればこの計算は変わる。35Bの27.19 MiBを0.5Bに流用した試算ではない。
- **小型化しても残る費用**　仮に[24層、幅896、KV幅128](../ja/sarashina/src/qwen/net.rs#L8-L15)で各層のQ・K・V・Oに[ランク32のLoRA](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/hybrid_cls_v2/neocortex.py#L208-L249)を使うと、追加行列だけで4,325,376要素。INT8で4.125 MiB、CPUのFP32展開で16.5 MiB。さらに、残した1,536位置を今のBF16で保持した場合は18 MiB。学習の勾配、生成中のKV、元入力の取得費用は別に必要になる。

コードの `>` と `>=` のように、短くても挙動を変える情報の保護には意味がある。今回の結果から強く言えるのは、定型文書で正解に必要な短い断片を残せたことまで。4ビット重みの可逆圧縮や、出力順位を維持したままのAttention高速化を裏づける結果ではない。

### 資料の読み方

[規則併用版の結果](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_generative_parity_results.json#L1-L17)はv0.4.0から同じファイル。[規則なし版の結果](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/benchmarks/results/l40s_pure_intrinsic_results.json#L1-L19)はv0.5.0。個別結果を数えるときは、長文検索では各長さの `probes`、コードでは各版の `probes`、契約書では改訂前後の `probes` を使用。フランス語・SQLは `variants` と重複しないよう、規則なし版の直下の `probes` だけを数えた。配布元の[ライセンス表示はMITNC-1.0](https://github.com/Symbolia-Assurance/hybrid-cls-v2/blob/a04ce55df8183e02a0ca57994172657daa39e045/LICENSE#L1-L23)。
