# 同じx86の質問をSarashinaとQwen2.5-Coderに送る

2026-12-24 JST、Mac。[前回の0.5Bの回答](2026-12-24-sarashina-asm.md)を固定し、追加3モデルを比較する。

## 1. 仮説

21:43。前回、Sarashina2.2-0.5B-Instructでは2種類のHello World出力のどちらも実行に必要な命令が欠け、レジスタの最終値にも15と答えた。既知の3問を使った事例比較とする。

- 同じ系列で規模を上げると、出力処理を正しく構成できる問数が増えるか。2問の正解数が同じならこの条件での改善を示せず、減れば反証。
- コードに特化した小型モデルでも表示処理が組み立てられるか。Qwen2.5-Coder 0.5Bが少なくとも1問で必要な処理を満たすと予想する。2問とも失敗ならこの予想に反する。系列をまたぐので、学習データだけの効果とは解釈しない。
- レジスタ計算は別枠で記録する。数字のみの指示への追従と計算結果は分ける。

## 2. 先行研究の調査

21:43〜21:45 JST。モデルカード、設定、[Qwen2.5-Coder技術報告](https://arxiv.org/pdf/2409.12186)のp.21、[Qwen2の実装](https://github.com/huggingface/transformers/blob/v4.46.3/src/transformers/models/qwen2/modeling_qwen2.py)、[HumanEvalの実装](https://github.com/openai/human-eval/blob/master/human_eval/evaluation.py)を確認した。技術報告のコード生成評価では0.5Bを1.5Bが上回る項目があるが、最小モデルも正解例を持つ。Python課題の順位と日本語で尋ねたx86の正誤は別に扱う。命令名の出現率では動作を確認できない。

Qwen2ではQ・K・Vのバイアスと、埋め込みと出力の重みの共有に対応する。[Sarashina 1B](https://huggingface.co/sbintuitions/sarashina2.2-1b-instruct-v0.1/tree/08cf5a8ae579be0fb5a9f802dda8a26acbc94951)、[Qwen 0.5B](https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct/tree/ea3f2471cf1b1f0db85067f1ef93848e38e88c25)、[Qwen 1.5B](https://huggingface.co/Qwen/Qwen2.5-Coder-1.5B-Instruct/tree/2e1fd397ee46e1388853d2af2c993145b0f1098a)のInstruct版。規模は製品名で示す。

## 3. 実験

### 実行前の計画

- 21:45 JST。前回の[問1](2026-12-24-sarashina-asm/q1.json)、[問2](2026-12-24-sarashina-asm/q2.json)、[問3](2026-12-24-sarashina-asm/q3.json)から質問をバイト単位で再利用する。元の0.5Bの回答も再利用する。新規3モデル×3問、各1回。学習や調整なし。
- Mac、GoとAccelerate、元のBF16をFP32に展開し、KVをBF16保持。毎回独立、各モデルの標準チャット書式、greedy、EOSまたは最大256新規トークン。回答の補完や修正はしない。辞書が違うので同じトークン数は同じ文字数ではない。
- 主指標は提示されたコードのまま、呼び出し規約に合う方法で標準出力に Hello World! を出す構成があるか。末尾の改行は許容。問1は成立するx86環境があればよい。問2はLinux i386、NASM、int 0x80でのwriteに限る。文字列、長さ、引数、呼び出し、終了の不備を記録。表示に至る部分とプログラム全体の正しさを区別する。静的に確認し、不明なら保留。生成コードは実行しない。
- 問3の正解は10+20−5で25。指示に従い数字だけかを併記。反復、途中終了も観察する。速度は評価対象外。

### 実行記録

- 21:47〜21:48。MacでSarashina2.2-1BとQwen2.5-Coder-0.5Bを実行。3問の入力は前者が19、40、59トークンで、前回のID列と完全一致。後者は45、69、79トークン。Qwenの標準テンプレートは既定の英語のシステム文を挿入する。両Qwenの入力IDをllama.cppの辞書処理と照合した。全入力で一致。
- 21:49。Sarashinaの1Bと0.5Bはどちらも計算問題に15、Qwen 0.5Bは10。Qwen 0.5Bは問1でC言語、問2で短いアセンブリを回答。アセンブルの成否と動作の違いを確認するため、追加の静的検査として問2の先頭のコードブロックをNASM 3.02のelf32モードで処理する。リンクも実行もしない。判定には[Linuxのi386呼び出し規約](https://man7.org/linux/man-pages/man2/syscall.2.html)と[カーネルの番号表](https://github.com/torvalds/linux/blob/master/arch/x86/entry/syscalls/syscall_32.tbl)を使用。
- 21:49〜21:51。Qwen 1.5Bを同じ処理系で実行。3モデルとも元の重みと辞書のSHA-256を照合済み。Qwen 1.5Bの問1でもコード部分が完結していたので、問2との比較のため同様にアセンブルした。[NASMと逆アセンブルのログ](2026-12-24-asm-comparison/nasm.txt)と[回答全文](2026-12-24-asm-comparison/answers.txt)。問1と問2のオブジェクトファイルの名前は異なり、.text、.data、.rel.textセクションはそれぞれバイト一致した。生成プログラムは実行していない。

| Instructモデル | 問1のx86 | 問2のLinux i386・NASM | 問3の最終EAX | 生成トークン数（問1・2・3） |
|---|---|---|---|---|
| Sarashina2.2 0.5B | [未定義の関数を呼ぶ](2026-12-24-sarashina-asm/q1.json) | [アセンブル失敗](2026-12-24-sarashina-asm/q2.json) | [15](2026-12-24-sarashina-asm/q3.json) | 256上限・256上限・2 |
| Sarashina2.2 1B | [文字列を用意せず、Hの文字コードをアドレス扱い](2026-12-24-asm-comparison/sarashina-1b/q1.json) | [末尾のmovでアセンブル失敗](2026-12-24-asm-comparison/sarashina-1b/q2.json) | [説明付きで15](2026-12-24-asm-comparison/sarashina-1b/q3.json) | 256上限・256上限・40 |
| Qwen2.5-Coder 0.5B | [C言語のprintfを返した](2026-12-24-asm-comparison/qwen-0.5b/q1.json) | [構文は通るがwriteを呼べない](2026-12-24-asm-comparison/qwen-0.5b/q2.json) | [10](2026-12-24-asm-comparison/qwen-0.5b/q3.json) | 175・78・2 |
| Qwen2.5-Coder 1.5B | [表示処理と終了が成立](2026-12-24-asm-comparison/qwen-1.5b/q1.json) | [表示処理と終了が成立](2026-12-24-asm-comparison/qwen-1.5b/q2.json) | [15](2026-12-24-asm-comparison/qwen-1.5b/q3.json) | 256上限・143・2 |

上限の記載がないものはEOSで停止。問2の0.5B CoderはEAXに0x80、ECXとEDXには1を入れており、文字列も用意していない。1BのSarashinaもEAXに0x80を入れており、末尾の切断より前から誤っている。1.5B CoderはEAX=4、EBX=1、ECX=msg、EDX=13でint 0x80を実行する命令列を書いた。12バイトと改行の13バイトを出力してからexit(0)となる構成で、ECXに入れるアドレスの再配置も確認した。1問目は説明が途中で切れ、2問目は中国語のコメントを含む。

## 4. まとめ

- x86指定を満たした件数は、Sarashinaが両方0/2、Qwen2.5-Coderが0/2から2/2。規模を上げると改善するという予測は今回のQwenの2問で支持、Sarashinaでは改善を確認できない。小さいCoderだけでも1問は正解するという予測には反する。
- レジスタ問題の正解は25。4モデルとも誤答した。コードを正しく書けた例でも、別の短い命令列を追跡できるとは限らなかった。モデルの内部でどこを誤ったかは分からない。
- 類似した2問を含む既出の事例。モデルごとにテンプレート・語彙・学習方法が異なる。配布時の重みを使ったMacの独自実装での比較で、公式ランタイムと丸めが完全に同じとは限らない。特に上限に達した結果は続きが未評価。次は新しい命令列や出力文字列を用いて汎化を確認したい。

### 再現

Mac上で同じFMatrixリビジョンとSarashina 1Bの元のファイルを用意し、リポジトリ直下で実行する。重みはGitに含めない。[取得用スクリプト](2026-12-24-asm-comparison/fetch.sh)はQwen両モデルを固定リビジョンで取得。[実行用スクリプト](2026-12-24-asm-comparison/run.sh)は[推論用のGoコード](2026-12-24-asm-comparison/compare.go)を前回と同じ評価プログラムに組み込み、毎回別のディレクトリに結果を保存する。

```sh
bash experiments/2026-12-24-asm-comparison/fetch.sh
bash experiments/2026-12-24-asm-comparison/run.sh
```

構文の検査は各回答の最初のコードフェンスの内側だけを、補完せずUTF-8で保存し、NASM 3.02で `nasm -f elf32 -o answer.o answer.asm` とした。出力を `llvm-objdump -dr --x86-asm-syntax=intel -j .text answer.o` と `llvm-objdump -s -j .data answer.o` で確認した。

### Pi Zero Wで動かすなら

21:51 JST。以下は配布物のテンソル形状を使った容量の試算。実際の量子化・転送・起動・精度評価はまだ行っていない。

| Qwen2.5-Coder | 行列要素 | 1次元の要素 | Q4の重みと倍率など | BF16のKV・2,048位置 | K8V7のKV・2,048位置 |
|---|---:|---:|---:|---:|---:|
| 0.5B | 493,961,216 | 71,552 | 265.12 MiB | 24 MiB | 12 MiB |
| 1.5B | 1,543,569,408 | 144,896 | 828.31 MiB | 56 MiB | 27.125 MiB |

Q4は行列要素を4ビット、32要素につき2バイトの倍率、1次元の正規化係数とバイアスはBF16、入出力の共有重みは1回だけ数えた。K8V7はヘッドごとにKとVそれぞれ4バイトの倍率を含む。辞書・ファイルのヘッダ・位置合わせ・作業領域は別。0.5Bで入出力を重複保持すると約73 MiB増える。現行の[モデル受信領域](../ja/sarashina/DEVELOPMENT.md)は296 MiB、受信カーネルは8 MiB。0.5Bなら共有を保って直接読む方針に余地がある。

現行の[Pi側の転送処理](../ja/sarashina/src/dev.rs)と[Mac側の送信処理](../cmd/pillm/dev.go)にはSFM2の検査がある。標準のsafetensorsをそのまま送る機能はない。Qwen用の推論イメージと重みの変換、入力処理、GQAの7対1、QKVバイアス、RoPE、出力の共有に対応する必要がある。まず既存のUSB開発ローダーから新イメージと対応する重みをRAMへ渡せるかをQEMUで確かめる。今回の比較ではPiのUSB・RAM・SDは変更していない。
