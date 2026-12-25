# Qwen2.5-Coder 0.5B Instruct を Pi Zero W で使う

対象は初代 Raspberry Pi Zero W（BCM2835、512 MiB）。[RAM更新に対応した開発用SD](DEVELOPMENT.md)と、MacからのUSBデータ接続が必要。SDには元のSarashinaを残す。PiにはLinuxもPythonも不要。

## 手元のビルドで始める

```sh
cd ~/Documents/ChatGPT/pi-llm
./build/pillm dev chat --qwen --ram --keep-open --reuse --length 128
```

手元の実機で初めてモデルを切り替えたときは、USB転送と検査で約6分27秒かかった。起動中のイメージとモデルが同じなら転送は0バイト。変わったときだけRAMを更新する。電源を切るとSD版に戻るので、もう一度同じコマンドを実行する。すでにQwenが動いていて更新したくないときは `--ram` を外す。転送・対話中は別のプロセスから同じUSBを開かない。

- `--keep-open` でUSB接続を保つ。各行は独立した質問。前の回答は次の質問には渡さない。
- 特に指定しなければ常に最高スコアのトークンを選ぶ。候補を変えてみたいときは `--sample` を付ける。表示したシードを `--sample=42` のように指定すると固定できる。どちらもモデルの転送や再学習は不要。
- 同じ一文が繰り返されるときは[先読み付きの反復ペナルティ](#先読み付きの反復ペナルティ)も試せる。専用のRAM版で `--repeat-penalty=1.20 --repeat-ngram=4` を使う。
- `--reuse` は同じセッションの直前の質問と一致する冒頭のKVだけを再利用する。全く同じ質問でも最後の位置は再計算する。
- `/length 256` で生成上限の変更、`/quit` で終了。`--ram` 付きでは `/status`、`/plan`、`/reload` も使える。
- 通常は最初の質問でGPUを検査してから使う。GPUの誤差・応答の検査が通らない場合は処理を止める。ARMのみで実行するには `--cpu` を追加する。
- 質問の上限はNFC正規化後のUTF-8で16,384バイト。会話用の制御文を含む入力と生成上限の合計は4,096トークンまで。日本語1文字が複数トークンになる場合もある。
- `first` は入力処理から最初の出力までのPi内時間。`decode` は2番目以降の予測数をその区間の秒数で割った値。終了記号を含む。初回の転送とGPU照合は別計測。

たとえば `Goで整数を2倍にする関数を書いて。コードのみ。` と入力する。質問を送るときのオプションは質問文の前に書く。`--trace` で入力ID、出力ごとのIDとスコア、クロック、経過時間を記録できる。質問の内容を復元できるので、ログの取り扱いに注意する。

1回だけ質問する場合や、改行を含むソースコードを渡す場合は `ask` を使う。生成したプログラムは自動実行しない。

```sh
./build/pillm dev ask --qwen --length 64 'Write a C function that squares an int. Code only.'
./build/pillm dev ask --qwen --length 32 '次の関数の戻り値は？ 数字だけで答えて。
int f(void) {
    return 7 * 6;
}'
```

転送の見積もり、RAMへの転送、状態表示を個別に行う場合は次の通り。更新中に通信が切れても、Piが通電したままなら同じビルドで同じコマンドを再実行すると確認済みの位置から再開できる。

```sh
./build/pillm dev plan --qwen --if-changed
./build/pillm dev run --qwen --if-changed
./build/pillm dev status
```

Sarashinaの高速版へ戻す場合はUSB経由で次のコマンドを使う。元モデルはSDから読み取り、SDへの書き込みは行わない。

```sh
./build/pillm dev chat --kv-fast --ram --keep-open --reuse --length 128
```

## 変換とビルド

リポジトリ直下から実行する。Go、Apple Command Line Tools、LLVM、LLD、Rust nightly と rust-src の準備は[開発環境](DEVELOPMENT.md)と共通。CLIはCGO無効。変換時の較正にGoからMacのAccelerateを用いる。Piの計算はMacのBLASに依存しない。

```sh
export DEVELOPER_DIR=/Library/Developer/CommandLineTools
export PATH="/opt/homebrew/opt/llvm/bin:$PATH"
make qwen-fetch
make qwen-zero
make qwen-test
make qwen-sim-test
./build/pillm dev sim --qwen --trace --length 4 '1+1は？ 数字だけで答えて。'
```

`make qwen-sim-test` には qemu-system-arm が必要。SDやUSBを開かずに、ARM起動、重みの検査、長すぎる入力の拒否と再質問、終了記号、プレフィックスの再利用を確認する。QEMUの速度はPiの速度とは別に扱う。

手元にないファイルだけを[配布元](https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct/tree/ea3f2471cf1b1f0db85067f1ef93848e38e88c25)から取得する。0.5Bの重み・辞書・設定・ライセンス計6点のサイズとSHA-256を検査する。検査に失敗した既存ファイルは自動で上書きしない。すでにMacの比較で取得した場合は同じディレクトリを利用する。変換時にもモデルとトークナイザーのSHA-256を照合する。取得先は `build/asm-comparison/qwen-0.5b`、変換先は `build/qwen`。重みの再配布は行わない。原配布物のライセンスは取得先のLICENSEを参照。

`make qwen-compare` は独自の3方式を比較し、選択用のKLが一番小さい方式を出力する。`make qwen-zero` の標準は今回選んだC。比較後に別の方式を選んだ場合や `model.sfm` を作り直したときは、対応するヘッダーを含むよう `make qwen-kernel` を実行する。`make qwen-refine` は追加の2方式を比較し、`build/qwen/refinement` に記録する。起動するモデルは変わらない。照合方法と限界は[実験記録](../../experiments/2026-12-24-qwen-coder-zero.md)に記した。

## 10トークン/秒を目指した実験版

`make qwen-trio` は起動イメージだけを別のディレクトリに作る。QW41 C と語彙は標準版と同じ。初めてなら前節でモデルと開発用USBローダーを用意する。ビルド済みなら、再起動後は最後の2行で実験版に戻せる。

```sh
make qwen-trio
./build/pillm dev run --if-changed build/qwen-trio/boot/kernel.img build/qwen/boot/model.sfm
./build/pillm dev chat --qwen --keep-open --reuse --length 256
```

既に実験版がRAM上で動いている間は最後の行だけでよい。対話時の `--ram` は標準の `build/qwen` を選ぶので、実験版で対話するときは外す。同じ重みがRAM上に残っている間はイメージだけを転送する。転送を伴わずに調べるには上の `dev run` を `dev plan` に変更する。標準に戻すときは `./build/pillm dev run --if-changed --qwen`。電源を切るとSDの内容に戻る。

|ビルド|何を試すか|
|---|---|
|`qwen-zero`|標準。1位置ずつ全語彙を計算する|
|`qwen-strict`|標準と同じ積和順で2位置を同時に照合する。全語彙を計算する|
|`qwen-full`|重みをまとめて読み、GPUでAttentionを計算する。全語彙を計算するが演算順が変わる|
|`qwen-speed`|頻出語と履歴から候補を選び、不確かなときに全語彙を計算する|
|`qwen-search`|軽い索引で追加候補を選び、元の896次元で採点し直す。特に不確かなら全語彙を計算する。2ヘッドで履歴の読み出しを共有する|
|`qwen-trio`|searchと同じ候補検索。2位置のときに同じ履歴を使う7ヘッドを3本、2本、2本に分ける|
|`qwen-recall`、`qwen-trio-recall`|それぞれsearch、trioと同じGPU分担で、頻出語だけで即決する経路を外す|

速度向けの4版は**近似**。提案された語は本体の計算で一致を確認してから使うが、本体の出力層でも候補を絞っている。まれな語が候補に含まれないことがある。初回、`--sample`、`--cpu` では先読みと候補の絞り込みを使わない。最初のGPU検査時には索引を一度だけ構築する（この実機で約5.75秒）。GPU検査、RAM転送、索引の構築は `first` と `decode` の外。

実機の未使用4問を3回ずつ、入力再利用なし・greedy・各48個で比較。通常版は6.42、speedは9.11、searchは**10.91トークン/秒**。searchの初回は平均4.25秒、入力込みは5.61トークン/秒。選択した576個は通常版と同じで、次点には15件の差があった。長文の開発例であるGoのLRUキャッシュでは、通常版からtrioへの変更で256個が5.70→10.03、512個が5.08→10.26トークン/秒。いずれも同じ区間の平均値。個々の質問や全区間で10を超えるとは限らない。[調査・測定記録](../../experiments/2026-12-25-qwen-10tps.md) と [ビルド別の検証手順](../../experiments/2026-12-25-qwen-10tps/README.md) も参照。

別の未使用4問を同じ方法で測ったときの継続生成は、標準6.38、search 10.95、trio **11.01**、trio-recall **10.76** トークン/秒。trioの初回は平均4.69秒、入力込みで5.36トークン/秒。trioとtrio-recallはいずれも標準と選択576件が一致し、次点が異なったのは21件と3件。Macの固定文脈7,943か所では、標準の最尤語を候補から落としたのが10件と8件だった。trio-recallを試す場合は上のビルド名とイメージのディレクトリ名をともに `qwen-trio-recall` に変える。いずれもプログラムの正しさを保証するものではない。

[対話用のtrioを使った再測定](../../experiments/2026-12-25-qwen-10tps/trio-summary.log) では、3組の計12問を1回ずつ流して継続生成6.40→11.00トークン/秒、入力込み4.04→5.53トークン/秒。各問は9.76〜12.09トークン/秒で、11問が10以上だった。`--sample=42` は先読みと語彙の絞り込みを使わず、Cの短い例で7.07トークン/秒だった。

trioの確認用イメージは7,132,188バイト、CRC32 `b6aa8a4d`。手元で再生成したイメージと比較する場合は `dev plan` を使う。検索に使う圧縮済みの表は11.43 MiBで、RAM上にあるQW41からGPU検査時に作る。今回の初回の表作成には約5.75秒かかった。KVは標準と同じ48 MiBを確保する。

## FFNと重みの読み出しを変えた実験版

同じQW41 C、同じ語彙・先読み・候補検索、KVはBF16で4,096トークン。通常版と `qwen-trio` のビルドはそのまま使える。FFNは各層で入力を広げてから元の幅に戻す部分。二つの射影の端数を一緒に計算し、残りをGPUが処理している間にARMで先に届いた結果を処理する。

|ビルド|[実験の名前](../../experiments/2026-12-25-qwen-15tps/README.md)|実機での継続生成|入力込み|最初の1個までの平均|trioとの一致|
|---|---|---:|---:|---:|---|
|`qwen-trio`|trio|11.11個/秒|6.08個/秒|4.084秒|比較の基準|
|`qwen-trio-overlap`|tight|11.39個/秒|6.14個/秒|4.107秒|1位と2位のID・点数が268個すべて一致|
|`qwen-trio-stream`|read2|12.03個/秒|6.34個/秒|4.085秒|両順位のIDは268個すべて一致。両点数のビット一致は3個|

開発用5問を各1回、入力の再利用なし、greedy。継続生成は最初の1個を除いた計263個の合算。上の数字は実機で測れた時点のイメージの記録。再ビルド版はQEMUで確認した。いずれもtrioと同じく候補を絞るので、どんな入力でも全語彙版と同じになる保証はない。

**点数の再現を優先する場合**は `overlap`。長文と以前の12問も含めた1,100個でtrioと両順位・点数がすべて一致した。この段階で最速だったのは `stream`。Attentionの投影で和を取る順番も変え、モデル内の読み取り専用の重みだけGPUのL2に新しく入れないようにした。後述の4問でも基準版として測定した。

以下はMacでのビルドとQEMUの確認だけを行う。準備は[変換とビルド](#変換とビルド)を参照。

```sh
make qwen-trio-overlap qwen-trio-stream
bash experiments/2026-12-25-qwen-15tps/smoke.sh qwen-trio-stream
```

起動ファイルはそれぞれ `build/qwen-trio-overlap/boot/kernel.img` と `build/qwen-trio-stream/boot/kernel.img`。実機で選ぶ場合は上の `dev run` の起動ファイルだけを差し替える。モデルは `build/qwen/boot/model.sfm` を共用する。QEMUの対話はCPU経路を通るので、GPUの速さは比較できない。

別の試作で完全にキャッシュを迂回するとGPUがタイムアウトした。その設定はビルドで拒否する。GPUが応答しない状態で `DEV error idle` が出たら、RAMへの切り替えを繰り返さず、給電をすべて切ってから開発用SDで起動し直す。[比較の詳細と失敗時の記録](../../experiments/2026-12-25-qwen-15tps.md)。

## FFNを1536行ずつ処理する版

**継続生成の速さを優先するなら `qwen-trio-ffn-span`**。QW41 Cの重みと倍率、候補の選び方は従来の `read2` と同じ。FFNで入力を何度も読む手間を減らし、gateとupの重みをGPUの計算順に合わせてRAM内で並べ替える。SDのモデルと起動ファイルは変えない。

```sh
make qwen-trio-ffn-span
./build/pillm dev run --if-changed build/qwen-trio-ffn-span/boot/kernel.img build/qwen/boot/model.sfm
./build/pillm dev chat --qwen --keep-open --length 128
```

すでにこの版がRAMで起動していれば最後の1行だけでよい。`dev chat` に `--ram` を付けると標準版の転送が選ばれる。電源を切った後にこの実験版へ戻すには2行目から実行する。

調整に使わなかった4問を順番を変えて各3回、最大48個、greedy、入力再利用なしで測定。初回の転送・起動検査は除外し、最初の1個を除く564個の合計を機器内の経過時間で割った。開発用5問とは別の集合。

|呼び名|実機の継続生成|入力込み|最初の1個まで|
|---|---:|---:|---:|
|`qwen-trio`|11.085個/秒|5.25個/秒|4.906秒|
|従来の `read2`（`qwen-trio-stream` 相当）|12.017個/秒|5.44個/秒|4.912秒|
|`qwen-trio-ffn`（768行）|12.372個/秒|5.49個/秒|4.937秒|
|`qwen-trio-ffn-span`|12.493個/秒|5.53個/秒|4.917秒|

2つのFFN版は1位・2位のIDと点数のビットが最初の1個も含む576個で `read2` と一致。`qwen-trio` は両順位のIDが一致し、点数のビットには差があった。質問別の継続速度は11.14〜13.60個/秒で、15個/秒には届かなかった。速度の差は主に生成中に出ており、最初の待ち時間はほぼ同じ。別にGoでLRUキャッシュを実装する既出の1問を256個生成したときは、`read2` 10.704、`ffn` 10.910、`ffn-span` 10.960個/秒だった。[結果と限界](../../experiments/2026-12-25-qwen-ffn-redesign.md)と[4方式の対応・再現手順](../../experiments/2026-12-25-qwen-ffn-redesign/README.md)。

## 先読み付きの反復ペナルティ

実験版 `qwen-trio-penalty` は `qwen-trio-ffn-span` と同じ4bitの重み、4,096トークンのKV、先読みと候補検索を使う。今回の回答の中で繰り返した候補の点数を下げ、本体の判定に通った先読みだけを採用する。質問や前の回答は減点の対象外。何度使っていても1ステップにつき同じIDを減点するのは1回。候補の禁止や強制終了はしない。

初回は[モデルを変換](#変換とビルド)してから実行する。電源を切った後の再転送は2行目だけでよい。

```sh
make qwen-trio-penalty
./build/pillm dev chat --qwen --ram --keep-open --length 256 --repeat-penalty=1.20 --repeat-ngram=4
```

`./build/pillm dev status` が `greedy_penalty=true` を返す間は、次のコマンドで直ちに試せる。対話を終えるには `/quit`。別のプロセスから同時にUSBを開かない。

```sh
./build/pillm dev chat --qwen --keep-open --length 256 --repeat-penalty=1.20 --repeat-ngram=4
./build/pillm dev ask --qwen --length 256 --repeat-penalty=1.20 --repeat-ngram=4 'Goでhello worldやって'
```

|実験条件|起動済みの版に渡すオプション|どの候補を減点するか|
|---|---|---|
|A|指定なし、または `--repeat-penalty=1.00`|減点なし|
|B|`--repeat-penalty=1.05`|生成済みの全ID|
|C|`--repeat-penalty=1.10`|生成済みの全ID|
|D|`--repeat-penalty=1.20 --repeat-ngram=4`|直前の3個に続けると、すでに出た4個の並びが完成するID|

Pi Zero Wで別の8問を2巡したときは、AからDで継続生成12.93→12.17個/秒、4個の並びの重複率35.74→15.82%だった。長さを同じに揃えても26.12→10.91%。説明文には誤答や同じ意味の言い換えが残る。

係数は1.00〜2.00、小数第2位まで。正の点数は割り、負の点数は掛ける。`--repeat-ngram` は1か4で、既定は1。`--sample` との併用は不可。CPUとQEMUで補正の挙動を試すこともできるが、先読みは実機のCPU+GPU Yで働く。`--trace` の `repeat_x100` は係数の100倍、`repeat_n` は並びの長さ、`verified / proposed` は実際の先読み採用数と提案数。

**RAM版の選択に注意。** `--qwen --ram` は通常は標準版を選ぶ。`--repeat-penalty` を明示した場合に限り、1.00でも専用版を選ぶ。同じ起動イメージで比較するときは起動後の `--ram` を外す。起動時に古い版が動いている場合は `make qwen-trio-penalty` でCLIも更新してから上の初回手順を使う。[実験記録](../../experiments/2026-12-25-qwen-trio-penalty.md)と[ログの見方](../../experiments/2026-12-25-qwen-trio-penalty/README.md)。

## 標準版の実機で測った時間

初代Zero W 1台で、同じ4bitの重みを使って比較した。入力の再利用は切り、greedyで1件ずつ生成。最初の1個が出るまでを「初回」、2個目以降の個数をその所要時間で割った値を「継続」とした。初回は入力の処理を含む。起動・転送・起動後最初のGPU照合は表の外。

|実機での課題|初回の平均、旧版 → 高速版|継続、旧版 → 高速版|高速版の入力処理込み|
|---|---:|---:|---:|
|調整に使わなかった3問、各3回、各48トークン|8.06 → 4.52秒|2.56 → **6.40** トークン/秒|4.05トークン/秒|
|GoでLRUキャッシュ、68入力、256出力、1回|10.51 → 5.71秒|1.98 → **5.70** トークン/秒|5.07トークン/秒|
|同じ入力で512出力、1回|10.51 → 5.71秒|1.58 → **5.08** トークン/秒|4.82トークン/秒|

3問の432個とLRUの256個・512個は、選択したID、次点と両スコアのビットがすべて旧版と一致した。LRUの193〜256個目は5.22、449〜512個目は4.27トークン/秒。文脈が伸びると参照するKVが増え、速度も変わる。[測定条件と記録](../../experiments/2026-12-25-qwen-5tps.md)と[集計コマンド](../../experiments/2026-12-25-qwen-5tps/README.md)を参照。

`make qwen-zero` の標準は `qwen-fast`。旧版と高速版はともにCPU＋GPUの表示が `Y` になる。`./build/pillm dev plan --qwen --if-changed` で手元のビルドと一致していれば `action=keep` が表示される。QPUが次の行列を処理する間にARMでAttentionの一部や出力候補の選択を進める。GPUの結果は全要素で有限値を検査する。入力の複数位置を処理する時は同じ重みを2または4位置で共有する。QW41は従来と同じで、元の実行方式（Y1）に戻すときは `make qwen-kernel QW_FEATURES=qwen-shared`、高速版に戻すときは `make qwen-kernel` を実行してから冒頭の `--ram` 付きコマンドで切り替えられる。

## 標準版の計算とメモリ

|項目|実装|
|---|---|
|重み|493,961,216個の行列要素を4bit、32個ごとにFP32倍率を1つ。正規化とbiasの71,552要素は元のBF16をFP32に拡張|
|ファイル|64バイトのヘッダー込み309,012,032 B。入出力を共有して1度だけ保存。USBローダーの先頭5バイトに続くQW41で専用配置を識別|
|推論|隠れ幅896、FFN 4864、24層、GQA 14対2、ヘッド幅64。Q/K/Vのbiasを加えた後にQ/Kを回転。入力は最大16位置ずつ、生成中は1位置ずつ進める|
|行列積|起動時にRAM内だけで64行×32列ごとに4bit重みと倍率を連続配置。4基ずつ、最大12基のQPUで読み、ARMでも同じ配置を使う。重みをFP32へ全展開しない|
|配置の変換|CRC照合後に空のKV領域の約16.4 MiBを一時利用。別のファームウェアに同じ重みを引き継ぐ場合は、KVを破棄してQW41の元の並びに戻す。SD上の内容は変わらない|
|KV|頭ごとにBF16で保持。24層 × 4,096位置 × KとV × 2ヘッド × 64要素 × 2 B = 48 MiB|
|USB|質問はUTF-8を16進表記で送る。語彙と結合表は起動イメージに内蔵。Pi側でBPEと復号を行い、分割されたUTF-8をMacでつないで表示。特殊トークン風の入力も本文として処理|
|生成|greedyまたは任意のサンプリング。151643または151645で終了。出力しないパディング行を除く|
|サンプリング|配布元の設定に合わせ、履歴全体の各IDに一度だけ反復ペナルティ1.05を適用。温度0.7、上位20個の中で累積確率0.8に達するまでを残す。乱数生成はPi独自。`TOKEN`行には選ばれたIDとそれ以外の最高候補を記録する|

本モデルはコード向けの小型モデルで、正しくないコードや事実と異なる回答も生成する。トークン一致の試験は実装の照合に使う。
