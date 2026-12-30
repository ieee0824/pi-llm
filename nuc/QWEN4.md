# NUCのUEFIでQwen4-35B-A3Bのテキストを生成する

この実験は [Qwen4-35B-A3B](https://huggingface.co/Qwen/Qwen4-35B-A3B) の [Q4_K_M の3分割](https://huggingface.co/ggml-org/Qwen4-35B-A3B-GGUF/tree/3491e7cd686ae33d406931faf76db98fc6cb9c06) に限定する。Macがトークン化と表示を担当する。実機ではNUCのCPUが全40層を評価し、各層で選ばれた8つの専門家と共有1つを通して、全語彙の中から貪欲に選ぶ。GPU、画像、音声、MTP、外部APIは使わない。文脈は入力と出力を合わせて最大2,048位置を実際に評価する構成で、疎な注意の選択予算内に過去の全位置が収まる。

## OpenAI互換APIとして使う

Mac側で次を起動する。OpenCodeのインストールは不要。終了は Ctrl+C。NUCは直結LANのままで、モデルと[語彙処理](#モデルが実機のramにある場合)は準備済みとする。

```sh
./nuc/NUC-OpenAI.command
```

別のターミナルで、リポジトリのルートから次のように呼べる。初回に生成した専用キーはMacのビルド領域に所有者だけが読める権限で保存する。実際のOpenAIの鍵は不要。ポートとキーはサーバー起動時の `NUC_API_PORT` と `NUC_API_KEY` でも指定できる。

```sh
base=http://127.0.0.1:24042/v1
key=$(cat build/nuc/opencode/api-key)
curl -sS -H "Authorization: Bearer $key" "$base/models"
curl -sS -N -H "Authorization: Bearer $key" -H 'Content-Type: application/json' \
  "$base/chat/completions" -d '{"model":"qwen4-35b-a3b","stream":true,"messages":[{"role":"user","content":"Pythonで2倍する関数を書いて"}]}'
```

対応範囲はモデル一覧とChat Completionsのテキスト、SSE、単一の関数呼び出し。Responses API、画像、並列ツール、温度サンプリングには対応しない。生成は貪欲法。会話履歴は毎回クライアントが渡す。system、developer、user、assistant、tool の内容を1つの入力文にまとめるため、ロール間の厳密な分離はない。ツール指定時は引数の一覧を短縮し、1応答を受け終えてから関数名と引数を確認する。完全なJSON Schema検証は行わない。ツールの実行と承認は呼び出し元が管理し、必ず操作内容を確認する。サーバー自身はファイルやシェルを操作しない。

## OpenCodeで読み取りや編集を依頼する

対象プロジェクトのルートでランチャーを呼ぶ。pi-llm 自身なら次のコマンドを使う。外部のプロジェクトではランチャーの絶対パスを指定する。固定APIを別途起動する必要はない。

```sh
./nuc/NUC-OpenCode.command --agent-mode
```

このモードだけ、読み取り、検索、編集・作成、シェル実行をOpenCodeに提案できる。許可は毎回尋ねる設定。差分やコマンドを確認してから今回だけ許可する。ファイルの内容やコマンド出力は次の推論でNUCへ送られる。最初は短いファイル1つを指定する。通常の質問よりツールの定義と結果の分だけ文脈を消費する。上限を超えた場合は履歴を短くして再開する。自動修正や長い連続処理の成功は保証しない。

## MacのOpenCodeで相談する

NUCにモデルが常駐し、Macで[語彙処理](#モデルが実機のramにある場合)を準備済みなら、Finderから `nuc/NUC-OpenCode.command` を開く。ターミナルではリポジトリのルートから次のどちらかを実行する。

```sh
./nuc/NUC-OpenCode.command
./nuc/NUC-OpenCode.command 'Pythonで整数を2倍にする関数 twice(n) を書いて。コードだけ返して。'
```

引数なしで対話画面が開き、`Nuc · Qwen4 35B A3B (NUC)` が選択される。前の質問と回答も次の入力に含める。1回答は最大128予測。合計2,048位置を超える場合は履歴を切り捨てずエラーを返す。`/new` で新しい会話を始め、`/exit` で終了する。NUCの重みはRAMに残る。

- 引数なしの既定はテキスト相談モード。短いコードを貼り付けて使う。このモードではファイル操作とコマンド実行は無効。OpenCodeの自動環境説明を短い固定指示に置き換える。
- [OpenCodeのカスタムプロバイダ](https://opencode.ai/docs/providers/)として起動ごとに専用設定を渡す。Macのループバックに一時的な認証付き接続口を作り、終了時に閉じる。通常のOpenCodeの設定は変更しない。会話の保存先を含む専用環境は `build/nuc/opencode/` 以下。ビルド領域の削除で失われる。
- MacからNUCには直結LANで平文の入力IDを送る。ほかのNUCクライアントとの同時使用は避ける。接続に失敗したら `./nuc/NUC-Qwen4.command --status` で生成可能か確認する。

このMacでは導入済み。別のApple Silicon Macで同じ版を用意する場合は次を実行する。専用バイナリがない場合はPATH上の `opencode` を使用する。動作確認は1.19.6で行った。

```sh
npm install --prefix build/nuc/opencode --no-audit --no-fund --ignore-scripts --no-save opencode-darwin-arm64@1.19.6
```

## モデルが実機のRAMにある場合

モデルを転送した後は、NUCの電源と直結LANを維持すれば外付けSSDのCacheを外しても対話できる。Macには語彙処理の実行ファイルと、テンソルを含まない先頭ファイル（10,948,032バイト）だけが必要。Cacheがマウントされていない時に限り、`build/nuc/qwen-moe/vocabulary/` に用意したファイルの長さとSHA-256を検査して使う。再起動・EFIの切替後に重みを再転送する場合と、Macでも全層を計算する場合には3分割すべてを使う。

新しいMacで先頭ファイルを用意する場合は、Cacheの接続中に一度だけ次を実行する。

```sh
dir=build/nuc/qwen-moe/vocabulary
file=Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf
mkdir -p "$dir"
cp -n "/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd/$file" "$dir/"
printf '%s  %s\n' 3541f3a49fa532033534566924d059f408365636fb0bb7e43743e3a1868e972c "$dir/$file" | shasum -a 256 -c -
```

Macのターミナルでプロジェクトのルートから実行する。

```sh
./nuc/NUC-Qwen4.command --help
./nuc/NUC-Qwen4.command --status
./nuc/NUC-Qwen4.command
./nuc/NUC-Qwen4.command --limit 32 '日本語で短い挨拶をしてください。'
./nuc/NUC-Qwen4.command --threads 4 --limit 32 'Return the Python code for twice(n).'
./nuc/NUC-Qwen4.command --no-prefix --prefill off --limit 32 'Return the Python code for twice(n).'
./nuc/NUC-Qwen4.command --baseline --limit 8 '1+1は？数字だけで答えてください。'
```

`--status` はCPU設定、転送済み断片数、重みサイズ、UEFIの通常空きメモリを表示する。直前に行列をまとめたときは、対応する方式に応じて入力変換を削減した回数、同じ専門家になった組数とその処理方法、HC の行列を集約した回数も表示する。計算方式の切替や再生成は行わない。SMP 2では8行単位の重みの追加配置も調べ、確保済みで現在の方式から使っていない場合には「待機中」と表示する。SMP 2版での通常の質問は4スレッドを選ぶ。`--threads 1`、`--threads 2`、`--threads 4` で高速版の分担数を指定し、`--baseline` で元の1本に戻す。1本は起動CPUのみ、2本は異なる物理コアに1本ずつ、4本は起動CPUと3本の補助CPUが計算する。補助CPUを使うのは推論中だけ。旧EFIでは無指定で現在の方式を使い、2本や4本を明示すると非対応を通知する。

4本の対応版では、システム文とユーザー発話を始める記号までの固定16 IDを再利用できる。質問本文は保存対象にせず、前回の会話も次の入力に連結しない。初めての一致時に63.72 MiBのスナップショットを作る。以後、固定ID列・計算方式・入力のまとめ方が同じで、先頭に続く入力がある場合に復元する。`--no-prefix` は毎回計算する指定で、保存済みの領域は解放しない。`--status` では保存量と直前に再利用した個数を確認できる。

PR #47 の 4 スレッド版（g）では `pair4` が既定。未対応の旧版ではこれまでの単位置に戻る。`--prefill off` は入力を1位置ずつ進める。`order2`、`order4` は層単位で処理順を変更し、`reuse2`、`reuse4` はさらに同じ重みのタイルを再利用する。`pair2`、`pair4` は2位置の積和で重みの読出しも共用する。これらは既に分かっている入力だけをまとめる。生成中の未知の答えを先読みする処理は含まない。最初の予測を出す位置と後の生成は1位置ずつ計算する。方式を切り替えて固定16 IDの記録と合わなくなった場合、自動的に全入力を計算する。

Q8 対応版（h 以降）では、4 スレッド時に `--q8` と `--prefill` を別々に指定できる。無指定なら接続先の対応機能を確認して、実機で確認した組み合わせを選ぶ。m は `kp-tvfast/mix4`、n で追加した Q4 DECODE 対応版は `x-tvfast/mix4` が既定。高速化前の条件を試すには `--q8 pfast --prefill pair4` を同時に指定する。Q8 はこのモデルの一部の行列の格納形式を指す。全体のファイルは Q4_K_M のまま。

**p 版での通常の使用**　専門家、ルータ、BF16の追加配置がメモリにそろっている場合は自動で `nt-ar-bc-du16-tvfast` と `mix4` を使う。Q4 LINE の機能が無い場合は `fc-du16-tvfast`、追加配置が足りない場合は `x-tvfast` に戻る。通常の起動で約17.71 GiBの追加確保は行わない。新たに3分割の重みを転送した後、この配置を用意するには最初の1回だけ明示する。

```sh
./nuc/NUC-Qwen4.command --q8 nt-ar-bc-du16-tvfast --prefill mix4 --limit 32 'Pythonで2数の平均を返す関数を書いてください。'
./nuc/NUC-Qwen4.command --status
```

| 指定 | 何を変えるか |
|---|---|
| `--q8 pfast` | g と同じ 8 行単位の計算を使う |
| `--q8 vfast` | 入力を変換する部分を SIMD 化する |
| `--q8 tfast`、`--q8 tvfast` | 8 行のタイルを 2 つ同時に計算し、入力と補正値を共用する。v 付きは入力変換も SIMD 化する |
| `--q8 ffast`、`--q8 fvfast` | 重みの先の部分をキャッシュに読むヒントを出す。v 付きは入力変換も SIMD 化する |
| `--prefill qkv4` | `pair4` に加えて、通常の注意の Q/K/V でも複数位置から同じ重みを使う |
| `--prefill proj4` | `qkv4` に加えて、線形注意と通常の注意の出力射影でも同じ重みを使う |
| `--prefill share4` | k 版以降。`proj4` に加えて、共有専門家の gate、up、down でも対ごとに重みを共用する |
| `--prefill quad4` | k 版以降。`proj4` のうち 2,048 列の注意入力を、2 位置ずつ 2 回から 4 位置同時の 1 回に変更する |
| `--prefill both4` | k 版以降。上記 2 つを組み合わせ、共有専門家の gate と up も 4 位置同時に処理する |
| `--q8 k-tvfast` | l 版以降。`tvfast` に加えて、選択された専門家の Q4_K 行列へ与える入力の Q8_K 変換を SIMD 化する |
| `--q8 g-tvfast`、`--q8 kg-tvfast` | l 版以降。複数位置の専門家を同じ作業にまとめ、同一 ID の組を同じ CPU で処理する。先頭の k は Q8_K の高速化を併用 |
| `--q8 p-tvfast`、`--q8 kp-tvfast` | l 版以降。上記に加え、同じ専門家の 2 位置を同じ重みで同時に計算する |
| `--prefill mixq4`、`--prefill mixb4` | m 版以降。`both4` に加え、各層の HC（4 本の残差を混合する部分）のうち、それぞれ注意前の Q8、FFN 前の BF16 を 2・4 位置同時に処理 |
| `--prefill mix4` | m 版以降。上記 2 種類の HC をともに 2・4 位置同時に処理 |
| `--q8 x-tvfast` | n 版以降。専門家のQ4_Kを4行ずつ計算し、単位置の行列処理を最大512 KiB・512行ずつ保護。HCの4本は同じ列を1回の保護で処理 |
| `--q8 d16-tvfast`、`w16-tvfast`、`u16-tvfast` | p 版以降。専門家を16行単位で再配置する2方式と、ルータを可逆に半分の幅にする方式。[配置と追加のRAM量](../experiments/2026-12-30-nuc-qwen4-stream/README.md) |
| `--q8 fc-du16-tvfast`、`bc-du16-tvfast` | p 版以降。専門家・ルータの配置に加え、BF16の値をFP32経由または直接FP64に戻して元と同じ順で計算。範囲外は従来の演算に戻る |
| `--q8 ar-x-tvfast`、`co-x-tvfast`、`nt-x-tvfast` | p 版以降。逐次順を保った正規化と探索、Q8の別配置、再帰状態の保存方法をそれぞれ変更する。[組合せ](../experiments/2026-12-30-nuc-qwen4-contiguous/README.md) |

複数行列版（j 以降）では方式名の先頭に `r-` を付けると、同じ入力を使う複数の行列のために入力変換を 1 回だけ行う。`j-` を付けると、さらに 4 スレッドへの作業指示を 1 回にまとめる。たとえば `--q8 j-tvfast`。同じ入力を使う行列をまとめる処理は、1 トークンずつの生成にも使える。方式を切り替えるときに重みを転送し直す必要はない。

専門家の組を作る g、p、kg、kp は `--prefill share4`、`both4` または m での `mixq4`、`mixb4`、`mix4` と組み合わせる。既に選んだ専門家と上位 8 個の係数は固定し、計算後に順位を戻してから各項を元の順に加える。組を作らない `--q8 k-tvfast` は `--prefill off` でも使用できる。`r-` や `j-` を新しい専門家の方式名に重ねる指定はない。

記録を作り直したいときは `./nuc/NUC-Qwen4.command --clear-prefix` を単独で実行すると、共通16 IDの保存領域だけを解放できる。モデルと重みの追加配置は残り、次の対応する質問で新しい記録を作る。

対話時は1行ごとに質問固有の履歴を初期化する。`/detach` で対話を終えても重みはRAMに残る。既定は64予測、上限128。入力ID数＋最大予測数−1を2,048以内にする。思考出力を無効にする。モデルが出したコードを自動で実行しない。接続先はMacの有線ポート `10.0.2.100:24041` と直結のNUC `10.0.2.15`。同じポートのクライアントを複数起動しない。

## 実機で得た値

### p の重みの再配置と長い生成

NUC11PAHi3で4論理CPU、同じQwen4-35B-A3B Q4_K_Mと `mix4`。速度は1系列で、最初の出力受信後に表示したトークン数を最後の予測受信までの秒数で割った値。終了IDの時間は含める。1問につき詳細な一致検査の後、順を入れ替えて4周し、中央値を記載した。

**以前の4スレッド版との直接比較**　同じ起動中に `kp-tvfast` と `nt-ar-bc-du16-tvfast` を切り替えた。いずれも未使用の問題で128トークンを出力し、各4回すべてで改善した。

|問題|従来 tok/s|改善後 tok/s [最小, 最大]|改善率|10 tok/s に必要な短縮|
|---|---:|---:|---:|---:|
|Pythonで文字列を長さ別に分類|8.364|9.809 [9.800, 9.845]|+17.28%|1.949 ms/個|
|日本語で自転車教室の案内|8.350|9.785 [9.779, 9.791]|+17.18%|2.195 ms/個|

1トークンあたりのモデル計算時間は約118 msから101 msに短縮した。うち選択された専門家の計算で約8.49 ms、BF16で約3.33 msを短縮した。この比較ではQ8が約62.3 msで最も長く、10 tok/sは両問とも未達。[内訳と実測記録](../experiments/2026-12-30-nuc-qwen4-sustained/tables.md)・[再現手順](../experiments/2026-12-30-nuc-qwen4-sustained/README.md)。

**Macの通常対話での確認**　同じ起動中、外付けSSDを外したまま、準備済みの `nt-ar-bc-du16-tvfast` を既定で使用した。別のPythonと日本語の質問（各94入力）を交互に6件ずつ4組、各128表示。継続速度は全24件で10を超え、中央値 **10.522 tok/s**、範囲10.486〜10.550。生成要求から最初の予測までは中央値4.372秒。接続・入力を含む全体では6.911 tok/s。各組の前にだけ実験用の休止60秒を入れ、この休止を含めると4.488 tok/s。通常の対話アプリには意図的な休止を入れない。[対話の全24件](../experiments/2026-12-30-nuc-qwen4-terminal-load/tables.md)・[再現手順](../experiments/2026-12-30-nuc-qwen4-terminal-load/README.md)。

続いて[上表の2問を通常対話で連続8件](../experiments/2026-12-30-nuc-qwen4-terminal-load/same.md)実行した。各128表示、4回ずつの中央値はPythonで10.555、日本語で10.551 tok/s。接続・入力を含めた8件全体で7.002 tok/s。両方式とも後の詳細検査ではNUC内の計算時間が短かった。時点や直前の負荷が異なるため、以前の9.8付近からの変化を実装による改善率には含めない。[計測条件と限界](../experiments/2026-12-30-nuc-qwen4-terminal-load.md)。

以下の表は、各段階で新しい2問を使って変更の効果を確認したもの。

|追加した変更|問題|変更前 tok/s|変更後 tok/s|変化|
|---|---|---:|---:|---:|
|x → fc-du16|Pythonで連続同値の集計|8.793|9.528|+8.35%|
|x → fc-du16|図書館の案内文|8.804|9.553|+8.51%|
|fc-du16 → nt-ar-fc-du16|Pythonで移動平均|9.489|9.778|+3.04%|
|fc-du16 → nt-ar-fc-du16|工場見学の案内文|9.589|9.941|+3.66%|
|nt-ar-fc-du16 → nt-ar-bc-du16|Pythonでキーによる重複除去|9.794|9.882|+0.90%|
|nt-ar-fc-du16 → nt-ar-bc-du16|公園清掃の案内文|9.725|9.835|+1.13%|

上の方式名では共通する `-tvfast` を省略した。異なる問題での改善率を足し合わせない。[15条件の記録](../experiments/2026-12-30-nuc-qwen4-stream/tables.md)では、32予測に限れば10.124 tok/sに達したが、確認問題の128予測では10を下回った。

[次の8条件](../experiments/2026-12-30-nuc-qwen4-contiguous/tables.md)では、単位置での再帰状態の書き込みに非一時ストアを使い、正規化と上位2件の探索を元の計算順を保って並列化した。長い2問で4回ずつすべて改善。工場見学では4周のうち2周で10を超えた。Q8の重みをさらに別配置にする案は同じ処理同士の4対すべてで遅かった。

[長い生成でのBF16の比較](../experiments/2026-12-30-nuc-qwen4-steady/tables.md)では、値をFP64に直接戻すと両問ともこの区間が1予測あたり約0.81 ms短くなり、生成全体で各4勝。p の新規入力ではNUCの方式間で全得点と経路を照合した。外付けSSDの取り外し後のMac上での同一モデルによる照合は保留中。

元の3分割は約30.64 GiB。既存の8行配置2.41 GiBに加え、専門家・ルータ・BF16の可逆配置が約17.71 GiBを使用する。転送後の準備は初回に計5.53秒。比較用にQ8の別配置2.08 GiBも作った実機のUEFI空きは約10.50 GiB。候補の比較では同じメモリ確保状態を維持した。別配置を使わないモードではQ8の追加分を新たに確保する必要はない。

### n で後続の1位置を短縮する

同じEFIの中で4論理CPU、同じQ4_K_Mと丸め表、固定16位置を共有した1系列の貪欲生成。先頭出力を受け取った後、最後の予測の受信までに表示したトークン数を時間で割った。終了の受信時間も含む。NUCの詳細検査は通常の4周と別に実施した。

|未使用だった確認問題|kp-tvfast|x-tvfast|速度の変化|
|---|---:|---:|---:|
|Python、94入力、128予測|8.320|8.667|+4.18%|
|日本語、107入力、128予測|8.582|8.947|+4.26%|

単位は表示 tok/s の中央値。比較相手より両問とも4周すべてで速くなった。探索の32予測で得た9.256 tok/sは確認問題では続かなかった。[全方式の表](../experiments/2026-12-30-nuc-qwen4-decode10/tables.md)と[計測手順](../experiments/2026-12-30-nuc-qwen4-decode10/README.md)。初回の全語彙、生成ID、停止、詳細検査の全得点・経路、各CPUの状態復元を検査。2問のMac参照とも全得点が一致した。先の版で別の入力に見られたプラットフォーム間の得点差は、この比較で解消を確認したわけではない。

### m で高速化前と比較する

[実機の比較](../experiments/2026-12-30-nuc-qwen4-combined.md)は起動し直さずに `pfast/pair4` → `kp-tvfast/mix4` の設定を切り替えた。同じ 4 スレッド、共通 16 個を再利用、各 4 周の中央値。初回は Mac から要求を送って最初の予測を受け取るまで。継続はその後に表示した個数を、最終予測（停止 ID を含む）までの時間で割った値。全体には終了通知を待つ時間も含む。転送と初回のパネル作成は計測外。

| 質問 | 初回 秒 | 継続表示 tok/s | 全体 秒 |
|---|---:|---:|---:|
| Python unique_in_order、97 入力、122 表示 | 7.027 → 4.813 | 8.541 → 8.809 | 21.251 → 18.620 |
| 日本語の時刻表、134 入力、128 表示で打ち切り | 10.238 → 6.978 | 8.598 → 8.881 | 25.100 → 21.327 |
| 繰り返しを含む 2,032 入力、16 表示 | 180.390 → 125.308 | 7.555 → 7.814 | 182.438 → 127.271 |

NUC 内では全 3 問で両方式の全得点と経路が一致。Python は独立した Mac 参照とも一致した。日本語は 4 番目の得点が Mac と異なるため、時間は NUC 内の参考値で、初見 2 問の総合判定は保留した。NUC の従来 1 スレッドも含めて ID は同じだった。最後の混合での FMA の有無により 1 個の Q8 入力が変わり、両方の得点を再現できた。2,032 入力は既存の NUC と照合する独立した回帰検査。

複数行列で同じ入力を使うだけでは、異なる行列の重みを全て読む必要がある。入力処理では、先に分かっている位置で同じ重みを使うと、対象の行列演算に渡す論理量を短い 2 問で約半分にできた。生成中は次の入力が確定するまでその位置を計算できない。[全周の範囲](../experiments/2026-12-30-nuc-qwen4-combined/tables.md)・[重みの供給量と入力変換](../experiments/2026-12-30-nuc-qwen4-matrix-cost.md)。

### Q8 の計算と複数位置での重みの共用

4 スレッドで 2 通りの変更を分けて測った。入力変換の SIMD 化と 16 行の同時計算（`tvfast`）は生成中にも使う。`proj4` は既知の入力にだけ使う。前者単独で後続 Q8 の時間が 4.86〜4.91% 短縮し、後者を加えると初回がさらに 11.56〜11.79% 短縮した。両方を適用した結果を同じ EFI h で測り直した対照と比較する。各行で同じ 16 ID を復元し、詳細検査を除いた 4 回の中央値。

| 質問 | pfast / pair4 初回 | tvfast / proj4 初回 | pfast / pair4 継続 | tvfast / proj4 継続 |
|---|---:|---:|---:|---:|
| 円の面積、49 入力・26 表示 | 2.883 秒 | 2.467 秒 | 8.30 tok/s | 8.55 tok/s |
| Python first_or_none、47 入力・22 表示 | 2.718 秒 | 2.335 秒 | 8.24 tok/s | 8.49 tok/s |

[実験と失敗例](../experiments/2026-12-30-nuc-qwen4-q8.md)・[全条件の範囲](../experiments/2026-12-30-nuc-qwen4-q8/tables.md)。`twice(n)` を [ターミナル](../experiments/2026-12-30-nuc-qwen4-q8/results/terminal.log) から質問した例では固定部分を作る初回が 3.01 秒、再利用時が 1.85 秒、継続 8.33 tok/s。後者は操作確認 1 回の値。

### 複数行列を一緒に処理する場合

j の実機で、同じ質問（40 入力、16 表示、固定部分の復元なし）に 3 通りで回答した。各 6 周で、後続 Q8 は先頭の予測後の 1 位置あたりの時間。

| 指定（共通で `--prefill proj4`） | 入力変換/要求 | 並列ジョブ/要求 | 後続 Q8 | 継続表示 |
|---|---:|---:|---:|---:|
| `--q8 tvfast`（j での既定） | 16,929 | 41,100 | 59.409 ms | 8.307 tok/s |
| `--q8 r-tvfast` | 14,273 | 41,100 | 59.371 ms | 8.313 tok/s |
| `--q8 j-tvfast` | 14,273 | 38,208 | 59.276 ms | 8.325 tok/s |

各行列の重みを読む量は同じ。作業指示までまとめるとこの 6 周全てで速かったが、後続 Q8 の差は 0.22%。別の質問でも 0.24〜0.36% で、採用条件の 0.5% に届かなかった。[計測と判定](../experiments/2026-12-30-nuc-qwen4-joint.md)・[差の範囲](../experiments/2026-12-30-nuc-qwen4-joint/tables.md)。

### 4 位置をまとめて処理する

[4 方式の実験](../experiments/2026-12-30-nuc-qwen4-block4.md)は入力の間だけ動作を変える。Q8 の比較は同じ EFI k で、4 スレッドとも `tvfast`。開発用の 40 入力を復元なしで処理すると、初回は `proj4` 3.013 秒、共有専門家の追加だけで 2.937 秒、注意の 4 位置内積だけで 2.964 秒、両方の `both4` で 2.888 秒。確認 2 問でも計画した基準を満たしたため、k では `tvfast/both4` を既定とする。

| 質問と条件 | proj4 初回 | both4 初回 | 初回短縮 | 継続表示 tok/s |
|---|---:|---:|---:|---:|
| 日本語の在庫、83 入力のうち 16 個復元 | 4.976 秒 | 4.752 秒 | 4.50% | 8.870 → 8.871 |
| Python midpoint、71 入力のうち 16 個復元 | 4.098 秒 | 3.918 秒 | 4.39% | 8.457 → 8.460 |

各 4 周の中央値。全周で初回を短縮した。日本語は 32 予測で打ち切り。Python は 23 個目で終了予測。長さ 2,032 の人工入力と 17 予測の検査でも経路と全得点が一致した。こちらの初回 154.21 → 148.26 秒は詳細検査付きの各 1 回。

同じ k で[長い Python 生成](../experiments/2026-12-30-nuc-qwen4-block4/tables.md)も確認した。83 入力から共通 16 個を復元し、128 個で打ち切った。単位置の変更も含めた `pfast/pair4` → `tvfast/both4` では、初回 5.824 → 4.752 秒、継続 8.608 → 8.863 tok/s、全体 20.643 → 19.127 秒。各 4 周の中央値で、全予測の全語彙が固定した Mac 参照とも一致した。

### 同じ専門家を選んだ入力の処理

[専門家の重複](../experiments/2026-12-30-nuc-qwen4-route-reuse.md)を調べ、[専門家の組を作る実験](../experiments/2026-12-30-nuc-qwen4-expert-pair.md)で同じ重みを 2 位置同時に利用した。l の既定は `kp-tvfast/both4`。同じ EFI で `tvfast/both4` と比較し、固定 16 個を復元した各 6 周の中央値を示す。

| 質問 | 初回 秒 | 初回短縮 | 専門家の処理 ms/位置 | 継続表示 tok/s |
|---|---:|---:|---:|---:|
| Python is_odd、66 入力 | 3.576 → 3.369 | 5.79% | 23.32 → 20.61 | 8.440 → 8.446 |
| 日本語の買い物、78 入力 | 4.457 → 4.120 | 7.57% | 23.50 → 20.56 | 8.882 → 8.891 |

各 6 周とも初回は短縮。Python は 20 個を表示して終了、日本語は 48 個で打ち切り。どちらも全語彙を Mac の参照と照合した。4 位置の組のうち選択された同じ専門家の 2 件を同じ CPU に振り分け、元の順位で重み付き加算を行う。継続生成の 1 位置ではこの組ができない。

### 残差の混合をまとめる

各層で 4 本の残差を混ぜる HC には注意前と FFN 前の 2 組の射影がある。それぞれの重みを複数の入力位置で使う。4 スレッド、`kp-tvfast` で、既存の `both4` と両方の射影に対応した `mix4` を比較した。固定 16 個を復元した各 4 周の中央値。

| 質問 | 初回 秒 | 初回短縮 | 継続表示 tok/s |
|---|---:|---:|---:|
| 日本語の本代、77 入力 | 3.976 → 3.581 | 9.93% | 8.889 → 8.890 |
| Python last_or_none、66 入力 | 3.364 → 3.045 | 9.48% | 8.485 → 8.487 |

[HC の単独比較](../experiments/2026-12-30-nuc-qwen4-hc-batch.md)で初回は全周短縮した。生成中は 1 位置ずつ処理するので継続はほぼ同じ。日本語は 48 予測で打ち切り。Python は 22 個を表示して終了。両問とも固定した Mac の参照と全得点が一致したため、m の既定は `kp-tvfast/mix4`。

### 長い生成と長い入力

同じ j、4 スレッド、固定 16 ID 復元、各 4 回の中央値。Q8 の単位置版と入力のまとめ方を一緒に切り替えた。初回は先頭予測までの秒数、継続は先頭を除いた表示数を、先頭から停止予測または上限までの時間で割った値。

| 入力と出力 | pfast / pair4 初回 | tvfast / proj4 初回 | pfast / pair4 継続 | tvfast / proj4 継続 |
|---|---:|---:|---:|---:|
| Python 77 入力、128 表示で打ち切り | 5.302 秒 | 4.518 秒 | 8.614 tok/s | 8.866 tok/s |
| 合成長文 2,032 入力、16 表示で終了 | 179.698 秒 | 154.385 秒 | 7.618 tok/s | 7.819 tok/s |

Python では NUC 従来版と変更後の得点・経路はすべて一致。独立の Mac 版 llama.cpp とは 128 予測中 1 位置の得点が異なり、当初の一括判定は中止した。最終ミキサーの FMA の有無で量子化境界をまたいだ。出力 ID は同一。長文は既存の NUC の全得点と照合する別の回帰検査。[診断と再現手順](../experiments/2026-12-30-nuc-qwen4-serving.md)・[全条件の範囲](../experiments/2026-12-30-nuc-qwen4-serving/tables.md)。

### 4スレッドと同一方式の比較

[NUC11PAHi3の測定記録](../experiments/2026-12-29-nuc-qwen4-smp.md)。同一のQ4_K_Mで、40トークンの入力に対してPython関数を16トークン分表示し、次の終了予測を待つ。各4回の中央値。固定16 IDの復元も入力のまとめ処理も使わない。

| CPU方式 | 最初の予測まで | 継続表示 | 継続の予測 | 終了まで |
|---|---:|---:|---:|---:|
| 旧1本 | 27.97秒 | 1.23 tok/s | 1.31予測/s | 40.17秒 |
| pfast 1本 | 7.47秒 | 4.44 tok/s | 4.74予測/s | 10.84秒 |
| pfast 2本 | 4.97秒 | 6.70 tok/s | 7.15予測/s | 7.25秒 |
| pfast 4本 | 4.06秒 | 8.08 tok/s | 8.62予測/s | 5.97秒 |

継続表示は初回後に表示した15個を終了予測までの時間で割る。予測速度は同じ時間で終了予測を含む16個を数える。旧版からの6.57倍にはカーネルと重み配置の変更も含む。同じ高速版で1本から4本にすると1.82倍。追加の配置には415行列、2.408 GiBを使い、配置後の通常空きは30.30 GiBだった。初期の読み込み・追加配置にかかる時間は表に含めない。

[重い部分の分析](../experiments/2026-12-29-nuc-qwen4-smp/bottleneck.md)と[全条件の結果](../experiments/2026-12-29-nuc-qwen4-smp/tables.md)。別の確認用2問で、旧版と4本版は全31予測、各248,320語彙の得点をMacの固定版と照合し一致した。NUC側では各層の選択と係数も照合した。この結果だけで任意の文章の一致は保証できない。

### 同じ16トークンを繰り返し使う場合

[固定履歴の比較](../experiments/2026-12-29-nuc-qwen4-prefix.md) では、上と同じ入力の初回応答が4.05秒から2.45秒に短縮された。繰り返し使えるのは固定16 IDに続く入力があるとき。最初の保存時は4.06秒だった。別の日本語の質問は3.45秒から1.85秒、コードの質問は3.85秒から2.25秒。継続表示の速度はほぼ同じ。

| 常駐させる履歴 | 2,048位置用の領域 | 固定16位置のコピー |
|---|---:|---:|
| 全履歴注意10層のKとV | 80 MiB | 0.625 MiB |
| GDN 30層の行列と畳み込み | 62.8125 MiB | 62.8125 MiB |
| PLEの履歴 | 0.28125 MiB | 0.28125 MiB |
| 合計 | 143.09375 MiB | 63.71875 MiB |

すべてFP32。注意のK・Vは保存位置数に比例する。GDNとPLEは途中の状態を再現するため、固定16位置でも表の容量を使う。表は履歴の浮動小数点配列だけを数えた。直近の2 ID（8バイト）、照合用の情報、推論の作業領域、ページ管理は別。実際のUEFIの空きは `--status` で確認する。

### PR #47 時点の初回応答

入力のうち、答えを予測する最後の位置を除いて、最大4位置ずつGDNの射影に同じ重みを使う。2位置の積和を同じロードから実行し、順序が必要な履歴は先頭から1つずつ更新する。[7条件の比較](../experiments/2026-12-29-nuc-qwen4-prefill.md)では、固定16 IDを使い回さないときも開発例で4.056秒から3.497秒に短縮した。

未使用の確認例で以下の結果になった。各4回の中央値。すべて同じ4本の計算。最後の列だけは初回の後の継続表示速度。

| 質問 | 1位置ずつ | 4位置ずつ | 4位置ずつ＋固定16 IDを復元 | 復元時の継続 |
|---|---:|---:|---:|---:|
| 日本語、49入力 | 4.965秒 | 4.245秒 | 2.881秒 | 7.56 tok/s |
| Python、42入力 | 4.258秒 | 3.658秒 | 2.293秒 | 8.20 tok/s |

MacとNUCで出力が一致しても、モデルの誤答は残る。実際に日本語の確認例では、どの方式でも果物の五十音順が正しくなかった。[Q8補正をまとめる案](../experiments/2026-12-29-nuc-qwen4-compute.md)は実機で遅かったため既定に含めなかった。

実際の[対話コマンド](../experiments/2026-12-29-nuc-qwen4-prefill/results/terminal.log)でも40入力の同じコード例で、単位置4.06秒、4位置の初回3.50秒、共通部分を使える2回目2.13秒。各1回、すべて16個を表示し、継続は8.09～8.10 tok/sだった。モデルと追加配置、固定履歴を含むと、起動直後からの通常空きの減少は約33.26 GiB、残りは約30.24 GiB。

[2,048位置の実機検査](../experiments/2026-12-30-nuc-qwen4-context-limit.md) では上限での1予測の全得点と、直後の短文の全予測も一致した。すでに上限まで入力したら予測できるのは1回。続けて出力させるには必要な分の入力を減らす。

[採用した4スレッド版で上限近くまで生成した結果](../experiments/2026-12-30-nuc-qwen4-decode.md)。同じPythonの質問に対し、長い方は入力の一部を繰り返した。両方とも共通16位置を復元し、同じ16個を表示した。初回後の予測間隔は終了予測を含む。各4回の中央値。

| 入力 | 最初の予測まで | 継続表示 | 予測間隔 | 終了まで |
|---|---:|---:|---:|---:|
| 40 | 2.13秒 | 8.09 tok/s | 115.84 ms | 4.03秒 |
| 2,032 | 179.37秒 | 7.62 tok/s | 123.04 ms | 181.41秒 |

長い方の継続表示は5.86%低下した。入力が長い場合は、質問文を読む時間が全体の大半を占める。2,032入力なら `--limit 17` で最後の予測が上限に収まる。初回はMacからの入力送信開始から最初の予測の受信までを測った。トークン化、LANの接続待ち、重みの転送は別。

### 初期の1スレッド測定

NUC11PAHi3のCPU 1スレッドで、全重み30.638 GiBをRAMに読み込んだ。初回生成後のUEFIの通常空きは32.716 GiB。日本の首都を尋ねると24.27秒で「東京」を、Python関数の依頼では初回27.75秒、継続1.24 tok/sで16トークンを返した。継続速度には終了判定の時間を含む。いずれも1回ずつの測定で、重み転送の約31分26秒は含めていない。

[実機記録と確認条件](../experiments/2026-12-29-nuc-qwen-moe.md)の5入力、計7回で、初回の全語彙の得点、各予測の上位2件のIDと得点、生成列と終了条件がMacの参照と一致した。この初期測定では後続の全語彙を検査していない。

## モデルと検査環境

[既存の署名付きLAN起動](lanboot/README.md) を設定してあるNUC11PAHi3、64 GiB、CPUで検査する。実験時の外付けSSDは `/Volumes/Cache`。取得スクリプトはこのマウントを確認する。LANは平文。インターネットに公開せず専用のケーブルを使う。署名鍵やモデルをリポジトリに置かない。

```bash
p=experiments/2026-12-29-nuc-qwen-moe
w=build/nuc/qwen-moe
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
python3 -I -B "$p/fetch.py"
python3 -I -B "$p/layout.py" "$Q4_CACHE"
python3 -I -B "$p/catalogue.py" "$Q4_CACHE" --check nuc/src/qwen4/catalogue.rs
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
python3 -I -B "$p/test_layout.py"
python3 -I -B "$p/test_channel.py"
python3 -I -B "$p/test_report.py"
bash "$p/build-reference.sh"
bash "$p/check-rows.sh"
python3 -I -B "$p/test_vocab.py"
```

3分割の合計は32,897,838,496バイト。先頭のファイルは語彙とメタデータ。2番目のファイルには11,520,258,048バイトの語彙履歴表があり、1位置で使うのは16行、合計1,152バイト。ファイル単位のSHA-256は [layout.py](../experiments/2026-12-29-nuc-qwen-moe/layout.py) に固定している。Macの参照計算だけは CPU 版の [llama.cpp](https://github.com/ggml-org/llama.cpp/tree/e7cf044795a45a80a7882f2399a462ab7135e521) を使う。参照と検査の実行中は重みファイルを変更しない。

## ビルドと切り替え前の検査

旧1本版から4本版への変更は[署名付き切り替えとSMP検査の手順](../experiments/2026-12-29-nuc-qwen4-smp/README.md)に従う。両版がRAM用のランチャーを使っていればNUC自体の再起動を省ける。EFIの入れ替えにより元の重みはRAMから解放される。入れ替え後はモデルの再転送が必要で、計算方式や分担数の切り替えには再転送は要らない。

Mac上で実行する。Python 3.11以降、Apple Command Line Tools、CMake、指定のRustとrust-src、既存のQwen用アセットが必要。CPUの検査には[BochsとOVMF](../experiments/2026-12-28-nuc-3b-25.md)、署名付きの転送検査にはQEMU、netcat、既存のペアリングと `cryptography` を使う。アセットは3Bとの共通ビルド部分で参照する。追加の3B用予測器は使わない。

今回の実機版は[数学関数の丸めを揃える表](../experiments/2026-12-29-nuc-qwen4-rounding.md)を使う。ビルド用Macだけで生成し、同じ表をホストとEFIに組み込む。モデル、質問、生成結果を入力に使わない。下記のハッシュは今回のMacの数学関数に対応する。異なるCPUやOSで生成した表は一致しないことがある。環境変数を設定しなければ表のない近似計算が選ばれ、専門家の選択や出力が変わり得る。

```bash
r=experiments/2026-12-29-nuc-qwen4-rounding
mkdir -p "$w/rounding"
rustc +nightly-2026-02-12 --edition 2021 -O "$r/profile.rs" -o "$w/rounding/profile"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
"$w/rounding/profile" "$NUC_Q4_LIBM"
test "$(shasum -a 256 "$NUC_Q4_LIBM" | cut -d' ' -f1)" = \
  38ebeb1c5ab42c20ec9066e7c51760a6c474b0cb509c0eb80f79457d6805b9fc || exit 1
```

### 4スレッド版の検査

n 以降の比較は[単位置の測定](../experiments/2026-12-30-nuc-qwen4-decode10/README.md)および[配置の再構成・統合版の検査](../experiments/2026-12-30-nuc-qwen4-stream/README.md)を参照。稼働中のアプリの版に一致する切り替え引数を使う。旧版からの終了応答を受けると、重みと作成済みの追加配置は解放される。

[SMP の共通準備](../experiments/2026-12-29-nuc-qwen4-smp/README.md)と [m 版の検査と切り替え](../experiments/2026-12-30-nuc-qwen4-hc-batch/README.md)に従う。`bochs_mixer.py` で HC と、それ以前の [Q8](../experiments/2026-12-30-nuc-qwen4-q8/README.md)、複数行列、[4 位置](../experiments/2026-12-30-nuc-qwen4-block4/README.md)、[専門家の組](../experiments/2026-12-30-nuc-qwen4-expert-pair/README.md)の検査をまとめて実行する。すでにRAMに同じ版とモデルがある場合は、この文書の先頭の対話手順だけで使える。

### 初期の1本版を再現する場合

次は PR #46 当時のビルドと、3B の検査アプリから初めて移行したときの記録。4スレッド版が常駐している場合、この節の再起動コマンドは使わない。

```bash
export SARA_ASSETS="$PWD/build/qwen/assets"
unset NUC_STEP_HEADS NUC_MIX_GUIDE NUC_GUIDE3 NUC_MIX_DEP2
cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
  --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
cargo +nightly-2026-02-12 build --locked --release -j1 --example qwen4-host \
  --manifest-path nuc/Cargo.toml --features qwen4 --target-dir "$w/host"
cp "$w/host/release/examples/qwen4-host" "$w/qwen4-host"
make -j1 nuc-qwen4
efi="$w/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$efi" | cut -d' ' -f1)
keys="$HOME/Library/Application Support/pi-llm/lanboot"
stage=build/nuc/igpu-restart/loader21
test "$(cat "$stage/nuc.cfg")" = 'ram tcp 10.0.2.15 10.0.2.100 24041'
python3 -I -B -u "$p/bochs_q4.py" build/nuc/25/bochs "$efi" "$w/bochs-final"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$efi" "$sha" \
  "$w/q4-final.console" "$w/q4-final.log"
```

`stage` はUSB上と同一のランチャーと `nuc.cfg` を用意したローカルの検査用ディレクトリ。検査のたびに新しい出力先を使う。実機への切り替えは両CPUの `PASS` と `Q4_VM_OK`、同じSHA-256を確認してから行う。仮想機では全体の常駐や生成を検査しない。検証するのは命令、状態復元、署名、ページの照合、破損・切断への応答、再接続、終了後のランチャー復帰。

初回の3Bからの移行では、自動USB起動を確認済みのこの機体で[署名付きコールドリセット](../experiments/2026-12-29-nuc-igpu-restart/README.md)で一度だけ切り替える。下記の2行目は最初の行が実際に `id=0 idle=1 current=0005 first=0004 next=none` を返し、同じUSBと同じ起動順で自動起動できることを確認済みの場合に限る。再起動で以前のモデルはRAMから消える。応答が途絶えたときは再起動を繰り返さず、先にランチャーまたは子EFIの状態を確認する。

```bash
./nuc/NUC-GPU.command --restart-status
./nuc/NUC-GPU.command --restart 0 --observed-boot 0005/0004 \
  --next-efi "$efi" --sha256 "$sha" --timeout 180
```

## RAM転送

[可逆圧縮実験](../experiments/2026-12-29-nuc-qwen4-lossless.md)のアーカイブは保管用。このEFIは元の3分割GGUFを使用する。圧縮版だけが手元にある場合は、先にファイルを復元して照合する。

EFIは対応する3分割を連結した順に64 MiBずつSHA-256を保持する。ファイルの境界をまたぐ場合もバイト位置は64ビット。NUCはBoot Servicesで確保したページに4 MiB単位で受け、491個の断片を順番に照合する。再接続時は同じEFIに残る確認済みの先頭部分を再利用し、確認途中の断片から送り直す。再起動すると全て消える。

```bash
python3 -I -B "$p/measure.py" status
python3 -I -B -u "$p/measure.py" transfer "$w/transfer.log"
```

転送を再開する場合は新しいログ名を指定する。全てのページの検証が終わるまで生成を受け付けない。実機は任意のGGUFを解釈せず、ヘッダを照合して作った固定のカタログで重みを参照する。

## 初期の1本版の照合を再現する

[実験記録](../experiments/2026-12-29-nuc-qwen-moe.md)で固定した開発用3入力に対して、同じGGUFを使うMacの参照、移植版のスカラー計算、実機の順で試す。各実行に新しいディレクトリを使い、同じ名前を上書きしない。途中の実行で計算エラー、転送の異常、状態復元の失敗があれば止める。

```bash
set -e
mkdir -p "$w/data"
for key in single:s1 next:n1 math:m1; do
    task=${key%:*}
    tag=${key#*:}
    python3 -I -B "$p/measure.py" measure reference "$task" "$w/data/ref-$tag"
    python3 -I -B "$p/measure.py" measure host "$task" "$w/data/rust-$tag"
    python3 -I -B "$p/measure.py" measure nuc "$task" "$w/data/nuc-$tag"
    python3 -I -B "$p/measure.py" compare "$w/data/rust-$tag" "$w/data/nuc-$tag"
    python3 -I -B "$p/measure.py" compare "$w/data/ref-$tag" "$w/data/nuc-$tag"
done
for tag in m2 m3; do
    python3 -I -B "$p/measure.py" measure nuc math "$w/data/nuc-$tag"
done
python3 -I -B "$p/report.py" --development "$w/data" "$w/transfer.log"
```

開発の照合を終えてから確認用2問を各1回。転送が複数ログに分かれた場合は時系列で全ファイルを指定する。

```bash
for task in capital twice; do
    python3 -I -B "$p/measure.py" measure reference "$task" "$w/data/ref-$task"
    python3 -I -B "$p/measure.py" measure nuc "$task" "$w/data/nuc-$task"
done
python3 -I -B "$p/report.py" "$w/data" "$w/transfer.log"
```

Macの参照で使われる丸めと積和順序を再現している。異なるライブラリや構成、すべての文章での一致は保証しない。先頭の全語彙のコサイン類似度、上位2件と得点差、生成ID列と終了を記録する。実機で繰り返すときには初回全語彙と各位置の上位2件のID・得点ビットまで照合する。対話の初回時間はトークン化とLAN接続を終え、入力列の送信を始めてから最初の予測が届くまで。継続速度は最初の表示分を除いた可視トークン数を、最初から最後の予測までの時間で割る。終端の判定時間は含み、表示が1個以下なら数値は出さない。重みの転送は初回だけに必要で、質問ごとの時間に含めない。
