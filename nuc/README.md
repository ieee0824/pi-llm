# Intel NUC向け x64 UEFI で Qwen を動かす

Macから質問を送り、ゲストが4ビットのQwen2.5-Coder-Instructで回答する。起動ボリュームでは[0.5B（24層）](../ja/sarashina/QWEN.md)、直結LANでは0.5B、[1.5B（28層）](../experiments/2026-12-27-nuc-coder-15.md)、[3B（36層）](../experiments/2026-12-27-nuc-coder-3b.md)を扱う。UEFIアプリがトークン化、全層の計算、語彙全体からのgreedy選択、出力のバイト列への変換を行う。OSは起動しない。Boot Servicesは維持し、終了時にはファームウェアに制御を返す。

Apple Silicon Mac上のQEMU x86_64、Q35、TCG、EDK II / OVMFで動作確認した。NUC11PAHi3の実機でも[USB起動とMacへの有線LAN診断](../experiments/2026-12-27-nuc-uefi-hardware.md)、[Qwenの推論と再質問](../experiments/2026-12-27-nuc-uefi-qwen.md)が完了した。推論の計算にはCPUを使う。

## Macで試す

リポジトリ直下で実行する。ビルド済みなら次の3コマンドをそのまま使える。通常のVMでは、画面を表示せず、シリアルは起動ログ、仮想LANは質問と回答に使う。

```sh
./build/pillm nuc sim --info
./build/pillm nuc sim --memory 65536 --audit --ping
./build/pillm nuc sim --trace --length 4 '1+1は？ 数字だけで答えて。'
```

最後の例では標準出力が `2`、診断と進捗は標準エラーに出る。このMacでTCGを使うと短い質問でも数分かかる。画面や仮想UARTを両方外し、別プロセスの受信CLIだけで確認するには `make nuc-headless` を使う。

| 目的 | コマンド |
|---|---|
| ネットワークを使わず、モデルを開かずにファームウェアを確認 | `./build/pillm nuc sim --probe --serial` |
| モデルなしで仮想USBから起動し、構成情報をLAN経由で受信 | `./build/pillm nuc sim --usb --info` |
| LANの待ち受けができない環境で質問 | `./build/pillm nuc sim --serial --length 4 '1+1は？ 数字だけで答えて。'` |
| 64 GiBのゲスト物理アドレスの低位と高位で重みを配置 | `./build/pillm nuc sim --layout --memory 65536` |
| 24層すべてのFFN gateを仮の規則で振り分け、補助CPUで検算 | `./build/pillm nuc sim --split xor8 --length 4 '1+1は？ 数字だけで答えて。'` |
| 1回の起動で複数の質問を送る | `./build/pillm nuc sim --length 5` |

質問を省略すると1行ごとに独立した文脈で推論する。`/quit` で終了。複数行のソースコードは1つの引数として渡す。入力はNFC後に最大16,384バイト、テンプレートと生成上限をあわせて4,096トークンまで。`--length` はEOSを含む予測数の上限で、通常は5、`--code` を指定したときは128。ゲストの入力待ちは15分、CLIの絶対期限は既定60分。長くする例は `--timeout 2h`。`--trace` は入力IDや生成内容も表示する。

### 初回の準備とビルド

Go 1.25以降、Apple Command Line Tools、Rustの指定版とrust-src、QEMUのx86_64システムエミュレータ、EDK IIのx64ファームウェアを用意する。モデル変換と比較では既存のMac用 `qwenpack` とAccelerateを使う。既存のモデルがあれば `make qwen-fetch` は省ける。

```sh
rustup toolchain install nightly-2026-02-12 --profile minimal --component rust-src
make qwen-fetch
make nuc-kit
```

- `make nuc-efi` は `build/nuc/guest/EFI/BOOT/BOOTX64.EFI` を作る。標準のRust UEFIターゲットからSSE2を使える設定を生成し、core・allocも同じ設定でビルドする。末尾が `-avx2-mp` の方式は補助CPUだけでAVX2を使う。実験用の `-pool4` では起動CPUもAVX2を使う。AVX-512は使わない。
- `make nuc-kit` はEFI・Mac側CLIと、診断用・推論用の2つのフォルダを作る。起動ファイルだけが必要なら `make nuc-efi cli` でもよい。
- モデルは `build/qwen/boot/model.sfm`。QW41 C、309,012,032バイト、CRC32 `be34a60c`。EFIに対応する語彙・RoPEを組み込む。起動ボリュームから読むモードはビルド時のサイズとCRC32で照合する。
- 既定でQEMUの `share/qemu/edk2-x86_64-code.fd` と `edk2-i386-vars.fd` を探す。別の場所なら `NUC_QEMU_DATA`、別名の組み合わせなら `NUC_OVMF_CODE` と `NUC_OVMF_VARS` を設定する。VMごとに変数ファイルのコピーを作る。

### Macとゲストの通信

```text
Mac の pillm                   QEMUの仮想LAN                      UEFI アプリ
127.0.0.1 の一時ポート ← 10.0.2.100:24041 ← 10.0.2.15/24 から接続
質問の UTF-8 を NFC・hex 化 → TCP → トークン化、推論、出力バイトの復号
端末表示と照合               ← TCP ← 入力ID、進捗、上位2候補、出力、終了条件
```

VMのLANは `restrict=on` のユーザーネットワークと `guestfwd` を使う。Mac側はループバックだけで待ち受ける。ファームウェアのSNPでEthernetフレームを読み書きし、IPとTCPはアプリ内のsmoltcpが処理する。TCP4サービス、DHCP、ルータは使わない。試験したOVMFでは、仮想NICを起動順に含めた場合にSNPを取得できた。ディスクが1番、NICが2番。

既定の記憶装置は読み取り専用の仮想NVMe。`--usb` なら仮想USBストレージ。ファイルはVMごとに一時ディレクトリへコピーし、終了時に破棄する。ホストの物理SSDやUSBデバイスは接続しない。1 TB全体の読書きやSSDの速度を試す構成ではない。

## 実機で試す

実機用のフォルダは `build/nuc/kit/` にある。ファームウェアにx64 UEFIアプリの実行と有線NICのSNPが必要。EFIは未署名なので、署名を必須とする環境では起動できない。実機の設定は変更していない。

