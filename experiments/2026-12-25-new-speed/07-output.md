# 07　コード生成で待ち時間を減らす方法

[全体の要約](../2026-12-25-new-speed.md) ／ [文献検索](index.html) ／ [従来の入力・生成量調査](../2026-12-24-llm-speed-literature/07-prompt-work.md)

**コード補完、ファイル編集、新規の関数作成では、同じ生成器でも削れる仕事が異なる。** 既存のコードがあれば、編集箇所以外をもう一度出す必要がなくなる。新規生成でも余計な解説や2個目の関数を止められる可能性がある。一方、質問の解釈に必要な文字を消したり、関数の最後の行を落としたりすると、短くても利用者が求めた結果にならない。

## どの区間が変わったか

| 研究 | 変わる区間 | 結果を読む際の注意 |
|---|---|---|
| [PIE、表2](https://arxiv.org/pdf/2407.03157#page=7) | 編集前のKVに差し込む計算 | Pythonでの入力変更後の次行補完の一例。後半の位置だけ合わせても前段の文脈による隠れ状態の変化は残る |
| [AdaEdit、表3](https://arxiv.org/pdf/2604.27296#page=8) | 生成する範囲 | 関数差分だけで546.77、さらに全文との選択を学ぶと481.63。全文の648.30に比べて後者は約25.7%のトークン減。論文の「latency」も秒ではなく、最初に変更を反映できるまでのトークン数 |
| [CFGZIP、表1〜3](https://arxiv.org/pdf/2605.29986#page=7) | 文法違反の次候補を除く時間 | C++で制約付きエンジンが加えた時間の大半を取り戻す。無制約の通常生成を2倍にする結果にはならない |
| [Sotto、表3](https://arxiv.org/pdf/2607.09957#page=6) | 入力到着後に残る仕事 | 専用語彙を入れる前は生成部分が104→105 ms。応答全体が短くなった主な理由は前倒しした入力処理 |

### 1　編集前のどこまでを使えるか

[PiのQwen版](../../ja/sarashina/QWEN.md#L13-L19)では、前の質問と**冒頭から同じ部分**を再利用できる。途中を編集すると、後半が同じ文字列でも位置と、それ以前に読んだ内容が両方変わる。PIEが補うのは位置のずれである。既存の接頭辞再利用と同じ精度保証を仮定できない。

[LongCodeZipの長文補完](https://arxiv.org/pdf/2510.00446#page=9)では関数を選んだ後にその中のブロックを選ぶ。生成段階だけを比べると15.70÷6.59で約2.38倍に見えるが、圧縮2.58秒との単純合計を使うと15.70÷9.17で約1.71倍。前処理を含むかによって見え方が変わる。モデル本体の常駐容量を減らす仕組みでもない。

### 2　何個の出力が必要か

[CodeFast](https://arxiv.org/pdf/2407.20042#page=10)は関数の後に不要な出力を続けてしまう条件で効く。対照が必要部分の直後にすでに停止する場合、この余地はなくなる。出力の形式を変える[Token Sugar](https://arxiv.org/pdf/2512.08266#page=9)では、略記の復元に失敗しなくてもPass@1が下がる例がある。トークンの数え方自体が変わるため、復元された同じ単位のコードを比較する必要がある。

[TASC-ft、表5](https://arxiv.org/pdf/2602.24174#page=14)は、定型の出力を追加記号にまとめて微調整する。MASSIVE英語で追加0→250→1,000記号とすると、1件302→260→256 ms、意図とスロットの同時正解率は63.0→64.6→63.4%。語彙を増やす効果は頭打ちになる。同じ論文の別の方式である[TASC-spec](03-verify.md)と合わせて1件とし、索引にはそちらを収録した。

### 3　制約付き生成で何を再利用するか

[CFGZIP](https://arxiv.org/pdf/2605.29986#page=7)では文法検査で同じ扱いになるトークンを事前に分類する。文法に対して同じでも、モデルが与えるスコアまで同じにはならない。[既存の出力層の調査](../2026-12-24-llm-speed-literature/06-output-head.md)で扱う、内積を実行する行数の削減とは作用箇所が異なる。制約を使わないQwen版では、この検査費用そのものが発生していない。

## 採録した原典

年はarXiv初出年。節・表はリンクした本文のもの。旧調査の[Generation with Dynamic Vocabulary](https://aclanthology.org/2024.emnlp-main.1053/)は、同名の[arXiv版](https://arxiv.org/abs/2410.08481)を再計上しなかった。以下のDVAGenはその後の別論文。

| 年 | 原題（一次資料リンク） | 旧調査から増えた知見 | 比較条件と結果（表や節も） | 精度・移植の制約 |
|---|---|---|---|---|
| 2024 | [When to Stop? Towards Efficient Code Generation in LLMs with Excess Token Prevention](https://arxiv.org/pdf/2407.20042#page=10) | CodeFast は軽量分類器で関数完成後の余計な続きを検出し、生成を終了する。 | 表5、学習外のHumanEval系。CodeLlama-7BのPythonはPass@1がともに34.1で2.71倍、Goはともに15.0で2.11倍。 | 継続1個の高速化とは異なる。34BのPythonでは48.8→48.6。EOSの出方、回答の構成、上限で効果が変わる。 |
| 2026 | [To Diff or Not to Diff? Structure-Aware and Adaptive Output Formats for Efficient LLM-based Code Editing](https://arxiv.org/pdf/2604.27296#page=8) | AdaEdit は全文、ブロック、関数のどの単位を返すか学ぶ。行番号で壊れやすい差分を構文の単位で表す。 | 表3、Qwen2.5-Coder-7B、入力コード300トークン超のCanItEdit 80問。全文648.30→関数差分＋AdaEdit 481.63トークン、Pass@1は39.75→40.69%。 | §5.3の待ち時間指標は最初に反映可能になるまでのトークン数。秒ではなく、新規作成には既存の関数がない。 |
| 2024 | [Let the Code LLM Edit Itself When You Edit the Code](https://arxiv.org/pdf/2407.03157#page=7) | PIE は挿入や削除で位置が変わる後半について、Kに掛かった回転を外し、新しい位置の回転を掛ける。 | 表2、A100、RepoBench-C-8kのPython挿入、DeepSeek-Coder 1.3B、XF-F。全再計算192→29 ms、次行の完全一致率22.42→22.30。 | 前の文脈の変化による中間表現の変化までは直せない。単純な流用は23 msでも完全一致率7.32。 |
| 2026 | [Accelerating Constrained Decoding with Token Space Compression](https://arxiv.org/pdf/2605.29986#page=7) | CFGZIP は文法にとって同じ遷移を起こすトークンをまとめ、許可マスクの計算を省く。 | 表1〜3、Qwen-4B、C++で151,936語→3,057クラス。LLM込みの平均はXGrammar2が5.14秒、併用2.55秒、制約なし2.48秒。 | 論文の比較で元の文法エンジンとバイト一致。事前処理69.2秒。全語彙のロジット計算を省けるという結果ではない。 |
| 2025 | [Type-Constrained Code Generation with Language Models](https://arxiv.org/pdf/2504.09246#page=18) | 型が成り立つ候補だけを残すと、構文や型エラーによる再試行を抑え得る。1回ごとの費用も比較できる。 | 表4、Qwen2.5 32Bの合成1問の中央値。HumanEvalは7.3秒で制約なしより39.6%増、MBPPは4.9秒で54.8%増。 | 型の正しさと実行結果の正しさは異なる。1回の生成時間が長くなる反例。 |
| 2025 | [Token Sugar: Making Source Code Sweeter for LLMs through Token-Efficient Shorthand](https://arxiv.org/pdf/2512.08266#page=9) | Token Sugar は頻出する長いコード片を可逆な略記にし、その略記を出せるように学習する。 | 表II、Qwen2.5 1.5Bの生成で11.2%のトークン節約。Pass@1は26.2→25.6%、略記の展開失敗は0。 | 展開の成功と元モデルの出力の一致は別。学習用コードを変換したときの15.1%と区別。 |
| 2024 | [AI Coders Are Among Us: Rethinking Programming Language Grammar Towards Efficient Code Generation](https://arxiv.org/pdf/2404.16333#page=7) | SimPy は人間が読みやすいPythonの文法・書式の一部を、生成負担の低い構文に変換する。 | 表2、同一コーパスでCodeLlamaのトークナイザーでは0.97B→0.84Bで13.5%減、GPT2では34.7%減。 | 表3で学習条件によりPass@1が上下。Qwenの辞書で同じ節約率になるとは限らない。 |
| 2026 | [Context-Aware Subtitle Translation on CPU: Deployment-Driven Training, Evaluation, and Latency Design](https://arxiv.org/pdf/2607.09957#page=6) | Sotto は次の入力が届く前に確定済みの履歴を出力ゼロで処理する。字幕を待つ時間を使う。 | 表3、Sotto-0.6B、Core i5-13500。字幕到着後の平均265→182 ms、p95は388→312 ms。さらに専用語彙を使って平均140 ms。 | 初めの差には処理の前倒しが含まれる。入力が変わると再利用できない。専用語彙の効果とは区別する。 |
| 2025 | [LongCodeZip: Compress Long Context for Code Language Models](https://arxiv.org/pdf/2510.00446#page=9) | LongCodeZip は指示に対する関数の寄与を比べてから、関数内のブロックを予算に合わせて選ぶ。 | 表IXの解説、長いコード補完、Qwen2.5-Coder-7B。生成段階が15.70→6.59秒、圧縮に別途2.58秒。 | 圧縮も足すと9.17秒。入力が短ければ費用が勝る。全ての依存関係を保存する保証はない。 |
| 2024 | [Less is More: DocString Compression in Code Generation](https://arxiv.org/pdf/2410.22793#page=14) | ShortenDoc はコード生成用の仕様文の中で、圧縮できる語を選別する。 | §5.1、HumanEvalで仕様文を30%短縮。DeepSeekCoder-6.7Bなどでは未圧縮よりPass@1が上がった。MBPPは38%、CodeHarmonyは25%の条件。 | 各データで削減率を選んだ比較。日本語での境界条件の保全や端末上の短縮時間は不明。 |
| 2025 | [zip2zip: Inference-Time Adaptive Tokenization via Online Compression](https://arxiv.org/pdf/2506.01084#page=9) | zip2zip はLZWで直前までの頻出列を新しいトークンにし、入出力の埋め込みを動的に作る。 | 表5、Phi-3.5-4B、Apple M1、入力512＋出力256でdecode 7.5→10.1 token/s。入力256ではprefill 165.0→145.5に低下。 | 生成中も新しい記号を扱えるよう学習が要る。異なる分割を比べるなら復元したバイト数と所要時間も必要。 |
| 2025 | [DVAGen: Dynamic Vocabulary Augmented Generation](https://arxiv.org/pdf/2510.17115#page=6) | DVAGen はフレーズの検索と生成をバッチ化。語数に加えて復号済みのUTF-8バイト毎秒で比べる。 | 図7、Qwen3-0.6Bを生成と句の符号化に計2本使用。単件ずつ処理する動的語彙手法に対し、バッチ処理で約7倍の生成効率。 | 7倍は単一の要求時間を表さない。2本分の常駐と検索が必要。 |
| 2025 | [AdaptiVocab: Enhancing LLM Efficiency in Focused Domains through Lightweight Vocabulary Adaptation](https://arxiv.org/pdf/2503.19693#page=9) | AdaptiVocab は特定分野でよく続く記号を語彙に入れ、埋め込みを適応させる。 | §5・表2、最大3トークンの列、変更1万項目。Mistral-v0.3等で入力22.9〜27.9%、出力24.9〜27.6%減。 | 学習前の新しい埋め込みでは品質が低い。節約したトークンの割合は速度比と同一ではない。 |
| 2026 | [Reasoning in Fewer Tokens: Concept-Normalized Multilingual Scratchpads and Reversible Model-Adaptive Reasoning Codes](https://arxiv.org/pdf/2611.27326#page=1) | 頻出する推論中の表現を専用文字に可逆置換し、その表現で推論できるよう自己蒸留する。 | 要旨・表5、Llama-3.1-8BとQwen2.5の14B・32B、4課題。生成トークンは平均14.7%減、正答率も平均1.6ポイント低下。 | 可逆なのは文字列の符号。vLLMのバッチ評価で所要時間の優位は確定しない。 |
| 2026 | [Executing as You Generate: Hiding Execution Latency in LLM Code Interpreters](https://arxiv.org/pdf/2604.00491#page=8) | EAGER は出力中に構文木から完結した部分を認識し、後続の生成とインタプリタの処理時間を重ねる。 | PandasPlotBench、Gemini-3.1。エラーのない実行で生成から実行完了まで1,440→903 ms。 | 結果を実行まで含めて受け取る場合の比較。コードを表示するだけの用途にはこの差はない。 |
| 2026 | [Shorter Sequences, Faster Models: Sequence Length Compression as a Stackable Primitive for LLM Training and Inference](https://arxiv.org/pdf/2612.02368#page=11) | 埋め込みと本体の間の正規化・射影で、系列を束ねた状態のまま処理できるよう事前学習する。 | §5.2・図4、537M、A100。履歴32K〜65KでKV量を1/8に揃えると、GQA単独も系列圧縮の組み合わせもMHA比で約7倍のdecodeスループットに集まる。 | 速度用モデルはランダム初期化、学習長は8K、比較元が少なくとも4系列を載せられる長さで報告。短い単一要求への倍率ではない。 |
