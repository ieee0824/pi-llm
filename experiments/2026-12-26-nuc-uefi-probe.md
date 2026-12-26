# 画面とモデルがないx64 UEFIからMacへ構成を返せるか

2026-12-26 JST、Codex。08:39 仮説を記載。[VMの起動実験](2026-12-26-nuc-uefi-vm.md)の運用面を追加検証する。

## 1. 仮説

- 観察。初期の診断はUEFIコンソールを必要とし、LANの疎通確認はモデル検証後にしか行えなかった。モデルファイルや画面が用意できないと、実機での切り分けが難しい。
- 予測。UEFIが公開する読み取り専用の構成情報を集め、初期化した仮想NICからMacに送れば、OS・モデル・表示を用意せず、CPUとRAMの概況、ストレージ・NIC・表示コントローラの有無を調べられる。モデル欠損で送信に失敗する、仮想ハードウェアの差が識別できない、受信した情報が欠落する場合は反例。
- UEFIの公開情報から実チャネルの選択関数は推定しない。表示コントローラが存在しても演算用APIが提供されるとは限らない。

## 2. 先行研究の調査

2026-12-26 08:39 JST。UEFIのPCI仕様、SMBIOSの定義とEDK II・QEMUのソースを確認。検索語は「EFI_PCI_ROOT_BRIDGE_IO_PROTOCOL.Pci.Read」「SMBIOS Type17 7FFFh」「EFI_SMBIOS_GET_NEXT」「dimm_cnt」。物理的な実装の同定は対象外。

