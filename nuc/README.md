# Intel NUC向け x64 UEFI で Qwen を動かす

Macから質問を送り、ゲストが [Qwen2.5-Coder-0.5B-Instruct の4ビット版](../ja/sarashina/QWEN.md)で回答する。UEFIアプリは起動ボリュームか直結LANからモデルを読み、トークン化、24層の計算、語彙全体からのgreedy選択、出力のバイト列への変換を行う。OSは起動しない。Boot Servicesは維持し、終了時にはファームウェアに制御を返す。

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

質問を省略すると1行ごとに独立した文脈で推論する。`/quit` で終了。複数行のソースコードは1つの引数として渡す。入力はNFC後に最大16,384バイト、テンプレートと生成上限をあわせて4,096トークンまで。`--length` はEOSを含む予測数の上限で既定は5。ゲストの入力待ちは15分、CLIの絶対期限は既定60分。長くする例は `--timeout 2h`。`--trace` は入力IDや生成内容も表示する。

### 初回の準備とビルド

Go 1.25以降、Apple Command Line Tools、Rustの指定版とrust-src、QEMUのx86_64システムエミュレータ、EDK IIのx64ファームウェアを用意する。モデル変換と比較では既存のMac用 `qwenpack` とAccelerateを使う。既存のモデルがあれば `make qwen-fetch` は省ける。

```sh
rustup toolchain install nightly-2026-02-12 --profile minimal --component rust-src
make qwen-fetch
make nuc-kit
```

- `make nuc-efi` は `build/nuc/guest/EFI/BOOT/BOOTX64.EFI` を作る。標準のRust UEFIターゲットからSSE2を使える設定を生成し、core・allocも同じ設定でビルドする。AVX2は下記の2方式を選んだときに補助CPUでだけ使う。AVX-512は使わない。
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
- EFIの起動直後は `scalar`。Macの `--model` で転送すると、`--kernel` を省いた場合は `tile` を選ぶ。接続中の `/load` と `/swap` は現在の計算方法を維持する。`/info` で機器情報を確認できる。
- 改行を含む質問やスラッシュで始まる質問はJSON文字列で渡せる。例は `/ask "def square(n):\n    return"`。
- 実機では `/detach`、標準入力の終了、単発質問の完了時にモデルを保持して切断する。切断検知後は約30分間、同じMacへの再接続を試す。上の起動コマンドから `--model パス` を外すと再送せずに続行できる。途中切断で未完の転送は破棄する。`/quit` でEFIを終了する。VMではCLI終了時にVMも終了する。
- 接続中の無操作は約15分で切断となり、そこから再接続の待機に入る。待機時間が過ぎてEFIが終了したら、挿したままのUSBを再びF10から選び、`--model` を付けて転送する。
- 対象は同じ語彙・形状・配置のQW41とQW4Bのみ。`pack` は32重みごとの符号付き倍率をFP32からBF16に最近接偶数丸めし、4ビットの符号とFP32ベクトルは保持する。非可逆であり回答が変わり得る。GGUFや他のモデルの読込には対応しない。既存の出力ファイルは上書きしない。
- LANモードでは `CAPS` → `RAM 1` の後、`LOAD バイト数 CRC32` に対する `SEND` を待つ。4 MiB単位で生データを送り、端数も含めて `RECEIVED 累積バイト数` を確認する。1区間の期限は60秒。受信側でCRC32、64バイトの固定ヘッダ、倍率とベクトルの有限性を検査し、`LOADED` で受理を通知する。最終応答が届かず切れた場合は再接続後に `/status` で確認する。

実機なしで転送だけ試す例は `./build/pillm nuc sim --memory 2048 --ram --model build/qwen/boot/model.sfm --ping`。[実験記録と測定条件](../experiments/2026-12-27-nuc-lan.md)も参照。

### モデルを再送せずに接続して速度を測る

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --ram --kernel pi-trio-avx2-mp --timing --length 256
```

`--timing` は質問が正常に完了したらMacの標準エラーに計測結果を出す。回答の標準出力は変えない。`first_s` は入力ID受信から最初の予測受信までの秒数、`decode_s` は最初から最後の予測までの秒数。`predictions_per_s` はEOSを含む予測数から1を引いて `decode_s` で割る。1予測で終了した場合は `NA`。モデル転送と入力のトークン化は含まない。端末への表示、ネットワーク、Mac側の負荷も測定に影響する。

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
| `pi-trio-avx2-mp` | AVX2に先読み・同時採点とFFN入力の共用を組み合わせる | NUC11PAHi3の実機で選んだ方式。元形式はQW41 |

Pi由来の方式は、各モデルの初回使用時に元ファイルと同じサイズの作業用コピーを1つ生成し、再利用する。FP32への全展開はしない。先に `/kernel pi` を指定すると準備を質問時間から分けられる。`/stats` は直近の質問について、先読み提案数・採用数・補助CPU起動回数・失敗して単独で再計算した回数を表示する。

名前の末尾が `-mp` の方式で補助CPUを利用できないときは `ERROR mp` を返す。実行中に起動に失敗した場合は、該当の行列からその質問の最後まで単独CPUで計算する。`/stats` の `fallbacks` が0であることを確認してから並列時の速度を比較する。

`--reuse` で直前の質問と先頭IDが一致する範囲のKVを再利用する。前の回答は含めず、同じ質問でも最終位置は再計算する。モデルや計算方法の切り替え、切断で再利用対象を消す。既定では毎回すべて再計算する。[SSE2版の連続作業の測定](../experiments/2026-12-27-nuc-prefix-tasks.md)では初回の待ち時間が短くなったが、例示した答えを繰り返す誤答が多かった。

```sh
./build/pillm nuc listen --addr 10.0.2.100:24041 --model build/qwen/boot/model.sfm \
  --kernel pi-trio-avx2-mp --reuse --timing --length 256
```

### AVX2を実際に使ったか確認する

起動時の `avx2_hw=1` はCPUの機能を示す。`xcr0=0x0` は起動CPUでOSXSAVEが有効でなく、XGETBVを実行していない場合にも表示される。AVX2指定時は補助CPUがそれぞれ実行条件を検査し、必要な場合だけCR4とXCR0を一時変更する。計算後はYMM上位・MXCSR・XCR0・CR4の復元を検査する。OSやBIOSの設定は書き換えない。条件を満たさない補助CPUはSSE2を使う。復元の不一致は `ERROR vector state` となる。

質問後に `/stats` と `/avx` を実行する。実機で「1+1は？ 数字だけで答えて。」を送った際の表示例。

```text
NUC proposed=0 accepted=0 dispatches=482 fallbacks=0
NUC AVX2 entered=1446 changed=1446 restored=1446 skipped=0 rows=1520384
```

`dispatches` は行列を分配した回数。補助論理CPUが3個なら、正常時は `entered` と `restored` がそれぞれその3倍。`changed` は一時変更を要した回数で、既に有効なら0になり得る。`rows` はAVX2で処理した行列の行数で、複数位置を同時処理した場合も行ごとに1回数える。`fallbacks` と `skipped` が0で、`entered = restored > 0` と `rows > 0` を確認する。SSE2専用の方式では `/avx` の5項目はすべて0。

[実機の比較](../experiments/2026-12-27-nuc-avx2.md)ではQW41の12問で `pi-trio-wide-mp` が49.14予測/秒、`pi-trio-avx2-mp` が56.69予測/秒。最初の予測までの中央値は0.534秒から0.326秒になった。全2,783予測の上位2候補のIDと点数が一致した。ラズパイとの比較条件、質問ごとの速度、圧縮による出力差は実験記録を参照。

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
