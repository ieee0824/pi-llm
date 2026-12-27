# Intel NUC向け x64 UEFI で Qwen を動かす

Macから質問を送り、ゲストが [Qwen2.5-Coder-0.5B-Instruct の4ビット版](../ja/sarashina/QWEN.md)で回答する。UEFIアプリは起動ボリュームからモデルを読み、トークン化、24層の計算、語彙全体からのgreedy選択、出力のバイト列への変換を行う。OSは起動しない。Boot Servicesは維持し、終了時にはファームウェアに制御を返す。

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

- `make nuc-efi` は `build/nuc/guest/EFI/BOOT/BOOTX64.EFI` を作る。標準のRust UEFIターゲットからSSE2を使える設定を生成し、core・allocも同じ設定でビルドする。AVX2やAVX-512は使わない。
- `make nuc-kit` はEFI・Mac側CLIと、診断用・推論用の2つのフォルダを作る。起動ファイルだけが必要なら `make nuc-efi cli` でもよい。
- モデルは `build/qwen/boot/model.sfm`。QW41 C、309,012,032バイト、CRC32 `be34a60c`。EFIに対応する語彙・RoPE・期待するサイズとCRC32を組み込む。異なるモデルへの単純な差し替えには対応しない。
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

実機用の2つのフォルダは `build/nuc/kit/` にある。ファームウェアにx64 UEFIアプリの実行と有線NICのSNPが必要。EFIは未署名なので、署名を必須とする環境では起動できない。実機の設定は変更していない。

| フォルダ | 含まれるもの | 用途 |
|---|---|---|
| `info/` | `EFI/BOOT/BOOTX64.EFI` と `nuc.cfg` | モデル不要。CPU、メモリ、SNP、GOP、PCI、SMBIOSを受信 |
| `qwen/` | 上記と `model.sfm` | モデルを検査して推論 |

1. MacとNUCを信頼できる隔離した有線LANで接続する。既定例ではMac側が `10.0.2.100/24`、NUCが `10.0.2.15/24`。VMを動かすだけならMacのIP設定は変えなくてよい。実機の通信に認証・暗号化はない。共有ネットワークには公開しない。
2. 最初は `info/` の**中身**を、使ってよいFAT32のUEFI起動用USBのルートに置く。Macで `./build/pillm nuc listen --addr 10.0.2.100:24041 --info --trace` を先に起動し、NUC11PAHi3では電源投入時に[F10で起動メニュー](https://dlcdnets.asus.com/pub/ASUS/NUC/NUC_11_Performance_Kit/NUC_11_Performance_Kit_NUC11PA_TechProdSpec.pdf?model=NUC11PAHI7#page=40)を開いてUSBを選ぶ。Macに `DONE info` と `BYE` が出れば診断は完了。診断用のEFIは自動で終了するので、NUCが起動メニューに戻っても正常。
3. 診断が届いたら、次回は `qwen/` の中身を使う。Macで `./build/pillm nuc listen --addr 10.0.2.100:24041 --length 8` を起動し、その後にNUCを起動する。質問を1つだけ渡すこともできる。`/quit` で接続とEFIアプリが終了する。
4. 宛先を変える場合は、USB上に置いた `nuc.cfg` の1行を変更する。`make nuc-kit` の再実行はビルド先の例を作り直す。構文は `[info ]tcp <NUCのIPv4> <MacのIPv4> <ポート>`。同じ /24 内の別のホストアドレスを使う。待ち受け開始前にNUCを起動すると、接続に失敗する場合がある。

通信が来ないときはモニターなどのコンソールを使い、`nuc.cfg` を置かずEFIだけで起動すれば診断を表示できる。`snp=0` の場合、ファームウェアから利用できるネットワークプロトコルが見つかっていない。PCIでNICが見えていてもSNPが利用できるとは限らない。`model length`、`model header`、`model crc32` は別々の検査で、いずれも推論開始前に失敗する。CRCは転送ミスの検出用。

## メモリ2枚と内蔵GPUについて分かった範囲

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