| 著者・年・原典リンク | 実験条件と該当箇所 | 分かったこと・反証 | 今回との違い |
|---|---|---|---|
| [UEFI 2.11 §14](https://uefi.org/specs/UEFI/2.11/14_Protocols_PCI_Bus_Support.html)、[uefi-rs 0.37](https://docs.rs/uefi/0.37.0/uefi/proto/pci/root_bridge/struct.PciRootBridgeIo.html) | ルートブリッジのPCI構成読取り | クラスや識別子は判定可能。デバイスドライバの動作や演算の可否は判定不能 | 構成ヘッダだけを読む。BARの再設定、MMIO、GPUコマンドは使わない |
| [DMTF DSP0134 3.8.0 §7.18・7.21](https://www.dmtf.org/sites/default/files/standards/documents/DSP0134_3.8.0.pdf#page=99)、[EDK II Smbios.h](https://github.com/tianocore/edk2/blob/master/MdePkg/Include/Protocol/Smbios.h#L164-L201) | 17のSize、Extended Size、20のInterleaveとGetNext | 容量が0x7fffなら拡張フィールドを読む。情報が不明、レコード自体がない場合もある | 容量・個数・インターリーブ情報の有無のみ利用。製造番号、資産タグを取得しない |
| [QEMU hw/smbios/smbios.c](https://github.com/qemu/qemu/blob/master/hw/smbios/smbios.c#L1066-L1086) | ゲストのメモリ総量と機種定義によるType17の合成 | VMの論理メモリデバイス数は任意。MacやNUCの物理構成を反映しない | 数は仮定せず容量合計だけを照合 |

仮説の変更なし。

## 3. 実験

### 実行前の計画

08:40 JST。Q35、同じEDK II、4 vCPU、VirtIO、モデルなし、表示ウィンドウなし。Macとの通信はループバック制限のTCPとする。

1. 小さい構成は1,536 MiB・仮想USB・グラフィックなし。大きい構成は65,536 MiB・仮想NVMe・表示用PCIデバイス1つ。前者は実装の確認にも使う。後者は独立に起動する。入力データや学習は使わない。
2. 各条件1台、制限90秒。CPU対応命令の概況、メモリ量、NIC・表示デバイス・NVMeの有無がMacの受信情報に入り、構成との差がなく、モデルを要求せずにPINGと終了確認が通れば成功。2/2で支持、欠落・誤りは反例。ファームウェア未提供の情報は保留。副指標はGOP件数・SMBIOS 17と20の件数。仮想USBではNVMeなし、USBコントローラありを確かめる。
3. QEMUが合成するデバイスの識別子を実機の予測値には使わない。計算用途のGPUドライバや実際のDIMM選択は検査しない。結果を見ての条件追加は探索として分ける。

### 実行記録

08:40 計画確定。08:42 小構成のコンソールからPCIとSMBIOSを確認。08:43 [シリアル単独](2026-12-26-nuc-uefi-probe/serial.txt)でも診断でき、NICなしではSNP=0。08:43 [計画した2起動](2026-12-26-nuc-uefi-probe/lan.txt)を実行。初版EFIのSHA-256は `77c23b632ec650289db39b31e80be269be54081bb725656cd3754a6fc2b494f4`。09時前、配布用ディレクトリで再試験。

08:56 探索追加。前の2条件は表示ウィンドウなしだが、ゲストの動作確認に仮想シリアルがつながっていた。今度は `-nodefaults -serial none -display none -vga none -monitor none` でシリアルも仮想画面も外し、別プロセスの `pillm nuc listen` と仮想LANだけで動かす。最終版の診断用と推論用の仮想USBで各1回。1,536 MiB、4 vCPU。診断はGOP=0、serial=0、メモリ量、USB、Ethernetの情報とPING・終了応答を確認。推論は既知の「1+1は？ 数字だけで答えて。」を最大4予測、開発用のシリアル版とID・出力・終了条件を比較。制限は診断90秒、推論20分。コンソール出力を観測できないため、EFIプログラムからの最終戻り値は判定しない。

| 条件 | 試行 | 主指標（実数と率） | 副指標 | ログ・失敗例 |
|---|---|---|---|---|
| USB・1,536 MiB・表示なし | 1 | 1/1 (100%) | 1.84 秒。通常メモリ1,483 MiB、GOP 0、USB 1b36:000d、NVMeなし | [LAN](2026-12-26-nuc-uefi-probe/lan.txt) |
| NVMe・65,536 MiB・仮想表示あり | 1 | 1/1 (100%) | 1.75 秒。通常メモリ65,479 MiB、GOP 2、NVMe 1b36:0010、表示1af4:1050 | [LAN](2026-12-26-nuc-uefi-probe/lan.txt) |
| 探索・USB・画面もUARTもなし・診断 | 1 | 1/1 (100%) | 2.59 秒。serial=0、gop=0、モデルなし | [Mac CLI](2026-12-26-nuc-uefi-probe/headless.txt) |
| 探索・USB・画面もUARTもなし・推論 | 1 | 1/1 (100%) | 303.14 秒。出力は `2`、ID 17 と EOS 151645、上位2 IDとスコアのビット列まで一致 | [Mac CLI](2026-12-26-nuc-uefi-probe/headless.txt) |

計画した2起動は双方ともSSE2あり、AVX2のハードウェアフラグあり、XCR0の使用は確認できず、4論理プロセッサ有効。仮想NICのPCI IDは1af4:1000、SNPハンドル3件、TCP4のサービスバインディング1件。SMBIOS Type17は各1件で、合計は1,572,864 KiBと67,108,864 KiB。Type20はどちらも0件。メモリマップ中の通常メモリの合計は、ファームウェアの使用・予約分を含む搭載量と異なる。GOPやSNPのハンドル数をハードウェアの台数としては扱えない。

最終版でも[回帰テスト](2026-12-26-nuc-uefi-vm/release-tests.txt)で上記の小・大両構成を確認した。別プロセスでの2起動は08:57〜09:03 JST。MacでBYEを受けた後に仮想マシンを停止した。既知の質問の再利用であり、新しい質問への精度は判定していない。

## 4. まとめ

- 計画した2条件で2/2成功し、仮説を支持する。各条件1回で、反復ごとの時間差は評価できない。仮想シリアルもない条件でも診断と推論が完了した。
- 表示コントローラの有無を識別できた。GPUへの命令投入や、64 GiB環境で2枚のメモリの物理配線を調べる機能はない。SNPがない環境ではこのLAN経路を使えない。
- [実行手順と重み](../nuc/README.md) の `make nuc-test` と `make nuc-headless`、[機器情報の取得](../nuc/src/inventory.rs)、[別プロセスの受信試験](../cmd/pillm/nuc_headless_test.go)を参照。
- 次の問いは、異なるNICのSNPと大容量の仮想SSDでも同じ起動用ファイルで通信できるか。[1 TBのNVMe試験](2026-12-26-nuc-uefi-nvme.md)で扱う。