| フォルダ | 含まれるもの | 用途 |
|---|---|---|
| `info/` | `EFI/BOOT/BOOTX64.EFI` と `nuc.cfg` | モデル不要。CPU、メモリ、SNP、GOP、PCI、SMBIOSを受信 |
| `qwen/` | 上記と `model.sfm` | モデルを検査して推論 |
| `lan/` | `make nuc-lan` で作るEFIと `nuc.cfg` | モデルは毎回Macから送る。起動中に交換可能 |

1. MacとNUCを信頼できる隔離した有線LANで接続する。既定例ではMac側が `10.0.2.100/24`、NUCが `10.0.2.15/24`。VMを動かすだけならMacのIP設定は変えなくてよい。実機の通信に認証・暗号化はない。共有ネットワークには公開しない。
2. 最初は `info/` の**中身**を、使ってよいFAT32のUEFI起動用USBのルートに置く。Macで `./build/pillm nuc listen --addr 10.0.2.100:24041 --info --trace` を先に起動し、NUC11PAHi3では電源投入時に[F10で起動メニュー](https://dlcdnets.asus.com/pub/ASUS/NUC/NUC_11_Performance_Kit/NUC_11_Performance_Kit_NUC11PA_TechProdSpec.pdf?model=NUC11PAHI7#page=40)を開いてUSBを選ぶ。Macに `DONE info` と `BYE` が出れば診断は完了。診断用のEFIは自動で終了するので、NUCが起動メニューに戻っても正常。
3. 診断が届いたら、次回は `qwen/` の中身を使う。Macで `./build/pillm nuc listen --addr 10.0.2.100:24041 --length 8` を起動し、その後にNUCを起動する。質問を1つだけ渡すこともできる。`/quit` で接続とEFIアプリが終了する。
4. 宛先を変える場合は、USB上に置いた `nuc.cfg` の1行を変更する。`make nuc-kit` の再実行はビルド先の例を作り直す。構文は `[info ]tcp <NUCのIPv4> <MacのIPv4> <ポート>`。同じ /24 内の別のホストアドレスを使う。待ち受け開始前にNUCを起動すると、接続に失敗する場合がある。

通信が来ないときはモニターなどのコンソールを使い、`nuc.cfg` を置かずEFIだけで起動すれば診断を表示できる。`snp=0` の場合、ファームウェアから利用できるネットワークプロトコルが見つかっていない。PCIでNICが見えていてもSNPが利用できるとは限らない。`model length`、`model header`、`model crc32` は別々の検査で、いずれも推論開始前に失敗する。CRCは転送ミスの検出用。

## LAN経由でモデルを交換する

LAN版を初めて使うときや推論プログラムを更新するときは、起動ファイルを更新する。下のコマンドはMacにファイルを作る。既存の起動ファイルと設定を退避した上で、`build/nuc/kit/lan/` の中身をFAT32の起動用USBのルートに置く。既存の `model.sfm` は残っていても開かない。**モデルの交換にはUSBを抜く必要がない**。電源断やEFI終了でモデルは消える。内蔵SSDやUSBへのモデル書き込みは行わない。

```sh
make nuc-lan
./build/pillm nuc pack --out build/nuc/compact.sfm
```

Macの直結用アダプタに `10.0.2.100/24` を設定する。既定のUSB設定は `ram tcp 10.0.2.15 10.0.2.100 24041`。Macが待ち受け、NUCから接続する。NUCのIPを変更したらCLIにも `--peer` を指定する。**信頼できる機器同士の直結専用**。送信元IPやCRC32では相手の認証や暗号化はできない。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --model build/qwen/boot/model.sfm --length 6
```

NUCの起動時にF10でUSBを選ぶ。`NUC loaded` の後、Mac側の入力例は次のとおり。

```text
/status
/kernel tile
1+1は？ 数字だけで答えて。
/load build/nuc/compact.sfm
1+1は？ 数字だけで答えて。
/swap
/status
/detach
```

- `/load PATH` はMac上のファイルのパスを指定する。新しいモデルを別領域で検証してから切り替える。`/swap` は再転送せずに現在と直前のモデルを交換する。3本目のロード中は最大3本分の空き領域が必要になる。失敗時はそれまでの2本を維持する。
- EFIの起動直後は `scalar`。Macの `--model` で転送すると、`--kernel` を省いた場合は `tile` を選ぶ。接続中の `/load` と `/swap` は対応する計算方法に切り替え、`MODEL` に実際の方式を表示する。`/info` で機器情報を確認できる。
- 改行を含む質問やスラッシュで始まる質問はJSON文字列で渡せる。例は `/ask "def square(n):\n    return"`。
- 実機では `/detach`、標準入力の終了、単発質問の完了時にモデルを保持して切断する。切断検知後は約30分間、同じMacへの再接続を試す。上の起動コマンドから `--model パス` を外すと再送せずに続行できる。途中切断で未完の転送は破棄する。`/quit` でEFIを終了する。VMではCLI終了時にVMも終了する。
- 接続中の無操作は約15分で切断となり、そこから再接続の待機に入る。待機時間が過ぎてEFIが終了したら、挿したままのUSBを再びF10から選び、`--model` を付けて転送する。
- 対象は同じ語彙を使う下表の3形状で、形式はQW41とQW4Bのみ。`pack` は32重みごとの符号付き倍率をFP32からBF16に最近接偶数丸めし、4ビットの符号とFP32ベクトルは保持する。非可逆であり回答が変わり得る。GGUFや他のモデルの読込には対応しない。既存の出力ファイルは上書きしない。
- LANモードでは `CAPS` → `RAM 1` の後、`LOAD バイト数 CRC32` に対する `SEND` を待つ。4 MiB単位で生データを送り、端数も含めて `RECEIVED 累積バイト数` を確認する。1区間の期限は60秒。受信側でCRC32、64バイトの固定ヘッダ、倍率とベクトルの有限性を検査し、`LOADED` で受理を通知する。最終応答が届かず切れた場合は再接続後に `/status` で確認する。

実機なしで転送だけ試す例は `./build/pillm nuc sim --memory 2048 --ram --model build/qwen/boot/model.sfm --ping`。[実験記録と測定条件](../experiments/2026-12-27-nuc-lan.md)も参照。

### 3BをLANから読み込む

[Qwen2.5-Coder-3B-Instruct](https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct/tree/488639f1ff808d1d3d0ba301aef8c11461451ec5) は [Qwen Research License](https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct/blob/488639f1ff808d1d3d0ba301aef8c11461451ec5/LICENSE) の対象。非商用の研究・評価用。元の重み2ファイルは計約6.17 GBで、較正ではFP32に展開する。変換したモデルはMacに保存し、NUCのRAMへ送る。

```sh
make qwen-fetch
make nuc-fetch3
GOMAXPROCS=2 VECLIB_MAXIMUM_THREADS=2 GOMEMLIMIT=14GiB make nuc-model3
make nuc-lan
```

36層対応の `build/nuc/kit/lan/EFI/BOOT/BOOTX64.EFI` に一度更新する。直結LAN版の `nuc.cfg` は同じ。先読みも試す場合はUSBを移す前に下記の学習とビルドを行う。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram \
  --model build/nuc/qwen-3b/boot/model.sfm \
  --kernel pi-block-avx2-mp --reuse --length 512 --timing
```

起動後、`>` に質問を1行ずつ入力する。通常の質問もコードも扱える。コードに絞る場合は `--code` を加える。`/load build/nuc/qwen-1.5b/boot/model.sfm` で1.5Bへ、`/swap` で3Bへ戻れる。`/status` に表示されるQW41のバイト数で確認する。3Bの本体と計算用コピーは計約3.59 GiB、1.5Bの本体と計算用コピーも残すと計約5.39 GiB。このほかにKVキャッシュ、作業領域、ファームウェアなどが必要。

**任意の3B先読み（Built with Qwen）**。Apple Silicon MacとMLX、Metalが必要。1.5B用の分類器は3Bと入力幅が異なる。次の手順は3Bの出力だけから別の分類器を作り、それを明示したビルドにのみ組み込む。重み、学習用中間ファイル、組み込み済みEFIはいずれもローカルの `build/` 以下に置く。

```sh
bash experiments/2026-12-27-nuc-15-exact/train.sh 3b
export NUC_GUIDE3="$PWD/build/nuc/coder3b/train/guide.bin"
make nuc-lan
# 1.5Bも用意してQEMUの仮想USBで検査する場合
make nuc-fetch15
make nuc-check3
```

3B用の分類器を含むEFIをUSBに入れた場合、[実機の開発用10問](../experiments/2026-12-27-nuc-coder-3b.md)で選んだ設定は次のとおり。1回につき最大1トークンを先読みする。履歴からコピーできる候補を優先し、候補がない場合は分類器の最大確率が80%以上で棄権を選ばなかったときに提案する。候補は必ず3B本体で検証する。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --peer 10.0.2.15 --ram \
  --model build/nuc/qwen-3b/boot/model.sfm \
  --kernel pi-block-guide-avx2-mp --draft 1:80 --reuse --length 512 --timing
```

`/detach` 後に同じ3Bに再接続する場合は `--model` とそのパスを外す。USBから起動し直すと再送が必要。再ビルド時にも `NUC_GUIDE3` に絶対パスを指定する。分類器のないEFIに3B用先読みを直接指定するとエラーになる。1.5Bの先読み中に分類器がない3Bへ交換したときは、先読みなしの計算方式に切り替わる。

#### 3Bと1.5Bの実機結果

[NUC11PAHi3での同一12問の比較](../experiments/2026-12-27-nuc-coder-3b.md)。正順・逆順で計測し、正解数は重複を除いた。`--code --reuse --length 192` を使用し、継続速度にはEOSの予測を含めた。応答時間は入力IDの受信から最後の予測を受け取るまで。モデルのLAN転送時間は含まない。

| QW41・方式 | 正解 | 継続予測/秒 | 最初の予測までの中央値 | 応答時間の中央値 |
|---|---:|---:|---:|---:|
| 1.5B、先読み 1:65 | 5/12 | 30.32 | 2.31秒 | 3.10秒 |
| 3B、通常 | 7/12 | 12.21 | 5.36秒 | 7.61秒 |
| 3B、先読み 1:80 | 7/12 | 15.32 | 4.90秒 | 6.64秒 |

3Bは円周上の最短距離と目標を越えずに移動する関数を追加で解けた。温度差の向きや端数処理など5問で両モデルが誤った。通常の会話や長いプログラムはこの採点の対象外。

#### NUC11PAHi3で確認した3Bの高速設定

上の3B用ガイドと実行ポート比較用のEFIを使う。事前に下の `/poolcheck` が通ったNUCで、同じ3BがRAMに残っている場合はリポジトリのルートで次を実行する。

```sh
./build/pillm nuc listen --ram --addr 10.0.2.100:24041 --peer 10.0.2.15 \
  --kernel pi-block-guide-avx2-pool4 --port mix --draft 1:80 \
  --reuse --timing --code --length 192
```

起動直後は `--model build/nuc/qwen-3b/boot/model.sfm` を追加する。通常の質問では `--code` を外す。試し終わったら `/detach` でモデルを保持できる。4本での計算に対応しない場合は `--kernel pi-block-guide-avx2-mp` に替え、先読みなしは `--kernel pi-block-avx2-mp --port fold` に替えて `--draft` を外す。

3Bだけをロードしたとき、[推論中の主要な確保量](../experiments/2026-12-27-nuc-ports/revb/memory.txt)は約3.74 GiB。重みと計算用コピーを4本で共有する。KVは1系列4,096位置分をBF16で144 MiB確保し、この3.74 GiBに含まれる。AVX2の方式や先読み、`--reuse` の有無でKVの予約量は変わらない。EFIや一時バッファは別にメモリを使う。

[上と同じ12問の再測定](../experiments/2026-12-27-nuc-ports/board/history/summary.csv)では、この設定で **19.71予測/秒**。初回待ちの中央値は4.08秒、応答完了は5.44秒。以前の先読み版15.32予測/秒から28.6%向上し、正逆2巡の972予測すべてで上位2候補のIDと得点ビット、出力、停止が一致した。正解は同じ7/12。新しいEFIの同じ起動で、先読み1:80のまま従来の3 APで15.11、命令列を `mix` に替えて17.26、仕事を配る方式を `pool3` に替えて17.37、起動CPUを加えた `pool4` で19.71予測/秒だった。

[新規8問での比較](../experiments/2026-12-27-nuc-ports/board/summary.csv)では、同じ3 APのまま先読みなしで13.17 → 13.93予測/秒、先読み1:80で14.26 → 16.33予測/秒。4本で18.40予測/秒、初回待ち中央値4.46秒。継続速度には最初の予測から最後の予測までの時間と、その間の予測数（EOSを含む）を使った。先読み・命令列・スレッド数の各比較は[実験ノート](../experiments/2026-12-27-nuc-ports.md)を参照。

[別の8問](../experiments/2026-12-27-nuc-ports/board/four/summary.csv)で4本・先読み1:80に固定し、`--port stock` から `--port mix` に替えると16.72 → 19.31予測/秒（+15.53%）。`--port fold` は19.33予測/秒で正順と逆順で順位が入れ替わった。両者の継続生成で使う1・2位置の計算コードは同じ。

#### 3Bで起動CPUを含めた4本を試す

[実験記録と再現手順](../experiments/2026-12-27-nuc-bsp4.md)。同じEFIで3通りを切り替えられる。既定の設定は変わらない。上の3B用ガイドを組み込んで `--kernel pi-block-guide-avx2-mp --draft 1:80` で開始し、まず `/vstate` で起動CPUの状態を、`/poolcheck` で256行の既知解と4本の参加を確認する。モデル転送前にもこの検査を実行できる。

```text
/vstate
/poolcheck
/vstate
/kernel pi-block-guide-avx2-pool3
Write Python function inc(x) that returns x+1. Code only.
/stats
/avx
/pool
/kernel pi-block-guide-avx2-pool4
Write Python function inc(x) that returns x+1. Code only.
/stats
/avx
/pool
/kernel pi-block-guide-avx2-mp
```

- `/vstate` では検査前後で全項目が一致することを確認する。`xcr0` はファームウェアの実際の値、`supported` はCPUIDの対応ビット、`mask` と `bytes` は保存する成分と領域の大きさ。マスクはYMM上位のみなら `0x4`、起動時からAVX-512の状態が有効なら `0xe4`。内積命令はどちらもAVX2。マスクが0なら起動CPUは使わない。`ERROR pool bsp` が出れば4本の実行は取りやめる。
- `/pool` の `ap_rows` は到着順の補助CPU別の行数、`bsp_rows` は起動CPUの行数。全行数の和が `/avx` の `rows` と一致する。起動CPUは最大256行ごとに割り込みとAVX状態を復元するので、`entered = restored = 3 × dispatches + bsp_calls` となる。`overlap_jobs` は全員の処理区間が交わった行列の数。同期版では `/pool` の各項目は0になる。
- [PIの規定](https://github.com/tianocore/edk2/blob/master/MdePkg/Include/Protocol/MpService.h#L270-L275)により、起動時点でファームウェアが非同期呼び出しを拒否する可能性がある。`ERROR pool` が出た場合は実験を止め、`/kernel pi-block-guide-avx2-mp` で従来の3本に戻す。プールではSSE2への切り替えを成功扱いにしない。

#### 3BのAVX2命令列を比較する

[実験ノート](../experiments/2026-12-27-nuc-ports.md)に元のEFIの逆アセンブル、実行ポートごとの推定、仮想機と実機の検証方法をまとめた。ここでの `--port` は行列演算の方式を選ぶ。LANの接続先は従来どおり `--addr` で指定する。指定を省けば従来の処理を使う。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --peer 10.0.2.15 --ram \
  --kernel pi-block-guide-avx2-mp --draft 1:80 --port stock --reuse --timing
```

上の例はQW41の3BがRAMにあり、対応する提案器と実験用EFIで起動済みの場合。最初は `--model build/nuc/qwen-3b/boot/model.sfm` を追加する。先読みを止めて比較するときは `--kernel pi-block-avx2-mp` にして `--draft` を外す。

```text
/port stock
Write Python function inc(x) that returns x+1. Code only.
/ports
/stats
/avx
/port fold
Write Python function inc(x) that returns x+1. Code only.
/ports
/stats
/avx
```

- `/port` は `stock`（対照）、`gpr`（汎用レジスタで補正）、`direct`（直接補正）、`pipe`（独立累積）、`shuffle`（バイト交換）、`fold`（桁ごとに後からシフト）、`split`（入力の上位と下位を分離）、`mix`（1・2位置はfold、4位置はshuffle）、`split1`（1位置だけsplitで、2・4位置はmixと同じ）から選ぶ。変更時は入力の再利用をリセットする。接続の切り替え、モデル・カーネルの切り替え後は再指定する。先読みのpool3・pool4でも使用できる。
- `/ports` は直前に明示的に選択した方式で扱った8行×32列の回数を、同時に処理した位置数別に表示する。例えば2位置を同時に処理したパネルは `n2` に1回加える。実験用の方式を明示しなかった場合は計数しない。AVX2の代替実行が発生した測定は採用しない。
- 以下はモデル不要の診断。 `/microcheck` でSSE2との全要素一致と状態復元を確認してから、例えば `/micro fold 2 hot` で測定する。位置数は1・2・4、範囲はhot・mid・stream。事前展開した `expanded` はこの診断だけで有効。所要時間はTSCの刻み数。起動CPUの状態が対応外でAVX2ハードウェアがある場合に限り、測定開始前に別コアの補助CPUを選ぶ。演算や復元に失敗したときの再試行はしない。
- `/clock` は20 msの待機を5回計測する。`/topo` はAPIC ID、物理コア、スレッドの順で4つの論理CPUを表示する。 `/contend fold stream same` で同一物理コア2本、`apart` で別コア2本、`solo` で1本、`all` で3本を測る。データはhotとstream、各1位置。演算部分を連続読み出しだけに置き換える対照は `/contend read stream all`。物理配置が取得できなければ比較を中止する。

### 1.5Bでコードを生成する

1.5Bには28層対応の起動ファイルが必要。以前の0.5B専用LAN版からの更新は1回だけで、同じIP設定ならUSBの `EFI/BOOT/BOOTX64.EFI` だけを置き換える。0.5B用の資産は共通辞書と小さいモデルのビルドにも使う。変換元を取得済みならそれぞれのfetchは省ける。

```sh
make qwen-fetch
make nuc-lan
make nuc-fetch15
make nuc-model15
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram \
  --model build/nuc/qwen-1.5b/boot/model.sfm \
  --kernel pi-avx2-mp --code --reuse --timing
```

例えば次のように質問し、0.5Bに切り替えてから1.5Bに戻せる。各モデルの切り替えで前の入力の計算結果を破棄する。入力は共通部分だけを再利用し、過去の質問や回答を自動で付け足すことはない。

```text
Pythonで整数nの絶対値を返す関数 magnitude(n) を書いてください。
/load build/qwen/boot/model.sfm
/status
/swap
/status
/detach
```

- `--code` は質問の先頭に「コードだけを簡潔に出力し、単位・境界・戻り値の型を確認する」という英語の指示を加える。単発、対話、`/ask` に適用し、コマンドには加えない。指示の28トークンも入力上限に含む。出力が長くなる場合は `--length 256` などを指定する。生成したコードの正しさは別途確認する。
- 1.5Bでは `pi-avx2-mp` を選べる。0.5B専用の提案器を使う `pi-route` と `pi-trio*` は1.5Bに直接指定できない。0.5Bで `pi-trio-avx2-mp` を指定したまま1.5Bへ交換すると `pi-avx2-mp` で計算する。そのまま0.5Bに戻すと先読みも復帰する。
- `make nuc-check15` は圧縮版も作り、仮想USB、6 GiBのメモリ、3仮想CPUのQEMUを1台起動する。LAN転送、両サイズと圧縮版の切り替え、入力再利用、AVX2、関数の生成を検査する。仮想機の速度は実機と異なる。

| モデル | QW41のバイト数 | QW4Bのバイト数 | QW41の場所 |
|---|---:|---:|---|
| 0.5B | 309,012,032 | 278,139,456 | `build/qwen/boot/model.sfm` |
| 1.5B | 965,310,528 | 868,837,440 | `build/nuc/qwen-1.5b/boot/model.sfm` |
| 3B | 1,929,527,360 | 1,736,671,296 | `build/nuc/qwen-3b/boot/model.sfm` |

[NUC11PAHi3の実機比較](../experiments/2026-12-27-nuc-coder-balance.md)では、同じ8問を正順・逆順に実行した。`--code --reuse` と `pi-avx2-mp` を指定し、継続速度はEOSを含む。最初の予測までの時間には転送・パネル作成を含めない。短いPython関数に限定した結果で、指示への違反や計算ミスも記録している。

| モデル | 継続予測/秒 | 最初の予測の中央値 | 1問の総時間の中央値 | 開発の正解数 | 別の8問の正解数 |
|---|---:|---:|---:|---:|---:|
| 0.5B QW41 | 48.50 | 0.76秒 | 1.88秒 | 5/12 | 0/8 |
| 1.5B QW41 | 22.25 | 2.37秒 | 3.93秒 | 6/12 | 1/8 |
| 1.5B QW4B | 21.92 | 2.40秒 | 3.99秒 | 6/12 | 1/8 |

追加で同じ8問を0.5B専用の `pi-trio-avx2-mp` で測ると、継続53.33予測/秒、初出中央値0.75秒、正解数は同じだった。0.5Bでこの方式を選んでから1.5Bを読み込むと、`/swap` で両モデルに対応する方式が選択される。

[メモリの内訳](../experiments/2026-12-27-nuc-coder-15.md)は、両サイズのQW41とその計算用コピーを保持した状態で約2.37 GiB。接続後に1.5Bで推論すると主要な作業領域を足して約2.49 GiB。これは確保サイズからの計算値で、ファームウェアなどは別にメモリを使う。`/info` の `conventional_mib` は起動時の値。

圧縮版だけを作る場合は `make build/nuc/qwen-1.5b/compact.sfm` を実行する。Macのモデルを既に交換できる状態なら `/load build/nuc/qwen-1.5b/compact.sfm` で試せる。[生成結果・採点・変換手順](../experiments/2026-12-27-nuc-coder-15.md)を参照。

### 共通の指示を付けて続けて質問する

毎回同じ言語や書式を指定するときは、Macの `--instructions` に共通の文章を渡せる。既にRAMにモデルがある場合は次のコマンドで再接続する。最初の接続では上記の `--model` と `--kernel` も指定する。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --reuse --code --timing \
  --instructions 'Python 3の関数を1つ書いてください。引数と戻り値は整数です。標準ライブラリは使いません。'
```

```text
/status
/ask "wait_ticks(ms)\n1目盛り250ミリ秒。0以上のmsミリ秒以上待つのに必要な最小の目盛り数を返す。"
/ask "pixel_index(x, y, w)\n横幅wの画像で左上を0番として(x,y)の画素番号を返す。"
/detach
```

`--code` の指示、`--instructions` の内容、質問の順に改行でつないで、1つのユーザー入力にする。どちらも省略可能。コマンドやシステムメッセージは書き換えない。共通の指示も入力のバイト数・トークン数に含む。最初の質問では共通の指示をすべて計算する。`--reuse` を併用すると、同じ接続の2問目以降で共通部分の計算を省ける。モデルや計算方法の変更、接続し直しで再利用対象は消える。

[1.5Bでの配置の比較](../experiments/2026-12-27-nuc-shared-instructions.md)では、毎回末尾に送っていた同じ規則を先頭に移すと、2問目以降の初出中央値は2.35秒から1.24秒になった。入力順を変えた2試行で、8問全体の時間はそれぞれ約12%短縮した。初回に同じ短縮は見込めない。

### 1.5Bの出力を保って先読みする

[計測と照合の手順](../experiments/2026-12-27-nuc-15-exact.md)。対応するLAN版EFIで1.5Bを既に読み込んだ場合、方式の変更や先読みの調整にモデルの転送やUSBの差し替えは要らない。初めて読み込む場合は次のコマンドに `--model build/nuc/qwen-1.5b/boot/model.sfm` を追加する。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --code --reuse --length 192 \
  --timing --kernel pi-block-guide-avx2-mp --draft 1:65
```

NUC11PAHi3で[開発に使わなかったコード生成12問を正逆2巡](../experiments/2026-12-27-nuc-15-exact/confirm-results.txt)した。1.5B QW41、同じ入力、同じ上限で、1,570予測の上位2候補とFP32得点のビット、出力バイト列、停止理由が全て一致した。全問が上限前に終了した。生成コードの正しさは元のモデルに依存する。

| 方式 | 継続予測/秒 | 最初の予測の中央値 | 完了までの中央値 | 12問の合計の平均 |
|---|---:|---:|---:|---:|
| `pi-avx2-mp` | 22.35 | 1.23秒 | 4.06秒 | 50.20秒 |
| `pi-block-guide-avx2-mp --draft 1:65` | **28.90** | **1.09秒** | **3.19秒** | **40.68秒** |

継続速度は最初の予測の後からEOSまで。完了時間は入力IDの受信から最後の予測までで、モデル転送、計算用の並べ替え、再接続を含まない。

- `--draft 1:65` は現在の質問と確定した出力から最大1個を先読みする。繰り返しが見つからなければ1.5B用の小さな分類器を使い、softmaxの最大値が0.65以上なら1個だけ候補にする。最大数は1〜7、下限は1〜100%、省略時は3:55。下限は正解の保証を意味しない。
- この指定は1.5Bと分類器を組み込んだ3Bの `pi-guide-avx2-mp`、`pi-block-guide-avx2-mp`、実験用の `pi-block-guide-avx2-pool3` と `pi-block-guide-avx2-pool4` に接続単位で適用する。0.5Bに交換中は現在の質問内の検索だけを使う。1.5Bに戻したときは同じ接続の設定が復帰する。
- 本体は候補を含む複数位置を同時に計算し、各位置で全語彙を採点する。先頭から本体の1位と一致するところまで採用し、外れた位置には本体の1位を出す。残りの仮の計算は捨てる。質問への回答そのものは再利用しない。
- `/stats` の `proposed` と `accepted` は候補トークン数と採用トークン数。早い段階で外れた後に破棄した候補も `proposed` に含む。候補が外れると遅くなることがある。先読みなしに戻すには `/kernel pi-avx2-mp`。配置の異なる方式への変更時は作業用コピーを作り直す。

### モデルを再送せずに接続して速度を測る

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --kernel pi-avx2-mp --timing --length 256
```

`--timing` は質問が正常に完了したらMacの標準エラーに計測結果を出す。回答の標準出力は変えない。`first_s` は入力ID受信から最初の予測受信までの秒数、`decode_s` は最初から最後の予測までの秒数。`predictions_per_s` はEOSを含む予測数から1を引いて `decode_s` で割る。1予測で終了した場合は `NA`。この行にモデル転送と入力のトークン化は含まない。別行の `NUC request` は質問送信前から最初の予測までの `first_s` と、`DONE` 受信までの `total_s` を示す。こちらにはトークン化とワーカーの起動も含む。端末への表示、ネットワーク、Mac側の負荷も測定に影響する。

### 計算方法の選択

Macの起動引数は `--kernel 名前`、対話中は `/kernel 名前`。LAN初版で使えるのは先頭3方式。`pi` 系と `--reuse` は[Piの実装を取り入れたEFI](../experiments/2026-12-27-nuc-pi-speed.md)を使う。学習済みの先読みと入力の事前配置は[追加実験のEFI](../experiments/2026-12-27-nuc-trio.md)に含まれる。旧版は未対応の計算方法を拒否する。どの方式でも全語彙から選ぶ。

| 名前 | 計算 | 用途・注意点 |
|---|---|---|
| `scalar` | 1行ずつFP64で加算 | 既存の逐次計算 |
| `tile` | 16行ずつFP64で加算 | 計算順を保つ。実機の3問で逐次版の上位2候補と点数が一致 |
| `fast` | 16行ずつFP32で加算 | 速いが長い生成で選択が変わることがある |
| `pi` | RAM上で4行×32列単位に再配置、16bit入力と4bit重みのSSE2積和 | 入力の丸めで点数や出力が変わり得る |
| `pi-mp` | `pi` の行をUEFIの補助CPUに分配 | MP Servicesと2つ以上の補助論理CPUが必要。呼び出しごとに待つ |
| `pi-twin` | `pi` と同じ計算で履歴の後続を1個先読み | 通常の予測と一致した時だけ先読み位置を使う。外れが多いと不利 |
| `pi-route` | Piの小型提案器、次点と直近の履歴で先読みするかを判断 | 当たった場合だけ先読みした位置を全語彙で採点 |
| `pi-trio` | `pi-route` の2位置分の語彙採点をまとめる | 外れたときは2件目の出力を破棄 |
| `pi-wide` | SSE2向けに入力のペアを4行分に複製 | 重みを走査する前に入力側の準備を済ませる |
| `pi-byte` | 16bit入力を上位・下位バイトに分けてSSSE3で積和 | 非対応時は `pi-wide` の演算に戻る。入力精度は同じ |
| `pi-wide-ffn`、`pi-byte-ffn` | 作業領域を再利用してFFNのgateとupで同じ変換済み入力を共用 | それぞれ `pi-wide`、`pi-byte` の派生 |
| `pi-trio-wide`、`pi-trio-ffn` | `pi-trio` と入力の事前複製を併用 | 後者はFFNの入力も共用 |
| `pi-wide-mp`、`pi-trio-mp`、`pi-trio-wide-mp` | それぞれ `pi-wide`、`pi-trio`、`pi-trio-ffn` を行分割 | `pi-mp` と同じMP Servicesが必要 |
| `pi-avx2-mp` | 隣り合う4行のパネル2枚で8行をまとめて積和 | 先読みなし。AVX2版のEFIとMP Servicesが必要 |
| `pi-trio-avx2-mp` | AVX2に先読み・同時採点とFFN入力の共用を組み合わせる | 0.5B専用 |
| `pi-fused-avx2-mp` | gateとupを同じ補助CPU呼び出しで処理 | 1.5Bの継続1位置で141回から113回へ |
| `pi-stream-avx2-mp` | 上記に加えて進捗4行をまとめて送る | 各トークンは確定次第送信 |
| `pi-block-avx2-mp` | 連続した8行分を読み出し、入力をSSE2で丸める | 入力精度と浮動小数点の計算順を維持 |
| `pi-copy-avx2-mp`、`pi-block-copy-avx2-mp` | 4行・8行配置で既出列を検索し最大3候補を検証 | 追加の学習済み分類器を使わない |
| `pi-guide-avx2-mp`、`pi-block-guide-avx2-mp` | 検索に加えて1.5Bまたは3Bに対応する分類器を使用 | 上の `--draft` で調整 |
| `pi-block-guide-avx2-pool3`、`pi-block-guide-avx2-pool4` | 質問の間だけ補助CPUを3つ維持し、`pool4` では起動CPUも行を担当する | 実験用。論理CPUが4つ有効で、非同期MP ServicesとAVX2を利用できる場合のみ |

Pi由来の方式は、各モデルの初回使用時に元ファイルと同じサイズの作業用コピーを1つ生成し、同じ配置なら再利用する。FP32への全展開はしない。先に `/kernel pi` を指定すると準備を質問時間から分けられる。`/stats` は直近の質問について、先読み提案数・採用数・行列の分配回数・失敗して単独で再計算した回数を表示する。

名前の末尾が `-mp` の方式で補助CPUを利用できないときは `ERROR mp` を返す。実行中に起動に失敗した場合は、該当の行列からその質問の最後まで単独CPUで計算する。`/stats` の `fallbacks` が0であることを確認してから並列時の速度を比較する。

`--reuse` で直前の質問と先頭IDが一致する範囲のKVを再利用する。前の回答は含めず、同じ質問でも最終位置は再計算する。モデルや計算方法の切り替え、切断で再利用対象を消す。既定では毎回すべて再計算する。[SSE2版の連続作業の測定](../experiments/2026-12-27-nuc-prefix-tasks.md)では初回の待ち時間が短くなったが、例示した答えを繰り返す誤答が多かった。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --model build/qwen/boot/model.sfm \
  --kernel pi-trio-avx2-mp --reuse --timing --length 256
```

### AVX2を実際に使ったか確認する

起動時の `avx2_hw=1` はCPUの機能を示す。`xcr0=0x0` は起動CPUでOSXSAVEが有効でなく、XGETBVを実行していない場合にも表示される。AVX2指定時は参加CPUがそれぞれ実行条件を検査し、必要な場合だけCR4とXCR0を一時変更する。計算後はYMM上位・MXCSR・XCR0・CR4の復元を検査する。既に有効なAVX-512の状態もマスクレジスタ・ZMM上位・追加ZMMまで退避して照合する。対応範囲に収まらない場合は演算開始を拒否する。OSやBIOSの設定は書き換えない。通常の同期版では条件を満たさない補助CPUはSSE2を使う。復元の不一致は `ERROR vector state` となる。

質問後に `/stats` と `/avx` を実行する。実機で「1+1は？ 数字だけで答えて。」を送った際の表示例。

```text
NUC proposed=0 accepted=0 dispatches=482 fallbacks=0
NUC AVX2 entered=1446 changed=1446 restored=1446 skipped=0 rows=1520384
```

`dispatches` は行列を分配した回数。同期版の補助論理CPUが3個なら、正常時は `entered` と `restored` がそれぞれその3倍。`changed` は一時変更を要した回数で、既に有効なら0になり得る。`rows` はAVX2で処理した行列の行数で、複数位置を同時処理した場合も行ごとに1回数える。`fallbacks` と `skipped` が0で、`entered = restored > 0` と `rows > 0` を確認する。SSE2専用の方式では `/avx` の5項目はすべて0。

[実機の比較](../experiments/2026-12-27-nuc-avx2.md)では0.5BのQW41の12問で `pi-trio-wide-mp` が49.14予測/秒、`pi-trio-avx2-mp` が56.69予測/秒。最初の予測までの中央値は0.534秒から0.326秒になった。全2,783予測の上位2候補のIDと点数が一致した。ラズパイとの比較条件、質問ごとの速度、圧縮による出力差は実験記録を参照。

## 実機のCPU、内蔵GPU、メモリ2枚について分かった範囲

[NUC11PAHi3の仕様書](https://dlcdnets.asus.com/pub/ASUS/NUC/NUC_11_Performance_Kit/NUC_11_Performance_Kit_NUC11PA_TechProdSpec.pdf?model=NUC11PAHI7#page=13)にある [Core i3-1115G4](https://www.intel.com/content/www/us/en/products/sku/208652/intel-core-i31115g4-processor-6m-cache-up-to-4-10-ghz/specifications.html) は2コア4スレッド。[今回の起動ログ](../experiments/2026-12-27-nuc-trio/board-boot.log)でも有効な論理CPUは4、GPUは `8086:9a78`（Intel UHD Graphics、48実行ユニット）。`-mp` 時には [MP Servicesの同期呼び出し](https://uefi.org/specs/PI/1.8/V2_DXE_Boot_Services_Protocols.html)で3つの補助論理CPUを起動し、行ブロックを分担する。起動CPUは並列計算中に完了を待ち、処理の前後に制御や通信を行う。実行回数を数えており、各スレッドの使用率は計測していない。[表示用のGOP](https://uefi.org/specs/UEFI/2.11/12_Protocols_Console_Support.html)は画面出力用で、推論はCPUのみ。

[実機の診断ログ](../experiments/2026-12-27-nuc-uefi-hardware/info-01.log)では各32 GiBの2枚を検出した。SMBIOS Type 20のインターリーブ位置は1と2、深さは両方とも1。これだけでは特定の物理アドレスがどちらのDIMMに入るかは分からない。

UEFIでは空いている物理ページの範囲を指定して確保できる。どのDIMMへ到達するかはメモリコントローラの設定に依存する。[Tiger Lake資料](https://cdrdv2-public.intel.com/631121/631121_TGL%20Datasheet%20Volume1of2%20rev012_PUBLIC.pdf#page=93) と [Intel FSP設定](https://github.com/intel/FSP/blob/master/TigerLakeFspBinPkg/Client/Include/FspmUpd.h#L2254-L2269) にはインターリーブとチャネルハッシュの設定がある。実機の有効値は未確認。

先頭層のgateを行で二分し、各担当の量子化コードと倍率を64バイト単位で再配置した。次の表は仮のアドレス規則で狙った側に入るライン数。総数は42,560。

| 置き方 | bit 6で集計 | bit 8 ⊕ 10 ⊕ 11 ⊕ 17で集計 |
|---|---:|---:|
| 前半と後半にまとめる | 21,280 | 21,280 |
| bit 6を使って配置 | 42,560 | 21,280 |
| XORを使って配置 | 21,280 | 42,560 |

これらの比率はゲスト物理アドレスから計算した値。仮想DIMMの性能測定値ではない。別の試験ではQEMUのRAMを2つの32 GiB領域に分け、Mac側で両方のデータを直接検査した。領域の分割が明示されている場合に限り、低位と高位を選ぶ方法で別々に置けた。

`--split bit6` と `--split xor8` は各層のgateを再配置して2つの補助CPUで行を分担し、通常計算と全行のビットを照合する。再配置と二重計算を伴う検算モード。GPUは使っていない。表示用のGOPやPCIデバイスの列挙で、内蔵GPUにLLMの演算を投入できるとは判定できない。[Intel GPUコマンド仕様](https://cdrdv2-public.intel.com/703062/intel-gfx-prm-osrc-tgl-vol-08-command-stream-programming.pdf#page=6) に対応する実装、同期、実機での検証が別に必要になる。

## 再現テスト

推論を伴う試験はMacのCPUを数分以上使う。試すときは必要なコマンドを1つだけ実行する。診断だけなら `./build/pillm nuc sim --info` で完了する。

LAN版の起動ファイルと `build/nuc/compact.sfm` を上の手順で作成済みの場合、下のコマンドで転送の異常系とPi移植のUEFI試験を順番に実行できる。各試験はQEMUを1台だけ起動する。実機には接続しない。

```sh
NUC_RAM_TEST=build/nuc/compact.sfm NUC_PI_TEST=build/nuc/compact.sfm NUC_TRIO_TEST=build/nuc/compact.sfm \
  go test -buildvcs=false -count=1 -parallel=1 -timeout=170m -v -run '^TestNuc(RAMVM|PiVM|TrioVM)$' ./cmd/pillm
```

AVX2の検査は対応CPUと非対応CPUの2つのVMを順番に実行する。

```sh
NUC_AVX_TEST=build/nuc/compact.sfm NUC_AVX_OFF_TEST=build/nuc/compact.sfm \
  go test -buildvcs=false -count=1 -parallel=1 -timeout=115m -v -run '^TestNuc(No)?AVX2VM$' ./cmd/pillm
```

| コマンド | 試験内容 |
|---|---|
| `make nuc-check3` | 9 GiBのVMで3Bのコード生成、通常経路との一致、接頭辞再利用、1.5Bとの切り替えを検査。`NUC_GUIDE3` 指定時は3Bの先読みも使用 |
| `make nuc-check-ports-micro` | モデルを転送せず、CPUの配置・マイクロベンチ・AVX2非対応時の拒否を順に検査 |
| `make nuc-check-ports` | 上の検査の後、3Bの旧通常版・8行の通常版と先読み版・プールを同一VMで比較。変換済み3Bと `NUC_GUIDE3` が必要 |
| `make nuc-check-pool` | `NUC_GUIDE3` と変換済みの3Bが必要。軽量検査の後、4 vCPUのVMで同期3本・質問単位の3本と4本を正逆2巡で照合 |
| `make nuc-check-exact` | AVX2なしのVMでSSE2への切り替え、AVX2対応VMで1.5Bの上位2候補・得点・出力の一致と先読みの採否を確認。VMは順に1台ずつ |
| `make nuc-test` | Rust単体試験、Macのプロトコル検査、VMでの起動・異常系、LANでの入力復旧、2種類のキット |
| `make nuc-check` | 不正入力8件に続けて既知の1問、独立したGo参照版との比較 |
| `make nuc-headless` | 画面とUARTを両方外し、別プロセスのMac受信CLIで診断と推論 |
| `make nuc-nvme` | 1 TBの仮想NVMe、FAT16、e1000、64 GiB、2コア4スレッド。qemu-imgが必要 |
| `make nuc-gpt` | 同じ構成でGPTと512 MiBのFAT32を使用。macOS、疎ファイル対応、GNU mtoolsが必要。別の場所にある場合は `NUC_MTOOLS` に実行ファイルを指定 |
| `make nuc-confirm` | 3問を巡回させる3起動。入力ID、予測、復号、終了条件、次点と点数差 |
| `make nuc-split` | 別の質問で通常版、Bit6、Xor8の全層検証を比較 |
| `make nuc-banks` | 32 GiBの疎ファイル2個を使うゲストRAMの照合。ローカルの疎ファイル対応領域が必要 |

生成を伴う試験は時間がかかる。結果は `build/nuc/` 内の試行ごとのディレクトリかテスト出力に残る。検証済みのログと条件は [起動と推論](../experiments/2026-12-26-nuc-uefi-vm.md)、[全層のgate](../experiments/2026-12-26-nuc-uefi-split.md)、[機器診断](../experiments/2026-12-26-nuc-uefi-probe.md)、[1 TBの仮想NVMe](../experiments/2026-12-26-nuc-uefi-nvme.md)、[2領域の照合](../experiments/2026-12-26-nuc-uefi-banks.md) を参照。

1 TBは仮想容量で、起動領域だけを利用した。FAT16ではMac側で回答まで受信した。GPTとFAT32では診断と推論の開始を確認した時点で負荷を下げるため停止した。3問×3起動の比較も途中で停止し、主試験の完了分は7回答。全9回答の確認は済んでいない。
