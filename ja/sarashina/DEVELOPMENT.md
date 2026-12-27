# Pi Zero W のSDを挿したまま開発する

モデルと実行プログラムをUSBでRAMへ送り、その場で試せる。SDには毎回同じ安定版を残す。電源を完全に切ればRAMの変更は失われ、次回はSDの `kernel.img` と `MODEL.SFM` から起動する。SDの原本はSarashina2.2の290 MB版。[実機で確認した更新手順](../../experiments/2026-12-22-usb-dev.md)を基にしている。[USBの応答待ち対策を入れた実機試験](../../experiments/2026-12-23-usb-ep0.md#5-usb再接続後の実機確認)では、再接続後にRAM更新、6問を2巡、追加の64トークン生成まで完走した。長時間の安定性は未確認。

## 普段の使い方

SDに開発版が入ったPi Zero WをMacのUSBデータ端子につなぐ。電源用のPWR INと取り違えないこと。別に給電している場合、USBを抜いただけではRAMは消えない。

```sh
cd ~/Documents/ChatGPT/pi-llm
make sarashina-dev-chat
```

MacでXcodeのライセンス確認が出て `make` が起動しないとき、Command Line Toolsがインストール済みであれば `DEVELOPER_DIR=/Library/Developer/CommandLineTools make sarashina-dev-chat` を使える。この指定は実行するコマンドだけに適用される。

このコマンドでMac用のCLIとPi用の実行ファイルをビルドして、必要な変更だけをRAMに送り、そのまま入力を始められる。すでにビルド済みなら次の1行でよい。電源を切ってSD版に戻った後も使える。

```sh
./build/pillm dev chat --keep-open --ram --reuse --length 24
```

長時間の作業には `--keep-open` を推奨する。対話を終了するまで同じ接続で更新と推論を続け、ポートを開くたびにMacが行うUSBの制御転送を減らす。`make sarashina-dev-chat` もこの方式。接続を維持している間は他のターミナルから同じPiに送らず、ビルドだけを行う。毎回ポートを解放する場合は `--keep-open` を外す。`--reuse` は直前の入力に共通する冒頭部分を再利用する別の指定。

複数の調査で1台のPiを使う場合は、[Macの実機計測キュー](../../MEASUREMENT_QUEUE.md)を使う。現在はQwenのQW41計測に対応する。`./build/pillm queue worker` が起動中は、待機中も直接の `dev`・`usb` 操作を拒否する。手動の対話は `./build/pillm queue pause` の後、`queue list` で `paused` を確認してから始める。対話を終えたら `./build/pillm queue worker --resume` で再開する。

ポートを自動選択する `dev chat --keep-open` は、起動時にPiが見つからないときや質問中に切断を検知したとき、最大30秒間、1秒おきにMacのUSB一覧を確認する。入力待ち中はポートを監視せず、次の質問で切断を検知する。復帰後も `/length` の値は保つ。途切れた質問は自動で再送しないので、必要ならもう一度入力する。複数の候補があるときや `--port` で指定したときは自動で選び直さない。

Piの電源が落ちるとSD版に戻る。再接続後、`--ram` 付きの対話なら `/status` で確認して `/reload` で手元の版を戻せる。通常の対話なら `/quit` の後に `./build/pillm dev chat --keep-open --ram --length 256` で起動し直す。更新中に切断した場合はエラーで終了する。MacがUSBアドレスを割り当てられずポートを無効にした場合は、Piの給電をいったん全部外し、別の差込口で試す。USBシリアルポート自体が作られていなければ、`--port` でも開けない。

1問だけ試すなら次のコマンドで、手元のビルドと違うときだけRAMへ読み込んでから質問する。プロンプトの検査に失敗した場合は、更新を始めない。

```sh
./build/pillm dev ask --ram --length 6 '日本の首都はどこですか。'
```

長い入力は最初の答えが出るまで時間がかかる。ストリーミング可能な版では、入力が16トークンを超えると途中経過も表示する。

`dev chat --ram` の入力待ち中に、別のターミナルで `make sarashina-dev` を実行してからチャット内で次の操作ができる。ビルドの成功を確認してから `/reload` と入力する。パスやオプションは付けず1行ずつ入力する。

| 操作 | 動作 |
|---|---|
| `/status` | 実行中のコードとモデル、GPU検査の状態を読む |
| `/plan` | 新しいビルドで必要な転送量を見積もる。まだ更新しない |
| `/reload` | 手元のビルドを再確認し、変更があればRAMに反映する |
| `/length 48` | 次の質問から最大48トークンにする |
| `/quit` | チャットを終了する。電源を切るまではRAMに残る |

対応する別のモデルを何度も試すときは `./build/pillm dev chat --keep-open --ram --delta --reuse` で開始すると、最初の反映と各 `/plan`、`/reload` に同じ差分転送の設定を使える。SDの初版からはまず元の290 MB版で開発版を起動する。更新中にエラーが起きるとチャットは終了する。途中までの版に質問は送らない。

現在動いている版にそのまま質問するなら `--ram` を外す。

```sh
./build/pillm dev status
./build/pillm dev ask --length 6 '日本の首都はどこですか。'
./build/pillm dev chat --length 24
```

`あなた >` が表示されたら、日本語を入力してEnterを押す。これは入力待ちの表示。1行が1問で、前の回答は次の入力に含まれない。`/length 48` で次からの生成上限を変え、`/quit` で終了する。新しいRAM版では生成が進むたびに回答が表示される。文字が複数のトークンに分かれた場合は、その文字が揃うまで待つ。最後の `first` は1個目までの時間、`decode` は2個目以降の速度、`total` はPi上の合計時間。初回の検査やUSB転送はこの時間に含まれない。

`dev ask` と `dev chat` は、起動中のファームウェアで使える高速な計算方法を自動で選ぶ。初回はCPUとGPUの積和結果を比較し、合格したときだけ推論する。SD上の初版と旧RAM版では毎回検査する。新しい版は検査に成功したことを記憶し、同じ起動中は繰り返さない。指定を省くと1問の `ask` は最大6トークン、`chat` は最大24トークン。1トークンは1文字とは限らない。標準版では質問はUTF-8の1行で4,096バイトまで、入力と生成上限の合計は1,024トークンまで。上限を超えたときは `/length 6` などで短くしてからもう一度送れる。

`source=sd` はSD起動中、`source=ram` はUSBから起動した状態。`valid=true phase=idle` なら推論を試せる。`model_crc=96b9bf49` は元の290 MB版。起動直後は読み込みと検査を待つ。最初の起動には約1分かかる。

### 2,048トークン版

高速化版Yで、過去の各位置を参照するためのキーを8ビット、値を7ビットで保存する（K8V7）。重みは元の290 MB版を使う。KVは24層合計59.25 MiB。標準の1,024トークン版と別の `build/sarashina/dev-kv2048/` に作る。

```sh
make cli sarashina-dev-kv2048
./build/pillm dev ask --kv2048 --ram --length 6 '日本の首都はどこですか。'
./build/pillm dev status
./build/pillm dev chat --kv2048 --keep-open --reuse --length 256
```

起動後の目印は `source=ram`、`context=2048 kv=K8V7`、`mode=Y gpu_checked=true`。電源を切ると元のSD版に戻る。再び使うときは `--kv2048 --ram` を一緒に指定する。元の重みが使用中ならそのまま使い、対応するローダーで別の重みから戻す場合はSDから読む。重みをUSBで送ることはなく、`--delta` は併用できない。旧版に `--kv2048` だけで質問しようとすると送信前に止まる。

質問はUTF-8の1行で16,384バイトまで。**本文のトークン数＋制御用3＋生成上限が2,048以下**になるようにする。`--length 256` なら本文は最大1,789トークン。実際に出た文字数に関係なく、指定した上限分を先に確保する。超えたら `/length 32` などに下げ、質問をもう一度入力する。`--reuse` は直前の入力の共通部分だけを再利用し、会話の履歴は引き継がない。

Macだけで試すには `./build/pillm dev sim --kv2048 --prepack --reuse --length 6`。上限試験を行うにはQEMUで `make test-sarashina-dev-kv2048`、Piでは上の短問が成功した後、チャットを閉じて `make test-sarashina-dev-kv2048-board` を実行する。実機試験は起動中のイメージと手元のCRCが一致するときだけ質問を送る。試験中は他のクライアントで同じUSBポートを開かない。[測定条件と結果](../../experiments/2026-12-24-sarashina-kv2048-ram.md)。

#### K8V7のAttention高速化版を試す

同じ290 MBの重みと59.25 MiBのKVキャッシュで、Attentionの計算方法を切り替える。`--kv-fast` は実行環境ごとに適した長さ2,048の高速化版を選ぶ。まずMacのQEMUだけで試す場合は次のコマンドを使う。

```sh
make cli sarashina-dev-kv-fast
./build/pillm dev sim --kv-fast --prepack --length 6 '雪は何色ですか。'
./build/pillm dev sim --kv-fast --prepack --reuse --length 6
```

Piでは `--kv-fast --ram` と指定する。Macにある高速化版と起動中のイメージのCRCを比較し、違う場合だけファームウェアをRAMに送る。SDに書き込まず、290 MBの重みをUSBで送ることもない。起動済みのK8V7版を変更せずに質問するには `--kv2048` だけを使う。通常のK8V7版に戻したいときに限って `--kv2048 --ram` を使う。

```sh
make cli sarashina-dev-kv-fast
./build/pillm dev ask --kv-fast --ram --length 6 '日本の首都はどこですか。'
./build/pillm dev chat --kv-fast --ram --keep-open --reuse --length 64
```

同じ `make sarashina-dev-kv-fast` で次の2つを作る。重み、トークナイザー、RoPEの表は `build/sarashina/dev-kv2048/` を共用する。

| 実行先 | 片方だけビルドする場合 | イメージ |
|---|---|---|
| Pi Zero Wの `dev chat` / `dev ask` | `make sarashina-dev-kv-fast-pi` | `build/sarashina/k8v7-fast/pi/boot/kernel.img` |
| Macの `dev sim` | `make sarashina-dev-kv-fast-sim` | `build/sarashina/k8v7-fast/run/boot/kernel.img` |

Pi用はKとVに共通の1 KiBの表を使って16符号ずつ復号する。ARM1176のVFPv2で8時刻分のキーを2ヘッドに使い、値は16時刻ずつ順に足し込む。QEMU用は積の表とスカラー積和を使う。共通のSoftmaxでは指数を8個まとめて評価し、分母の加算順と最後の割算を維持する。[旧高速化版との比較と変更点](../../experiments/2026-12-24-sarashina-attention-next.md)。

さらにPiの高速化版では、[ゲート側のSiLUをGPUによるもう一方の射影と同時に実行](../../experiments/2026-12-24-sarashina-silu.md)し、[同じ入力の詰め直しを省略](../../experiments/2026-12-24-sarashina-qpu-input.md)する。詰めた入力を共用するのは同じ層で入力と列範囲が一致する場合だけ。前の質問の冒頭を使う `--reuse` とは別の仕組みで、単発の `dev ask` にも効く。

`dev sim` はCPU経路Fで動く。検証済みのq4x16では[4ビットのまま直接積和](../../experiments/2026-12-24-sarashina-q4-cpu.md)し、2入力で同じ係数を使う。生のSFM2や対象外の形状は従来の展開処理に戻る。直接積の `PROFILE F` では係数の取り出しが `unpack` から `cpu` に移る。実機のYは射影にQPUを使うので、Fとは生成速度もスコアも異なり得る。

今回の同じ起動中の比較では、2,040トークンの日本語入力に続く生成が旧版2.297秒/個、新しいAttentionで1.528秒/個だった。短文4問での短縮は1.32%にとどまった。ここではゲートとGPUへの入力は旧版と同じにそろえた。

[実行用イメージ同士での上限確認](../../experiments/2026-12-24-sarashina-attention-next/pi-window.txt)では、2,047入力に1個答えるまでが1,115秒から816秒、同じ入力の直後の再実行は2.07秒から1.54秒。こちらは別起動・各1回の参考値で、現行の実行版はゲートの並行処理と入力の共用も有効にした。

前回の[Pi Zero Wでの3方式の比較](../../experiments/2026-12-24-sarashina-k8v7-fast/board-triple.txt)では、2,040トークンの日本語の続きを1個生成する時間が汎用版4.112秒、スカラー版3.406秒、当時の短ベクトル版2.315秒だった。今回の試験とは質問が異なる。[同じ入力で旧版と新版を比べる手順](../../experiments/2026-12-24-sarashina-attention-next/README.md)も残している。

対話中は同じターゲットをビルドし直し、`/plan` と `/reload` で反映できる。通常のK8V7版を比較したい場合は `make sarashina-dev-kv2048` を実行し、`--kv-fast` を `--kv2048` に替える。

従来版とスカラー版の1層だけを比較するときは実行用と別の計測版を使う。下の `check` は6通りの長さで内側の時計を外して比較する。`stages` では2,047位置で復号を含む内積と重み付き和などの時間も測る。[全層の照合と結果の読み方](../../experiments/2026-12-24-sarashina-k8v7-fast.md)。

```sh
make sarashina-dev-kv-fast-bench
SARA_KV_FAST=check go test -buildvcs=false -count=1 -timeout 15m -v ./cmd/pillm -run '^TestDevKVFast$'
```

#### 2,048位置版の時間の内訳を調べる

通常のカーネルを残したまま、次のコマンドでQEMU用の計測版を作れる。上の `make sarashina-dev-kv2048` で用意した同じモデルを使う。ポートを開いたり、PiやSDに書き込んだりする処理はない。

```sh
make sarashina-dev-kv-probe
SARA_KV_PROBE=layer go test -buildvcs=false -count=1 -v -timeout 15m ./cmd/pillm -run '^TestDevKVProbe$'
```

`layer` は1層のAttentionを9通りの長さで比較する。`sim` は日本語10件の通常推論も実行し、`control` は同じ質問を通常版に送る。これらの通常推論には `-timeout 3h5m` を使う。QEMUではCPU経路Fを使うため、GPU経路Yでの速度を知るには実機の記録が必要。[実機のログ、測定の手順と集計](../../experiments/2026-12-24-sarashina-y-bottleneck.md)。

計測版を独自に組む場合は、`kv-probe` の射影別タイマーに注意する。`input-groups` で入力を共有する Q・K・V と、`gate-overlap` で SiLU と並行して実行する up 射影は、個別のタイマーを通らない。該当する `proj_q`、`proj_k`、`proj_v`、`proj_up` の 0 は未計測を表す。

旧ループのBF16と現行ループの4形式を同じ数値で比べる場合は、別の計測版を使う。全形式で同じ結果になるように作った入力で、出力1,280要素を毎回照合する。

```sh
make sarashina-dev-kv-format
SARA_KV_PROBE=format go test -buildvcs=false -count=1 -v -timeout 15m ./cmd/pillm -run '^TestDevKVProbe$'
```

命令数を比較する場合は `layer` を `icount` に、`format` を `format-icount` に置き換える。このときの `us` は1命令を16 nsとした仮想時間で、実機の所要時間には使えない。

### Piを使わずに同じビルドを試す

Macの `qemu-system-arm` が使える場所で、同じ開発版のCPU処理を確認できる。Piをつないだままでも、この操作は実機のUSBもSDも使わない。

```sh
cd ~/Documents/ChatGPT/pi-llm
make sarashina-dev-sim
```

このコマンドはMacにあるモデルを使い、ビルドして対話を始める。既定の290 MB版では `--prepack --reuse --length 6` を使う。Xcodeのライセンス確認で止まる場合は、Command Line Toolsを指定して `DEVELOPER_DIR=/Library/Developer/CommandLineTools make sarashina-dev-sim`。手元に用意した別のモデルを使うときは `make sarashina-dev-sim DEV_MODEL=build/sarashina/mixed/small-direct-vocab.sfm` のように指定する。これは手元の開発用ビルドもそのモデルに切り替える。次の実機更新前に元のモデル用のビルドに戻すには `make sarashina-dev` を実行する。

個別にビルドや実行を行う場合は次のコマンドを使う。

```sh
make cli sarashina-dev
./build/pillm dev sim --length 6 '日本の首都はどこですか。'
./build/pillm dev sim --length 6 --reuse
```

1行目はビルド済みなら不要。2行目は1問、3行目は対話。入力と生成、上限、`/quit` などの操作は実機と共通。質問を短く修正する場合は、毎回起動し直すより対話で試す方が早い。エミュレータの速度をPiの実測に使わない。

既定の290 MB版と298 MB版では、繰り返し起動する場合に `--prepack` で[初回の待ち時間を短くできる](../../experiments/2026-12-23-sarashina-sim-boot.md)。

```sh
./build/pillm dev sim --prepack --reuse --length 6
```

Macが一時コピーのCRCを検査し、推論用に重みを並べる。仮想ARMが配置後のCRCをもう一度検査してから入力を受け付ける。既定の290 MB版を使った3回ずつの直接比較では、起動の中央値が11.91秒から3.50秒になった。`入力受付まで` は手元のファイルの検査を含めたMacでの実時間。生成後の `first`、`decode`、`total` は仮想ARMでの値。実行には手元でビルドした `build/sarashina/zero/mix` と `build/sarashina/0.5b/config.json` を使う。通常のビルドと同じく信頼できるプロジェクト内で実行する。Mac側は最大4タイルを同時に復号する。同時に復号するタイルを1つに限る場合は先頭に `SARA_SIM_WORKERS=1` を付ける。1から4までを指定できる。

一時ファイルは既定の290 MB版で約666 MB。検査が終わると削除する。起動時の変換が速くなっても、推論を行うのは同じ仮想ARM。仮想ARMでの配置変換そのものを検査するときは `--prepack` を外す。通常の対話の検査は `make test-sarashina-sim`、両方式の起動比較と破損検出は `make test-sarashina-sim-boot`、異なる質問を送ったときの上位2候補と生成文の照合は `make test-sarashina-sim-prompts`。いずれも既定の290 MB版を用いる。

対話中は `/status`、`/plan`、`/reload` が使える。QEMUの `/status` で表示される `source=ram` は仮想RAM。CPUで実行するので `gpu_checked=false` のままで正常。別のターミナルで `make sarashina-dev` を実行し、成功後に `/plan` と入力する。表示されるUSB転送量は仮想シリアルを流れるペイロードの見積もり。

- `action=keep` なら同じビルド。`/reload` でもそのまま使い、質問の再利用も維持する。
- 同じ重み・同じ配置でコードが変わったら、`/reload` で起動中のQEMUにコードを送り、RAMで実行を引き継ぐ。
- `action=restart-qemu` ならモデルか配置が変わった。仮想SDのない対話版は `/reload` で別のQEMUを起動し、照合に成功してから切り替える。切り替え時は一時的に2台分のメモリが必要。ビルド途中の不一致などで読み込めなければ元のセッションが残る。
- 進行中の仮想シリアル転送が失敗した場合は対話を終了する。再び `dev sim` を起動すれば手元のビルドから始まる。

`/quit` で対話を終了する。`Ctrl+C` で起動や生成を中断した場合も、QEMUと作業中の一時コピーを片付けてから終了する。

`dev sim` はUSBポートを開かず、SDも使わない。Mac上の一時ディレクトリにカーネルと重みを複製し、[QEMUのloader](https://www.qemu.org/docs/master/system/generic-loader.html)でRAMに入れて、実機のコード更新と同じ入口から起動する。`--prepack` を付けない場合、必要な一時領域は重み1本分程度。コードと重みの照合、配置変換が終わると複製は取り除く。ARM側のCPU推論に限定しているため、GPUの検査、USBの接続、SDからの読込を確認したい場合はそれぞれ実機または後述の仮想SD試験を使う。

### 同じ質問の一部を直して試す

```sh
./build/pillm dev chat --ram --reuse --length 24
```

`--reuse` を付けたときだけ、[直前の質問と先頭から完全に一致する入力トークンの計算](../../experiments/2026-12-23-sarashina-prefix.md)を再利用する。例えば長い説明文を毎回貼り、最後の質問だけを変えるときに使える。1行ごとに全文を送る。同じ文でも最後の1トークンは計算し直す。質問や生成した答えを次の質問に付け足す機能はない。再利用の件数はチャット内に表示される。

チャットを開始するたびに識別子を変える。通常の質問、検査、モデルやコードの切り替え、中断を挟むと再計算する。`dev status` は再利用を妨げない。`prefix_cache=true` は対応版を示す。セッション識別子は認証用ではない。前のK/Vを消去する機能もないため、信頼できるMacで使う。

### ファームウェアだけを変更したとき

```sh
make sarashina-dev-run
./build/pillm dev ask --length 6 '日本の首都はどこですか。'
```

`make sarashina-dev-run` はビルドと転送を続けて実行する。モデルは既定で元の290 MB版。別のモデルでコードを直す場合は毎回同じ `DEV_MODEL` を指定する。実行中の重みの長さとCRCが一致し、RAM上の配置も互換なら重みは送らない。転送と起動だけやり直すには `./build/pillm dev run`。

`./build/pillm dev run --if-changed` は実行中のRAM版とローカルのコード、モデル、配置が一致して待機中なら送信も再起動も省く。`RAM unchanged, 0 bytes sent` が出れば直前のGPU検査の結果も残る。`dev ask --ram`、`dev chat --ram`、`make sarashina-dev-chat` でもこの仕組みを使う。別の更新が途中で止まっていれば自動で取り替えずエラーにする。`./build/pillm dev plan --if-changed` で事前に変更内容を確認できる。

コードだけを指定した更新は、[応答待ちの見直し](../../experiments/2026-12-23-usb-ready.md)と[ARMの照合処理の短縮](../../experiments/2026-12-23-usb-crc.md)を経て、実機で中央値2.53秒になった。更新処理の開始から新しい版の応答確認まで。ポートのオープンを含み、ビルド、CLIの起動、初回のGPU検査を含まない。重みを再利用するときも配置後の全領域を照合する。引数を省くとMacのモデルファイルも検査する。

必要なら検査や1問の計測を個別に実行できる。

```sh
./build/pillm usb --sara-audit
./build/pillm usb --sara-check
./build/pillm usb --sara-mode Y --length 6 '日本の首都はどこですか。'
```

`--sara-audit` は高速復号の全タイルの検査。モデルや復号実装を変えたときに使う。`--sara-check` はGPU出力とCPU参照を比較する。未検査のGPUによる推論は拒否される。[CPU側の4行まとめた展開と先読み](../../experiments/2026-12-23-sarashina-unpack.md)で、実機のGPU検査は9.77秒から5.34秒になった。手動の全タイル監査も行うと約9.87秒加わる。`usb --length 6 '質問'` はCPUで実行する。

| 起動中の版 | `dev ask` が選ぶ方式 | 何が変わるか |
|---|---|---|
| SDの初版、従来のRAM更新版 | E | CPUで次のタイルを復号しながらGPUで積和 |
| `SARA_PITCH=1` | G | [幅4,096の行に64バイトの余白を置く](../../experiments/2026-12-22-sarashina-stride.md) |
| `SARA_EAGER=1` | H | [GにrANSの先読みを加える](../../experiments/2026-12-22-sarashina-rans.md) |
| `SARA_PREPACK=1` | I | [起動後に4ビットへ一度だけ組み替え、CPUで展開](../../experiments/2026-12-22-sarashina-prepack.md) |
| `SARA_DIRECT=1` | J | [16行単位で並べ、GPUで直接4ビットを読む](../../experiments/2026-12-23-sarashina-q4-gpu.md) |
| `SARA_DUAL_Q4=1` | K | [Jの加算と乗算を同時に発行](../../experiments/2026-12-23-sarashina-dual.md) |
| `SARA_ROW_INDEX=1` | L | [Jに埋め込みの途中から読める索引を追加](../../experiments/2026-12-23-sarashina-embed.md) |
| `SARA_SCALE_AHEAD=1` / `SARA_SCALE_LUT=1` | M / N | [倍率をGPUの実行中に変換。Nでは表を使う](../../experiments/2026-12-23-sarashina-scales.md) |
| `SARA_DUAL_LUT=1` / `SARA_PAIR_Q4=1` | O / P | [NとKを組み合わせ、Pは入力2位置で重みを共有](../../experiments/2026-12-23-sarashina-prefill.md) |
| `SARA_WORKERS_10=1` / `SARA_WORKERS_12=1` | Q / S | [Pの行列を10または12の仕事に分ける](../../experiments/2026-12-23-sarashina-workers.md) |
| `SARA_GQA=1` / `SARA_KV_HEADS=1` | U / V | [同じ履歴を使う2ヘッドを一緒に処理。Vは履歴の配置も変更](../../experiments/2026-12-23-sarashina-attention.md) |
| `SARA_TMU_AHEAD=1` | W | [GPUで次の重みを先読みする](../../experiments/2026-12-23-sarashina-tmu.md) |
| `SARA_QUAD_Q4=1` | X | [プロンプトの最大4位置で重みを共有する](../../experiments/2026-12-23-sarashina-four.md) |
| `SARA_SCALE_WORDS=1`（既定） / `SARA_SCALE_PLD=1` | Y / Z | [ARMで倍率を4個ずつ表から引く。Zは先読みも行う](../../experiments/2026-12-23-sarashina-scale-load.md) |

初めてYの配置に変換するときは[4行ずつ並べ替える](../../experiments/2026-12-23-sarashina-repack.md)。実機では同じ重みの変換時間が27.79秒から21.58秒になった。配置を引き継ぐ次回以降の更新ではこの変換は省かれる。

Yでは[GPUの結果を8個ずつ回収](../../experiments/2026-12-23-sarashina-collect.md)する。GPU検査に合格したあとは、[第2の復号用配列](../../experiments/2026-12-23-sarashina-scale-cache.md)と[第1の配列の末尾](../../experiments/2026-12-23-sarashina-banks.md)に一部の倍率を保存する。既に確保した領域を使う。CPUのみのF、手動モードI、全タイル監査では配列の用途が変わる。続くYも正しい値を計算できるが、倍率を毎回作り直す。再度 `usb --sara-check` を通すと再利用できる。

#### Yの処理を個別に試す

`make SARA_ATTN_TILE=0 sarashina-dev-run` のように元に戻す項目を選んで比較できる。測定した質問や処理区間が違うので、リンク先の短縮率は足し合わせない。

| 既定の指定 | 個別に戻す値 | 処理 |
|---|---|---|
| `SARA_SD_BURST=8` | 1 | [連続したクラスタを最大8個まとめて読み込む](../../experiments/2026-12-23-sarashina-sd-burst.md) |
| `SARA_CRC_ARM=2` | 0 | [重みの照合でARMのメモリ読み出しとシフトの順序を調整する](../../experiments/2026-12-23-usb-crc.md) |
| `SARA_PACK_LANES=1` | 0 | [4ビットへの変換と並べ替えを4行分まとめる](../../experiments/2026-12-23-sarashina-repack.md) |
| `SARA_SCALE_BANKS=1` | 0 | [倍率を保存する範囲を広げる](../../experiments/2026-12-23-sarashina-banks.md) |
| `SARA_ATTN_TILE=4` | 0 | [Attentionを4時刻ずつ計算する](../../experiments/2026-12-23-sarashina-time-tile.md) |
| `SARA_GATE=4` | 0 | [ゲートのSiLUを4要素ずつ計算する](../../experiments/2026-12-23-sarashina-silu.md) |
| `SARA_QUAD_MIN=9` | 17 | [9個以上の入力では4個組の端数を最大3個埋める](../../experiments/2026-12-23-sarashina-prefill-tail.md) |

[過去のキーと値の配列順を変える案](../../experiments/2026-12-23-sarashina-kv-layout.md)と[GPU命令を並べ替える案](../../experiments/2026-12-23-sarashina-qpu-schedule.md)は比較用に残した。両方とも既定では使わない。

Yでは次の2つも指定できる。通常のYでは両方とも既定値は0。Pi用の `sarashina-dev-kv-fast-pi` だけは両方とも2を使う。試験のために `SARA_GATE` を4以外に変えた場合、ゲートの並行処理は無効になる。

| 指定 | 0 | 1 | 2 |
|---|---|---|---|
| [`SARA_GATE_SCHEDULE`](../../experiments/2026-12-24-sarashina-silu.md) | 両方の射影後にSiLUと積 | SiLUと積を別々に計算 | SiLUをupの計算に重ね、積は完了後に計算 |
| [`SARA_INPUT_REUSE`](../../experiments/2026-12-24-sarashina-qpu-input.md) | 毎回入力を用意 | 同一射影内で共用 | Q/K/V間とgate/up間にも広げる |

ゲートを分けるだけの `SARA_GATE_SCHEDULE=1` ではgate/up間を共用しない。Pi用で両方を止める対照は `make sarashina-dev-kv-fast-pi SARA_GATE_SCHEDULE=0 SARA_INPUT_REUSE=0`。新しいAttentionはそのまま残る。元の設定に戻すには変数を付けずにビルドし直す。

表の実験用の指定は1つだけ選ぶ。例えば `make SARA_SCALE_LUT=1 sarashina-dev-run` でNを試す。手動で `usb --sara-mode` を使うなら `dev status` の `mode` に合わせる。上のYは既定のRAM版で使う。SDの初版に戻った直後は自動でEを使う。普段は自動選択の `dev ask` を使う。

### 転送量を先に確かめる

```sh
./build/pillm dev plan
make sarashina-dev-plan DEV_MODEL=build/sarashina/mixed/small-direct-vocab.sfm DEV_DELTA=1
```

`dev plan` は `dev run` と同じオプションとファイルを使い、Macでヘッダ、サイズとCRCを照合する。Piには状態と対応機能を問い合わせるだけで、更新を開始せず、途中まで送信した位置も変えない。`make sarashina-dev-plan` はその前にMacの作業用イメージをビルドし直す。実際に転送する場合は同じ条件で `make sarashina-dev-run` を使う。

- `model` 行の `source=ram` は重みを再利用する。別のモデルなら `usb`、`sd+usb`、`sd` のいずれかになる。`staged` は転送済みで起動前の状態。`resume` は処理済みのバイト数。
- `payload_usb_estimate` はカーネルとモデルを合わせた推定バイト数。`payload_usb_max` はカーネル内の共通表を再利用できない場合の量。どちらも制御命令や引用符、再試行の分を含まない。実機で290 MB版から298 MB版に替える[見積もり](../../experiments/2026-12-22-usb-dev/plan-probe.log)では、重みだけで全量なら298,149,068 B、差分なら121,296,109 Bだった。

別のモデルがRAMで実行中で、Macに用意した開発版が元の290 MBを使うとき、`--if-changed` は対応する受信側にSDからの読み戻しを依頼する。[SDの連続する部分を最大64 KiBずつ読み出す](../../experiments/2026-12-23-sarashina-sd-burst.md)。同じカードで読み戻しと検査を合わせた実測は平均52.89秒。送るのはコードの変更分で、重みはMacとPiでそれぞれ検査する。読み出しに失敗したときは自動で全量を送り直さず停止する。ローカルのモデルを明示的に転送する場合は `dev run` を使う。更新途中に再開する場合、`--delta` や `--full` を明示した場合は、この自動選択をしない。

### 別の量子化モデルを使うとき

```sh
make sarashina-dev-run DEV_MODEL=build/sarashina/mixed/small-direct-vocab.sfm
./build/pillm dev status
```

Mac側が重みの配置を読み、対応する339タイルのインデックスも作り直す。実機で確認した298,149,068 B版のCRCは `c1e2d768`。全量を転送する従来のH版では、最初の更新に約5分35秒かかった。同じ重みと配置を使う2回目以降はモデルの送信が0 Bになる。

`dev status` に `sd_delta=true` と表示されている場合、SDの290 MB版と共通のフレームを使って転送量を減らせる。まず元のモデルで通常の `make sarashina-dev-run` を実行すれば、SD初版からでも利用できる。

```sh
make sarashina-dev-run DEV_MODEL=build/sarashina/mixed/small-direct-vocab.sfm DEV_DELTA=1
```

[実機での比較](../../experiments/2026-12-23-usb-delta.md)では、298 MB版に替える際にUSBから約121 MB、SDから約177 MBを読み、更新開始からRAM起動確認まで334.8秒から181.7秒に短縮した。両条件ともビルド時間は除く。Mac側には比較元の `iso-direct-vocab.sfm` を残しておく。初回の4ビット配置への変換には別途約31秒かかる。

既定の290 MBとは違うパスを `DEV_MODEL` に指定し、N以降の方式でビルドすると、[倍率を可逆圧縮する配置](../../experiments/2026-12-23-sarashina-scale-bits.md)が自動で選ばれる。従来の配置を明示する場合は `SARA_SCALE_BITS=0`。298 MB版をそのまま展開すると第2領域が約1.93 MB不足するが、可逆圧縮により `layout=q4bits` で動作した。下側310,371,584 B、上側62,142,464 B、計372,514,048 B、`packed_crc=7072c0e8`。配置はRAM内だけで使う。SDとMacのSFM2には変更を加えない。

- 対象は本リポジトリで作った同じSarashina2.2 0.5B構成のSFM2。語彙とネットワークの形状に互換性が必要。GGUFやsafetensorsをそのまま送る機能はない。
- 別のビルドを保存する場合、`build/sarashina/dev/boot/kernel.img` と `model.sfm` は対で扱う。転送は `./build/pillm dev run 保存先/kernel.img 保存先/model.sfm`。同じ重みを使うと分かっていれば、引数は実行イメージだけでもよい。
- `build/sarashina/dev/assets` のインデックスや表が改変された場合、次回ビルド時にハッシュを照合し再生成する。SDの原本をMacにコピーした状態でも、モデルを編集する作業は別ファイルで行う。

### 元の重みに戻す

```sh
make sarashina-dev-restore
./build/pillm dev status
```

現在のコードから290 MB版をビルドし、別の重みが入っていればSDの `MODEL.SFM` を再読込する。実機では読み込みとCRC検査に約65秒かかった。RAM起動までの合計は圧縮したまま使う版で約69秒、4ビットの並べ替えを含む版で約104秒。更新したコードはRAMで動き続ける。コードと重みを両方ともSDの原本に戻すには完全に電源を切って入れ直す。

## 途中で止まった場合

`/reload` の前にビルド中のファイルが欠けていると判明した場合、変更を送らずに元の対話を続ける。ビルド完了後に再び `/plan`、`/reload` を試せる。転送開始後の接続エラーでは対話を終了する。

ポートの開閉でMac側の待ちが続き、USBの制御転送が失敗した例がある。その場合は現在のコマンドを終了し、`./build/pillm dev sim --reuse --length 6` で作業を続けられる。接続が壊れてしまうとRAM版の対策もUSBでは送れない。実機に戻る際はSDを挿したまま完全に電源を切って入れ直し、再び `dev chat --keep-open --ram` を起動する。

- まず `./build/pillm dev status`。1台のPiに対して送信、推論、検査は1つずつ実行する。転送を強制終了したときは、受信待ちのタイムアウトのため数秒待ってから状態を確認する。
- 同じ `./build/pillm dev run` を再実行すると、カーネルの長さとCRCが一致すれば確定済み位置から再開する。別のカーネルを指定するか `--fresh` で先頭に戻る。受信側が明示的に途中中断またはチャンク破損を返した場合は、状態確認後、各転送につき3回まで再試行する。
- 別モデルの受信中は重みの一部を上書きするため `valid=false`、推論は停止する。再開するか、元の重みをSDから読み直す。応答しない開発版は電源を完全に切って戻す。SDそのものが読めない場合やUSB機器を認識できない場合、USB経由の復旧は保証できない。
- `./build/pillm dev --port /dev/cu.usbmodem… status` で明示指定も可能。通常は機器の識別情報からポートを選ぶ。汎用の `sara-v1` はこの更新手順に非対応。

## 初回の準備と検証

[ツールとモデルの準備](README.md)が必要。MacのCommand Line Toolsでビルドする場合は次の例を使える。

```sh
export DEVELOPER_DIR=/Library/Developer/CommandLineTools
export PATH="/opt/homebrew/opt/llvm/bin:$PATH"
make cli sarashina-dev
make test-sarashina-dev
```

テストはQEMUの仮想FAT32カードとPL011を使う。実機のUSB列挙とVideoCore IVの動作は再現しない。最初の1回だけ、既に通常版の290 MBモデルとブート用ファイルがあるSDに開発版の `kernel.img` を入れる。SDには別モデル用のインデックスを置かない。既に開発版が動いていればこの作業は不要。

- SDに入れた初版は `sara-dev1`。最初の更新時は実行イメージを全送信する。次の `sara-dev2` 以降では実行中の語彙表4個とRoPE表を再利用でき、`--full` で通常転送に戻せる。元の290 MBへのSD再読込も受信側が `sara-dev2` 以降なら利用できる。`sara-dev3` では `dev status` に方式・GPUの検査状態・ARMに割り当てられたMiB数・重みの配置も表示する。未検査の状態は `gpu_checked=false`。初回の `dev ask` か `usb --sara-check` の成功時に切り替わる。
- `sara-dev4` 以降は `--delta` によるSD上の共通部分の再利用、`sara-dev5` 以降は `dev ask` と `dev chat` の逐次表示に対応する。`sara-dev6` 以降では転送が途切れた後に[遅れて届くデータをコマンドとして読まないための処理](../../experiments/2026-12-23-usb-framing.md)が加わる。受信側が古いときは従来の転送に切り替わる。
- `sara-dev7` 以降は[倍率表と埋め込み索引も再利用](../../experiments/2026-12-23-usb-tables.md)し、最大7個の表を省ける。同じモデルでコードを再送した試行では、USB送信量が約55万Bから約14万Bになった。省いた表はそれぞれのCRC、起動時は[配置後の重み全体のCRC](../../experiments/2026-12-23-usb-verify.md)を照合する。`sara-dev8` は `--reuse` にも対応する。
- ARMの0x05000000から0x17800000未満はモデル用の296 MiB、0x17800000から0x18000000未満は次のカーネルを検査するための8 MiB。RAM上のカーネルと動作中のカーネルは重ならない。起動前にヘッダとCRCを確認する。モデルは1本分の領域を使い回す。
- 4ビットの配置に変換する版は、ARMへの割り当てを確認し、384 MiBから444 MiB未満で必要な分だけ追加の領域を確保する。1 MiB単位に切り上げてさらに4 MiBの余裕が必要。実機の割り当ては448 MiBだった。J以降で元の290 MBを使うと、配置後は下側310,373,568 Bと上側61,242,368 B、合計371,615,936 B。元ファイルと配置後の2本を同時に保持する必要はない。実際の方式は `layout=q4x16` と `packed_crc=e6d9b407` で確認する。`pack_us=0` は変換済みの領域を再利用した印。
- USBは信用できるMacと直結する。CRCは転送の破損を検出する仕組みで、送信者の認証やコード署名は行わない。転送したベアメタルコードは機器全体を制御できるため、自分で確認したイメージだけを実行する。このリポジトリの開発用ローダーにSD書き込みコマンドはない。

電源を入れ直した直後の操作をQEMUで再現するには `make test-sarashina-sim-cold` を使う。既定の290 MB版を用意し、初版と同じ受信方式のカーネルを別の場所にビルドする。実際にSDに入れた初版の控えが手元にあれば、次のように指定してそのファイルからも試せる。

```sh
make test-sarashina-sim-cold SARA_COLD_KERNEL=build/dev-usb/sd-v1.img
```

仮想SDのFAT32から重みを読み、1回の接続で `dev chat --keep-open --ram --reuse --length 24` を開始する。初回の転送量、`/status`、`/plan`、`/reload`、終了後に同じ仮想回線で送るCPU推論の回答、仮想SDの原本を検査する。Macの実デバイスにはアクセスしない。

Macで擬似端末からの再読込を繰り返すには `make test-sarashina-sim-pty` を使う。テスト用にUSB制御処理の異なるカーネルを別の場所にビルドし、QEMUを起動する。Macのシリアル処理を通して1つの接続で33回切り替え、ビルド中の一時的な欠落と復帰、最後のCPU推論を確認する。実機は不要。物理USBの制御要求を通さないため、こちらはアプリケーション側の検査になる。

USBの応答を確認するには `make test-sarashina-ep0` を使う。QEMUのARM上でDWC2レジスタとFIFOを模擬し、制御転送とバルク転送の干渉、保留、取り消し、リセットを検査する。重み不要。物理接続の安定性は確認できない。開発版で旧処理を再現するには `make SARA_EP0=0 sarashina-dev` を使う。

[更新時間の測定と全試行のログ](../../experiments/2026-12-22-usb-dev-speed.md)も参照。
