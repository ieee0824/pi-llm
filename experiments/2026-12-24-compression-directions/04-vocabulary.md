# 4　語彙表を圧縮したとき、日本語と希少語はどこまで残るか

2026年12月24日　｜　[5分野の総覧](../2026-12-24-compression-directions.md)　｜　[今回の文献一覧](papers.csv)　｜　[前回の調査](../2026-12-24-accuracy-preserving-compression.md)　｜　[前回の文献80件](../2026-12-24-accuracy-preserving-compression/papers.csv)

**語彙を減らしても、日本語の特定タスクで元の成績を保った例はある。** mT5の語彙を50%にしても、日本語の質問応答と質問生成の4指標は表示桁で変わらなかった。一方、同じ手順を適用したmBARTでは質問生成の2指標が低下した。[Ushio ら、表1](https://aclanthology.org/2023.findings-emnlp.981.pdf#page=4)

**語彙を残しても、各語が選べるとは限らない。** 出力表の行が量子化で重なると、対応する語は同点になり、単独で1位を取れない。[Pappalardo、表2](https://arxiv.org/pdf/2611.29536#page=5) では、タイ文字の約22%のトークンが単独1位を取れなくなった条件で、タイ語の読解点は上がった。読解の平均点と、個別の文字列の出しやすさは別の性質である。

以下は既存記録と原論文に基づく。論文中のパラメータ数、ファイル容量、速度、評価スコアを分けた。この調査に伴うモデルの変更・測定はない。

## Sarashinaの入力と出力は別の表

[配布元の設定](https://huggingface.co/sbintuitions/sarashina2.2-0.5b-instruct-v0.1/blob/e4b9aacc3f644893d0179847946ef6c58d868f29/config.json)では語彙数102,400、隠れ次元1,280、`tie_word_embeddings=false`。入力と出力の2表は合計262,144,000要素で、[総数793,048,320](../2026-12-22-sarashina-mixed.md)の33.06%を占める。

| 部位 | 1トークンを生成する際の処理 | 実機版の該当タイルの合計 |
|---|---|---:|
| 入力埋め込み | 入力IDの行を含むタイルを読み、隠れ状態を初期化 | 31,127,078 B |
| 語彙への最終投影 | 102,400候補を採点し、最大の候補を選ぶ | 44,060,265 B |
| 合計 | 同じ行数でも読み出す量が異なる | 75,187,343 B |

[実機版の配分CSV](../2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.csv)の `model.embed_tokens` と `lm_head` 各25行の `bytes` を合計した。2表で[ファイル全体290,107,570 B](../../ja/sarashina/README.md)の25.92%。ヘッダ等を各部位へ按分していない。[既存の処理記録](../2026-12-22-sarashina-zero.md)から、両表が同じだけ小さくなっても速度への寄与は異なると考えられる。入力側は先頭の4,096行だけ64要素で倍率を共有し、残り24区間は行単位。出力側は区間ごとに32〜768要素を使う。

### 校正時に出なかった正解IDに限った既存の結果

[日本語100問の出現別集計](../2026-12-22-sarashina-mixed/results/test/terms.csv)のうち、実機版 `iso-direct-vocab` の行を引用した。既存記録の「事前選抜版」`direct-vocab` は299,997,879 Bで別の条件。参照回答を与えた各位置の次トークンを採点した結果である。

| 校正20問の正解に同じIDが登場 | テストの位置数 | BF16正解率 | 実機版正解率 | 実機版とBF16の第一候補一致率 | 実機版のKL（nat/トークン） |
|---|---:|---:|---:|---:|---:|
| あり | 1,451 | 65.40% | 64.51% | 80.15% | 0.3475 |
| なし | 6,453 | 48.78% | 48.40% | 71.64% | 0.4689 |

未出群の正解率差は丸め前の値で−0.39ポイントだが、第一候補は6,453位置のうち1,830位置で違う。**「校正20問の正解にない」は「事前学習で希少」「珍しい漢字」と同義ではない。** 異なるIDの種類数を数えた値でもない。文中の位置や問題の難しさも異なり、各表が原因となった割合はこの集計からは分からない。

## 語彙IDを保ち、表の格納方法を変える研究

### 日本語で頻出語をそのまま残した例

[Tamura ら、CoNLL 2024、第2節](https://aclanthology.org/2024.conll-1.29.pdf#page=3) はタスクの学習文に出た語を頻度で分類し、よく出る語の埋め込みを保持した。残りは近傍の保持済みベクトルを重み付きで足して近似する。1語につき近傍のIDと係数を各 *k* 個、長さを1個持つ。語彙IDや分割規則を消さずに済む。入力がすべて保持側の語で構成されるとき、これらの近似は入力に影響しない。

日本語DistilBERTを文の類似度を測るJSTSで微調整した結果を抜粋した。[表2・4](https://aclanthology.org/2024.conll-1.29.pdf#page=6) と [表7・8](https://aclanthology.org/2024.conll-1.29.pdf#page=8) の同じ保持割合を対応させた。Mは100万を表す。値は著者のパラメータ換算で、索引と浮動小数点値を何バイトで格納するかによってファイル容量は変わる。

| そのまま保持する語 | 埋め込み | モデル全体 | JSTSのスピアマン相関 × 100 |
|---|---:|---:|---:|
| 元モデルの全語 | 25.17M | 68.7M | 84.67 ± 0.10 |
| 微調整で出た全語 | 4.19M | 47.7M | 84.65 ± 0.11 |
| 微調整で出た語のうち頻度上位半分 | 2.56M | 46.1M | 84.30 ± 0.12 |

[第3節](https://aclanthology.org/2024.conll-1.29.pdf#page=5) によれば、微調整3回の平均と標準偏差。JSTSは公開の検証用データをテストとして使い、学習用データを別途分割して近傍数を選んだ。同じ上位半分を保持する設定で、日本語文の容認性を判定するJCoLAの正解率は77.08から75.67に低下した。これらは入力側を圧縮した言語理解の成績で、出力表を持つ生成器で稀な語を出せるかまでは分からない。

### 同じ語彙を異なる方法で近似した例

| 方法 | 何を残すか | 原論文の比較と限界 |
|---|---|---|
| [GroupReduce、表3](https://arxiv.org/pdf/1806.06950#page=8) | 語の頻度からグループを作り、重み付き特異値分解で各グループの行列を低ランク化。再構成誤差で所属を調整 | PTB-LargeのLSTMで入力表とsoftmax層の合計を10分の1にした。PPLは元78.32、圧縮直後82.86、再学習後78.92。10倍はモデル全体の削減率ではない |
| [QuantGPT、表1](https://arxiv.org/pdf/2203.10705#page=6) | 単語を区別しやすくするトークン単位の対照蒸留と、部位別の尺度調整 | GPT-2を基に本体4・埋め込み4・活性8ビットで474.9→62.4 MB。WikiText-2のPPLは14.48→15.55。タスク別に教師と生徒を学習しており、埋め込みだけの効果を切り分けられない |
| [ASG、表2](https://arxiv.org/pdf/2509.17737#page=4) | トークンのベクトルを分割し、各部分を代表ベクトルの番号で表す。mT5では入出力の両方が対象 | 部分ごとの符号帳が各1,024項目の条件で、32分割と64分割はともに埋め込みパラメータが元の0.45%。TyDiQAのF1は元70.74、32分割60.67、64分割69.96。対応する番号の個数は異なるため、パラメータ数が同じでも保存量が同じとは限らない |
| [OrBIT、第7ページと表1](https://arxiv.org/pdf/2610.10385#page=7) | 主成分への射影と局所的な近似で表の再構成誤差を抑える | GPT-2から抽出した1万行の表で元の約38分の1、相対再構成誤差0.7449。表の再構成に関する数値であり、生成の正解率や語彙全体の一致は示さない |

PPLはパープレキシティで低い方がよい。トークンの分割が変わると平均を取る単位も変わるため、同じ文でもトークン当たりのPPLの値は直接比べられない。ここでは同じ論文の同じ分割規則に限って併記した。

### 二つの表を共有する場合と、固定した符号を利用する場合

[Weight Tying Biases Token Embeddings Towards the Output Space、表1](https://arxiv.org/pdf/2603.26663#page=4) は、別々の表を持つOLMo-1B-0724と、共有表を持つOLMo-1Bの表現を比較した。最小二乗で線形変換を合わせた後の平均コサイン類似度は、独立した出力表から共有表へ0.719、入力表からは0.525だった。別の学習済みモデル同士の類似度である。既存モデルの片側の表を削除し、もう一方で代用したときの精度保証にはならない。

[Embeddings Are Overpriced?、第2〜4節](https://arxiv.org/pdf/2610.22428#page=2) は、学習済みGemma 3 270Mの語彙表を主成分方向に射影し、符号だけを1語512ビットにした。262,144語で表は16.8 MB。別に入力・出力の小さな変換と各語の事前確率がある。本体は全条件で初期化してFineWeb-Eduの20.5億トークンで学習した。

[表2〜4](https://arxiv.org/pdf/2610.22428#page=3) の浮動小数点本体同士を比べると、通常の学習済み共有表から固定表に変えたとき、LAMBADAは21.6→23.2%、ARC-Easyは45.9→42.5%、全体の検証損失は3.155→3.358に変わった。学習時に10〜99回出た語では固定表が2.34 nat改善し、100〜999回の語では0.89 nat悪化した。前者は本文の0.04%に過ぎず、固定表には事前学習済みの情報がある。少数の語の改善と全体の損失悪化は両立する。

## 出力層の衝突と文字種ごとの結果

前回取り上げた [Estimating Silenced Tokens in Quantized LLMs、表2・第6節](https://arxiv.org/pdf/2611.29536#page=5) を、文字種に絞って読み直した。Qwen2.5-0.5Bで出力表を8ビットにしたとき、読解ベンチマークBelebeleの各言語900問の正解率と、単独1位を取れない語の数は連動しなかった。

| 評価言語 | 元の正解率 | 8ビット | 対応する文字種で単独1位を取れないトークン数 / 文字種のトークン数 |
|---|---:|---:|---:|
| 日本語 | 34.3% | 35.3% | 0 / 1,471 |
| 中国語 | 45.1% | 47.3% | 89 / 25,514 |
| タイ語 | 32.1% | 35.3% | 550 / 2,550 |
| 英語 | 46.1% | 47.0% | 12 / 94,739 |

日本語の行は「かな」を区別した集計で、漢字は中国語でも使う。**0 / 1,471を根拠に、日本語で使う漢字・人名・記号の全てが保存されたとは言えない。** 正解率の標準誤差は著者見積もりで約1.6ポイント。1ポイントの上昇を日本語性能の改善と断定できない。

[同論文の第3節](https://arxiv.org/pdf/2611.29536#page=3) の「単独1位」は同点を除く。例えば出力の2行が一致し、バイアスがないとき、どの隠れ状態との内積も両者は等しい。同点時に小さいIDを採る実装なら片方は選択可能で、確率的に抽出する方式なら両方が生成され得る。逆に、ある評価文で一度も現れなかっただけでは、単独1位になれないとはいえない。

## 語彙を減らす研究と、日本語向けに分割を変える研究

### 日本語の質問応答と質問生成

[Ushio ら、Findings of EMNLP 2023、表1](https://aclanthology.org/2023.findings-emnlp.981.pdf#page=4) は言語ごとのmC4から語の出現を集計し、タスク微調整の前または後に語彙を削った。以下はJAQuADの日本語。質問応答の2列は回答範囲のF1と完全一致率、質問生成の2列はMETEORとBERTScoreを併記している。

| モデル・語彙削減の時期 | 語彙数 | モデルのパラメータ数 | 質問応答 F1 / 完全一致率 | 質問生成 METEOR / BERTScore |
|---|---:|---:|---:|---:|
| mT5・削減なし | 250K | 300M | 65.7 / 65.7 | 29.0 / 80.9 |
| mT5・微調整後 | 125K | 172M | 65.7 / 65.7 | 29.0 / 80.9 |
| mT5・微調整前 | 125K | 172M | 63.0 / 63.0 | 28.6 / 81.0 |
| mBART・削減なし | 250K | 611M | 68.2 / 68.2 | 30.0 / 82.3 |
| mBART・微調整後 | 77K | 434M | 68.2 / 68.2 | 29.7 / 82.1 |
| mBART・微調整前 | 77K | 434M | 70.6 / 70.6 | 29.1 / 80.8 |

Kは千、Mは百万。両者は入力を別のエンコーダーで読む生成モデルで、Sarashinaとは構成が違う。表の一致は集計値の表示精度の範囲内であり、個々の生成文の完全一致を示さない。

[著者実装の頻度集計](https://github.com/asahi417/lm-vocab-trimmer/blob/a4f173bff031d92679450e89a9d2fa44d86dcf5e/vocabtrimmer/vocab_miner.py#L82-L92) と [表・トークナイザの更新箇所](https://github.com/asahi417/lm-vocab-trimmer/blob/a4f173bff031d92679450e89a9d2fa44d86dcf5e/vocabtrimmer/base_trimmer.py#L186-L246) も確認した。頻度で選んだ語と特殊トークン等の旧IDを並べ、入力表と出力表を同じIDで抽出し、トークナイザの語彙も作り直す。削った語の出力を復元する残差は保持しない。元と同じ隠れ状態で残した行のスコアが同じでも、候補を消せばsoftmaxの分母が変わる。再分割で入力自体も変わる場合がある。

### 小型の生成モデルでの反例

- [Bogoychev ら、第3節・表1](https://aclanthology.org/2024.insights-1.17.pdf#page=3) は、OpenAssistantの50問を各言語に人が翻訳し、各入力で使用するトークンを残した上で生成列の一致を調べた。BLOOM-560MでUnicodeの文字種による絞り込みを使うと、英語は250,680→186,752語で元と異なる回答が1/50、中国語は51,584語で16/50だった。中国語のCPU所要時間は全50問で6分29秒→5分54秒。ロードと表の切り出しを含む。回答の相違は正誤の変化と同義ではなく、日本語の実測でもない。
- [COMPACT、表2](https://arxiv.org/pdf/2509.06836#page=6) はC4の256サンプルを校正に使い、稀な語だけでなくFFNの中間チャネルも削る。Qwen2.5-0.5Bで全体の11.13%を削ると7課題平均は50.2→49.0、GSM8Kは34.9→28.7。37.04%を削ると平均35.3、GSM8Kは0.5になった。[表8](https://arxiv.org/pdf/2509.06836#page=9) では、後者の語彙は151,936→49,536、中間幅は4,864→3,456。語彙削減だけの因果効果には分解できない。

### 語彙数が同じでも、日本語の系列長と成績は変わる

[野崎ら、言語処理学会2024、表1・2](https://www.anlp.jp/proceedings/annual_meeting/2024/pdf_dir/A2-6.pdf#page=4) はLlama 2 7B Chatを日本語Wikipediaで継続事前学習した。元の語彙数を保つ置換と、語の追加を比較している。

| 設定 | 語彙数 | 日本語の文字数 / トークン | JCommonsenseQA | JSQuAD F1 | XL-Sum-ja ROUGE-2 |
|---|---:|---:|---:|---:|---:|
| Keep・元の語彙 | 32,000 | 0.85 | 34.85 | 84.34 | 6.77 |
| Embed-Rep・語彙と埋め込みを置換 | 32,000 | 2.01 | 38.70 | 83.81 | 9.75 |
| Extend・語彙を追加 | 52,618 | 2.08 | 39.77 | 82.11 | 11.31 |

語彙数を維持した置換でも、1トークンが表す日本語の長さは倍以上になった。文字数当たりのトークン数、表の行数、回答品質はそれぞれ異なる指標である。

一方、[Fujii らのSwallow、第3.3節と表2](https://arxiv.org/pdf/2404.17790#page=5) はLlama 2に日本語のサブワードを11,176語追加し、43,176語にした。文字列のNFKC正規化も含む。7B・13B・70Bで語彙拡張なしの継続事前学習版と比べると、[第5.1.2節・図4](https://arxiv.org/pdf/2404.17790#page=9) では質問応答の差は規模によって正負が変わり、XL-SumのROUGE-2は全規模で相対約5〜15%下がった。野崎らのXL-Sum-jaは例示3件、Swallowは1件。基盤モデルの設定や学習データも異なるため、両論文の数値を同一条件の再現と扱えない。

## 文献一覧

新たに12件を追加し、既出1件は日本語の文字種別集計に絞って再確認した。比較先は[前回の80件](../2026-12-24-accuracy-preserving-compression/papers.csv)。実装資料とモデル設定は件数に含めない。arXiv公開の原稿には査読前のものも含む。

| 文献（原題を一次資料にリンク） | 前回80件との関係 | 確認箇所 |
|---|---|---|
| [Further Compressing Distilled Language Models via Frequency-aware Partial Sparse Coding of Embeddings](https://aclanthology.org/2024.conll-1.29/) | 追加 | 第2・3節、表2・4・7・8 |
| [GroupReduce: Block-Wise Low-Rank Approximation for Neural Language Model Shrinking](https://arxiv.org/abs/1806.06950) | 追加 | 第3・4節、表3 |
| [Compression of Generative Pre-trained Language Models via Quantization](https://arxiv.org/abs/2203.10705) | 追加 | 第3・4節、表1 |
| [Breaking Token Into Concepts: Exploring Extreme Compression in Token Representation Via Compositional Shared Semantics](https://arxiv.org/abs/2509.17737) | 追加 | 第2節、表2 |
| [OrBIT: Structure-Guided Embedding Compression](https://arxiv.org/abs/2610.10385) | 追加 | 実験条件、表1 |
| [Weight Tying Biases Token Embeddings Towards the Output Space](https://arxiv.org/abs/2603.26663) | 追加 | 第4.1節、表1 |
| [Embeddings Are Overpriced? A Frozen 16 MB Vocabulary for Small and Ternary Language Models](https://arxiv.org/abs/2610.22428) | 追加 | 第2〜4節、表2〜4 |
| [Estimating Silenced Tokens in Quantized LLMs](https://arxiv.org/abs/2611.29536) | 既出 | 第3・5・6節、表2 |
| [Efficient Multilingual Language Model Compression through Vocabulary Trimming](https://aclanthology.org/2023.findings-emnlp.981/) | 追加 | 第4節、表1、著者実装 |
| [The Ups and Downs of Large Language Model Inference with Vocabulary Trimming by Language Heuristics](https://aclanthology.org/2024.insights-1.17/) | 追加 | 評価条件、表1 |
| [COMPACT: Common-token Optimized Model Pruning Across Channels and Tokens](https://arxiv.org/abs/2509.06836) | 追加 | 評価条件、表2・4・8 |
| [大規模言語モデルに対する語彙置換継続事前学習の有効性の検証](https://www.anlp.jp/proceedings/annual_meeting/2024/pdf_dir/A2-6.pdf) | 追加 | 第4節、表1・2 |
| [Continual Pre-Training for Cross-Lingual LLM Adaptation: Enhancing Japanese Language Capabilities](https://arxiv.org/abs/2404.17790) | 追加 | 表1・2、第3.3・5.1.2節、図4 |
