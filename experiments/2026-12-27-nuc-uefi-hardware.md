# Intel NUC11PAHi3実機のUSB起動と有線LANによる診断

2026-12-27 JST、Codexと実機担当者。14:02に仮説を記録。[VMの診断](2026-12-26-nuc-uefi-probe.md)と[仮想NVMeとe1000](2026-12-26-nuc-uefi-nvme.md)の続き。

## 1. 仮説

- 観察。仮想機では表示とUARTを外しても、UEFIがSNPを提供する場合はMacで機器情報を受け取れた。実機は購入記録上NUC11PAHi3、メモリ2枚で合計64 GB、SSD 1 TB。ファームウェアの設定と内蔵有線NICの起動前の状態は未確認。
- 仮説。実機で同じx64 EFIをFAT32のUSBから一時起動でき、内蔵NICのSNPが使用可能なら、直結したMacへモデル不要で構成情報を返せる。両端のIP設定とリンクが正しく、SNPを初期化できても、応答が欠落すれば反例となる。
- EFIの起動制限、物理リンク未確立、SNPなし、受信前の切断を分ける。DIMMや表示デバイスの列挙だけでチャネル割り当てやGPU計算の可否は決めない。

## 2. 先行研究の調査

14:02〜14:05 JST。「NUC11PA F10」「UEFI removable media」「EFI_SIMPLE_NETWORK_PROTOCOL Initialize」で仕様書を調べ、アプリの実装と前日のログを照合した。対象は起動と接続の可否であり、実機の性能を推定しない。

| 著者・年・原典リンク | 実験条件と該当箇所 | 分かったこと・反証 | 今回との違い |
|---|---|---|---|
| [NUC11PA Technical Product Specification §6](https://dlcdnets.asus.com/pub/ASUS/NUC/NUC_11_Performance_Kit/NUC_11_Performance_Kit_NUC11PA_TechProdSpec.pdf?model=NUC11PAHI7#page=40) | POSTのF10メニュー | 一時起動デバイスを選べる | 実機のFast Bootや署名設定は未確認 |
| [UEFI 2.11 §3](https://uefi.org/specs/UEFI/2.11/03_Boot_Manager.html)・[§24](https://uefi.org/specs/UEFI/2.11/24_Network_Protocols_SNP_PXE_BIS.html) | リムーバブルメディアの起動とSNP | SNPはフレームの送受信を提供する。機種ごとの公開は保証されない | [実装](../nuc/src/ethernet.rs)はSNPを初期化し、ARP・TCPはアプリで処理 |
| [仮想USBのログ](2026-12-26-nuc-uefi-probe/headless.txt)・[仮想NVMeのログ](2026-12-26-nuc-uefi-nvme/fat16.txt) | VirtIOとe1000、同じEFI | 後者はTCP4のサービスがなくても成功。SNPがなければこの経路は使えない | 今回は物理NICと直接ケーブル接続 |

仮説の変更なし。Macの受信側から見た応答の順序を基準にする。

## 3. 実験

### 実行前の計画

- 14:05 JSTに固定。対照は前日の仮想USB。実機1台で1回、画面あり。前日の `8f7c3b3` のEFIを使用。現在のHEADは `54c5246`。EFIのSHA-256は `dff314206fc92f9bf7a81e7f874108fe376688bc8bc3d774dbd954b8ba054f97`。
- 診断用USBにはEFIと `info tcp 10.0.2.15 10.0.2.100 24041` のみ。Macは直結用有線LANで `./build/pillm nuc listen --addr 10.0.2.100:24041 --info --trace` を先に起動する。NUCはF10からUSBを一時起動。EFIのTCP接続期限は30秒。失敗後に条件を変えた場合は別に記録。
- 主指標はREADY、PONG、CPU、MEMORY、PROTO、DONE info、BYEまで順に受信した起動数 / 1。副指標はSNP、MP、PCI、SMBIOSの列挙内容。1/1でこの構成について支持し、前提不足は保留とする。反復差は評価しない。学習・推論・評価データなし。ログは `build/nuc/hardware/` に保存し、機器固有識別子を除いて結果を要約する。

### 実行記録

14:04 JST、ユーザーの指示で外付けUSBメモリをMBR・FAT32に初期化し、診断用EFIと設定をコピー。2ファイルとも読み戻して照合。14:05 JSTに安全に取り出した。

14:06 JST、Macの直結用有線インターフェースに `10.0.2.100/24` を一時追加。DHCPの設定は維持した。NUCの宛先への経路がこのインターフェースを使うことを確認し、14:06:31に診断用の待ち受けを開始。起動前の物理リンクは未確立。

| 条件 | 試行 | 主指標（実数と率） | 副指標 | ログ・失敗例 |
|---|---|---|---|---|
| NUCのF10起動メニューからUSB選択 | 1 | 1/1（100%） | 17件の情報、4論理CPU有効、SNPハンドル3件、GOP 1件 | [受信ログ](2026-12-27-nuc-uefi-hardware/info-01.log) |

14:08 JSTにMacのリンクが1000baseT・全二重で確立。14:08:22までにREADY、PONG、17件のINFO、DONE info、BYEを受信し、Mac側CLIはコード0で終了した。ログ内でINFOの次に同じ内容が再掲されるのはトレースと標準出力を合わせているため。実機担当者はUSB選択後に起動メニューへ戻ったことを確認した。[診断コード](../cmd/pillm/nuc.go)は読み取り完了後にQUITを送り、[EFI](../nuc/src/main.rs)はファームウェアに戻る。

受信後に詳細を解釈した。SMBIOSのメモリは32 GiBが2枚。OS起動前の通常メモリは65,040 MiB。Type 20で各デバイスにposition 1・2、両方ともdepth 1が記載されていた。[DMTFのフィールド定義](https://www.dmtf.org/sites/default/files/standards/documents/DSP0119.pdf#page=74)の範囲で、ファームウェアは2枚のインターリーブ構成を報告した。PCIでは表示8086:9a78、有線LAN 8086:15f3、NVMe 144d:a809を検出。SSD容量や速度は読んでいない。

CPUはSSE2、AVX2、AVX-512Fのハードウェアフラグを返した。[計測実装](../nuc/src/inventory.rs)はOSXSAVEが立っていない場合にXGETBVを実行せず0を返す。したがって表示された `xcr0=0x0` から実際のXCR0を断定できない。[Intelの検出手順](https://cdrdv2-public.intel.com/843827/253665-sdm-vol-1-dec-24.pdf#page=359)に照らし、現状態でAVX系が使用可能との判定はしない。

## 4. まとめ

- この実機で仮説を支持。USB一時起動と内蔵有線LANでのMacへの構成報告が1回完了。起動時間や成功率のばらつき、表示を外した状態は未検証。
- 物理アドレスからDIMMを決める規則やGPU計算の可否は判定できない。SNPのハンドル数は物理ポート数を表さない。
- [起動用ファイルと手順](../nuc/README.md)の診断版を使用。次の問いは同じ構成で[モデルを読み込んで応答できるか](2026-12-27-nuc-uefi-qwen.md)。
