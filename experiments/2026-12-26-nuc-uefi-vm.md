# NUC11PAHi3向け x64 UEFI・仮想機でのメモリ配置と Qwen 推論

2026-12-26 JST、Codex。親版 `1a87e72`。08:01 仮説を記載。既存の [Qwen 移植](2026-12-24-qwen-coder-zero.md) と [FFN](2026-12-25-qwen-ffn-redesign.md) を参照。

## 1. 仮説

- 観察。Pi Zero 用の QW41 は 309,012,032 B。Mac に重み・語彙・参照実装があり、Pi と Mac の両方で生成済み。NUC は手元にない。想定する実機は Core i3-1115G4、DDR4 2枚で64 GB、1 TB SSD。ファームウェアの有効な設定は不明。
- H1。x64 UEFI Boot Services を維持し、同じモデル・語彙・計算順を使えば、Mac 上の QEMU でもファイルから読み出してトークン化、24層の計算、出力の復号まで完結し、参照版と greedy の生成 ID が一致すると予測する。起動不能・不一致は反例。浮動小数点の丸め差、スタックの不足、Pi 固有のアドレスや ABI の混入も疑う。
- H2。ホストからの対話をバイト列の要求・応答に限定すれば、仮想有線 LAN 経由でも質問が同じなら結果は同じで、接続・再質問が可能と予測する。ファームウェアのプロトコル不足、待ち時間や分割受信による欠落・重複は反例。
- H3。物理アドレスのどのビットで2チャネルを選ぶかを仮定すれば、連続領域の単純な前半・後半分割よりも、キャッシュライン単位の割り当てで各担当の狙った側の割合が高くなり、同じ重み・同じ数値結果を維持できると予測する。割り当て衝突、復元や演算の不一致、割合が改善しない場合は反例。想定と異なる規則で再集計した場合にも分離できるかは別に見る。
- VM のゲスト物理アドレス・仮想 NIC・模擬チャネルを実機の DIMM・I225-V・GPU と区別する。CPU と GPU の並行実行で実効帯域や速度が上がるか、実機のチャネル関数が何かはここでは判定しない。

## 2. 先行研究の調査

2026-12-26 08:01〜08:03 JST。前の設計調査に加え、原論文・仕様書・著者のリポジトリを検索。「memory channel partitioning underutilization」「QEMU TCG icount」「OVMF network stack」「UEFI SNP」「x86_64-unknown-uefi」「UEFI LLM Qwen」。市販 NUC のファームウェアと DRAM 配線の実測は含まない。

| 著者・年・原典リンク | 実験条件と該当箇所 | 分かったこと・反証 | 今回との違い |
|---|---|---|---|
| Muralidhara ほか (MICRO 2011) [原論文](https://users.ece.cmu.edu/~omutlu/pub/memory-channel-partitioning-micro11.pdf) | メモリ要求の多さや行バッファ局所性が異なる複数アプリのチャネル分割、§1・§4 | 干渉の改善例がある一方、均等に専有すると帯域・容量が遊び並列性も下がり得る | 単一モデルの重み配置の検証。性能の改善は前提にしない |
| Intel (2023) [Tiger Lake, pp.91–93](https://cdrdv2-public.intel.com/631121/631121_TGL%20Datasheet%20Volume1of2%20rev012_PUBLIC.pdf#page=93)、[FSP ヘッダー](https://github.com/intel/FSP/blob/master/TigerLakeFspBinPkg/Client/Include/FspmUpd.h#L2254-L2269) | DDR4 対称構成の交互配置、ChHashEnable、ChHashInterleaveBit、ChHashMask | 説明図の64 B交互と異なる単位や XOR も設定可能 | 実機のレジスタ値は不明。仮の規則を2種類使い、両方が同じ結果になると決めつけない |
| UEFI Forum [Boot Services §7](https://uefi.org/specs/UEFI/2.11/07_Services_Boot_Services.html)、[SNP §24](https://uefi.org/specs/UEFI/2.11/24_Network_Protocols_SNP_PXE_BIS.html)、[PI MP Services](https://uefi.org/specs/PI/1.8/V2_DXE_Boot_Services_Protocols.html) | アドレス指定の4 KiB確保、起動監視、Ethernet フレーム、補助プロセッサ | ページ取得だけではチャネルを選べない。APにファームウェア処理を任せられない | メモリを自分で確保し、BSPでI/O。ファームウェアを終了しない |
| [TianoCore OVMF](https://github.com/tianocore/edk2/blob/master/OvmfPkg/README)、[QEMU network](https://www.qemu.org/docs/master/system/devices/net.html)、[TCG](https://www.qemu.org/docs/master/devel/tcg-icount.html) | pflash、VirtioNetDxe、ユーザーネットワーク | ファームウェアのビルドで提供機能が違う。TCGはサイクル精度のモデルではない | 実際に列挙し、Mac上で外部から接続できない経路を使う |
| [BootAI](https://github.com/dcherrera/bootai)、[NightRun](https://github.com/hardrave/NIGHTRUN)、[Rust UEFI](https://doc.rust-lang.org/rustc/platform-support/unknown-uefi.html) | Qwen Q8、RustのUEFI常駐とQEMU/KVM、x64の既定FP無効 | OSなしでの推論例。KVM/AVX2の速度はApple Silicon上のTCGと比較できない | QW41 Cをそのまま使い、浮動小数点と語彙を含めて独立のGo版と比較 |
| Intel [Tiger Lake GPU Vol.3](https://cdrdv2-public.intel.com/703052/intel-gfx-prm-osrc-tgl-vol-03-gpu-overview.pdf#page=5)、[Vol.8](https://cdrdv2-public.intel.com/703062/intel-gfx-prm-osrc-tgl-vol-08-command-stream-programming.pdf#page=6) | EU、コンテキスト、コマンド投入 | GOPによる画面出力は演算装置の代用にならない | 2担当のCPU計算で配置だけを検証。GPUの動作とは呼ばない |

仮説の変更なし。ファームウェアの TCP4 がなくても、[UEFI の SNP](https://docs.rs/uefi/latest/uefi/proto/network/snp/) と [smoltcp](https://github.com/smoltcp-rs/smoltcp) の組み合わせを候補とする。Piで既に動く重みをUEFIで同じく読めるか、仮の割り当てが実際の物理アドレスの違いをまたいで成立するかを検証する。

## 3. 実験

### 実行前の計画

08:03 JST 確定。Apple Silicon Mac、QEMU 11.1.2 x86_64 TCG、EDK II/OVMF、Rust、Go。VM専用の作業ディレクトリは `build/nuc`、提出用の小さいログと入力は `experiments/2026-12-26-nuc-uefi-vm/`。ホストの実ディスクやUSB機器を渡さない。

1. 読み取り専用の仮想ディスクから `EFI/BOOT/BOOTX64.EFI` を起動する。開発中はVMのシリアル、最終的に仮想有線LANを使う。NICなし・モデルなし・破損・入力異常をそれぞれ1回以上試す。成功扱いの誤応答があれば失敗。入力異常後の再質問を確認する。
2. [Qwen2.5-Coder-0.5B-Instruct](../ja/sarashina/QWEN.md)、`build/qwen/boot/model.sfm`（QW41 C、CRC32 be34a60c）、対応する語彙と RoPE、全24層・全語彙、BF16 KV、greedy、温度・サンプリング・先読みなし。比較は Mac の `qwenpack -variant ref`（全展開・独立のGo実装）。学習・再量子化なし。開発は既知の「1+1は？ 数字だけで答えて。」を使用。シリアルとTCPの両方から1回以上。最終評価の単位は新規の質問全文。過去のリポジトリに固有の文字列の一致がないことを検索し、開発や修正の判断に使わない。既存の事前学習コーパスとの重複や回答の正しさは検証しない。
3. 最終評価は下記3問を各5予測（EOSで打ち切り）。独立したVM起動を3回、入力順を巡回させ各回同じTCP接続で3問、各問の文脈はリセット。各問の入力ID列、予測ID列（EOS込み）、復号結果、終了条件がすべて一致した質問数 / 9 を主指標とし、9/9で支持、相違は反例、実行不足は保留。副指標はトークン単位の一致数、次点と点数の差、ホスト経過時間の中央値と範囲。速度目標は設定しない。通信ごとの絶対期限を設けタイムアウトは失敗に含める。開発時の失敗・追加した条件は分ける。
4. 配置の検証は先頭層 FFN gate の全4,864行×896列。2担当に同じ行数を与える。比較は前後半への連続割り当てと、各担当用の64 Bをゲスト物理アドレスの規則に従って振り分ける割り当て。規則は `bit6`、または `bit8 XOR bit10 XOR bit11 XOR bit17`（仮定）。相手の規則でも再集計する。各規則で、意図した側に属するコードと倍率のライン数 / 総ライン数が連続割り当てより高く100%、復元誤りゼロ、同一入力・演算順の全行計算結果に差なしなら支持。不一致なら反例。モデルや入力依存の乱数は使わない。4 GiB未満と4 GiB以上で各1回以上、反復は最終VMの3回も使い全数を記録する。未提供の資源は保留。

最終評価入力は [holdout.json](2026-12-26-nuc-uefi-vm/holdout.json) に固定。

### 実行記録

08:03 JST 計画確定。以下の開発ログの時刻もJST。

- 08:04〜08:06。Piと同じ `nightly-2026-02-12` と rust-src を使用。標準ターゲットの soft-float 属性を除きSSE2を指定したx64 UEFIターゲットで core/alloc からビルド。初回は依存の取得・展開にサンドボックス制限。許可されたコマンドで取得後、panic handler不足・Result型の指定漏れを修正。ホストのターゲットを上書きしていない。
- 08:06〜08:08。EDK II と読み取り専用の仮想NVMe、Q35、TCG、2 vCPU。VirtIO NICのみ指定ではSNP/TCP4サービスバインディングは0/0。起動順2番にE1000を含めると3/1、VirtIOも同じ。逆にE1000でも順位指定なしで0/0。VirtIOのROMを無効にしても起動順に含めれば3/1（5 GiB VM）。ハンドル件数を物理NIC数とはみなさない。初期のホスト側終了監視に使ったalarmはQEMUで効かず、2台をUEFIメニューで終了。以後は親プロセスが子VMを期限付きで管理する。
- 08:10〜。起動イメージに語彙とRoPEを含めて、SFMを別ファイルに置いた。初回のシリアル開発版は約3秒でモデル検査を通過。08:13、SNPとsmoltcp、VirtIO、SLIRP restrict、Macのループバックだけを介してPING/PONGとQUIT/BYE成功。ホストの待ち受けは通常のサンドボックスでは不可、許可された試験で確認。
- 08:14 追加の実装条件。PIの[MP Services](https://uefi.org/specs/PI/1.8/V2_DXE_Boot_Services_Protocols.html)はReadyToBoot後に非同期起動を制限する。そこで、配置の条件は変えずに、2つ以上の補助vCPUが使えるときは同期型StartupAllAPsを使い2担当に計算を振り分ける。補助vCPU不足なら同じ2担当を順番に計算する。速度を比較しない。gateの入力は第i成分（0起算）を `((37*i)%251-125)/128` とする。
- 08:14〜08:21。開発用の既知の入力は40 ID。[シリアル](2026-12-26-nuc-uefi-vm/development-serial.txt)（1,536 MiB）と[TCP](2026-12-26-nuc-uefi-vm/development-tcp.txt)（5,120 MiB）はともに2 vCPU、仮想NVMe。起動からDONEまでそれぞれ243.02秒、255.78秒。開発中に同時実行したため速度比較には使わない。出力は両者とも ID 17、151645、次点 16、10。シリアル/TCP 間のスコアは4個ともビット一致。[Mac](2026-12-26-nuc-uefi-vm/development-mac.jsonl)と比べると上位IDと次点IDは一致、点数の絶対差は最大0.008177。MacはSGEMM・標準数学関数、VMは既存の近似関数とf64の積和。差の起源は分離していない。開発用シリアルではBYEで停止し、TCPはPASSまで確認。
- 08:15〜08:21。4 vCPUで仮想USBと仮想NVMeから起動。1,536 MiBの仮想USBでは高位領域がなく、SKIPを確認。5,120 MiBと65,536 MiBで最初に見つけた4 GiB以上の領域はいずれも `0x13fd67000` だった。ファームウェアのメモリマップが分割されているため、探索的に確保できる最も高い領域を選び直し64 GiBで `0x107fd67000` を確認。PCIの予約領域等がありRAM容量と最上位アドレスは一致しない。ゲストのアドレス範囲を検証しただけで、全容量は読み書きしていない。
- 08:21〜08:25。MacのCLIを追加。シリアルの終了時に専有ポートを先に解放すると、OVMFの端末再初期化が発生し、BYEの後にPASSがなく13,524 Bのメニュー表示を読んだ。ポートの解放前に同じポートへ完了を送るように変更し再試験で解消。仮想LANもPASS。ロガーには端末制御文字を直接出さない。
- 08:26。[起動と異常系の試験](2026-12-26-nuc-uefi-vm/boot-tests.txt) は9/9。Macの独立したファイル位置・列順の読み出しによるCRC32はgate本体 `cd75fa56`、出力の4,864個のf32のLE表現 `997f2449`。ゲスト内では別途、全バイトの読み戻しと全行のビット単位の比較を行った。モデル破損は試験用コピーだけを変更。誤った入力8件の後に2回のPINGを3断片として書き、PONGを2件受信。TCPセグメント数は制御していない。
- 08:28 評価条件の細部を固定。確認はQ35、TCG、`-cpu max`、4 vCPU、65,536 MiB、仮想NVMe、画面・GPUなし、VirtIO、初期化済み変数の使い回しなし。ゲストは `audit tcp 10.0.2.15 10.0.2.100 24041`、起動ごとに新たなMac側ループバックポート。3起動を直列にし、1起動45分・全体145分で打ち切る。所要時間はMacの単調時計、各要求を書き始める直前からDONEの検証・出力復号が終わるまで。入力を含み、起動と事前の配置検証を除く。ログ内の時刻は起動準備からの経過秒。ゲストの推論はBSPの1スレッド、APは配置検証で使う。語彙は有効トークン151,665個。シリアルとLANのCLIで既知の質問を再確認してから新規3問を使用する。

- 08:25〜08:32 開発用CLIでの再確認。[USB起動・シリアル](2026-12-26-nuc-uefi-vm/usb-serial.txt)は1,536 MiB、4 vCPU、起動から終了まで252.761秒。[64 GiBで異常な8入力に続けて正常な推論](2026-12-26-nuc-uefi-vm/recovery-tcp.txt)も成功。[比較結果](2026-12-26-nuc-uefi-vm/recovery-compare.jsonl)は生成IDと次点IDが各2/2、処理250.315秒、入力と復号も一致。
- 08:32 確認試験を開始。EFIのSHA-256は `8eb07f6f0076e823b647874346cdaa1ec1d274c7247042fc1931f27a9ed87d11`。以後の追加試験は別の出力先にビルドしている。主試験の3台同士は逐次実行。ほかの開発・検証用VMとは並行している時間があり、経過時間は参考値。
- 08:54 探索・回帰確認の計画。追加した[全層検証](2026-12-26-nuc-uefi-split.md)、[診断](2026-12-26-nuc-uefi-probe.md)、[2領域試験](2026-12-26-nuc-uefi-banks.md)を含む最終版でも主試験用の3問を再利用する。診断・検証用分岐を使わない通常の推論と、独立のGo版の比較を同じ3起動でやり直す。最初の3起動の結果は書き換えず、独立データを増やしたことにはしない。最終版のSHA-256は `dff314206fc92f9bf7a81e7f874108fe376688bc8bc3d774dbd954b8ba054f97`。重みは両版とも `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`。

09:16 JST。ホストの負荷を下げるため同時に動いていた検証を停止した。主試験は3起動目の途中、回帰試験は2起動目の途中で停止を開始した。後者はエラー後に次の起動を試すため、3起動目も停止した。終了ログのSIGTERM、EOF、FAILはその記録。対応する比較が完了していない質問を一致数にも予測数にも加えていない。

| 条件 | 完了した回答 / 計画 | 入力・予測・復号・終了条件の一致 | 予測IDと次点IDの一致 | 経過秒の中央値と範囲 |
|---|---:|---:|---:|---|
| [主試験](2026-12-26-nuc-uefi-vm/primary/test.txt) | 7/9 | [7/7](2026-12-26-nuc-uefi-vm/primary/compare.jsonl) | 両方29/29 | 329.708（290.810〜370.006） |
| [最終版で同じ質問を再利用](2026-12-26-nuc-uefi-vm/release/test.txt) | 3/9 | [3/3](2026-12-26-nuc-uefi-vm/release/compare.jsonl) | 両方12/12 | 324.925（287.905〜352.370） |

両試験ともGo参照版との最大絶対差は首位0.010651未満、次点0.009372未満。スコアは完全一致しない。[3問](2026-12-26-nuc-uefi-vm/holdout.json)と[参照出力](2026-12-26-nuc-uefi-vm/primary/mac.jsonl)の対応は次のとおり。

| 問題 | 出力 | 主試験の完了数 | 終了 |
|---|---|---:|---|
| Pythonのcube関数の冒頭 | `Certainly! Here's a` | 2 | 上限5 |
| コップが6個、2個使用 | `2` | 2 | EOS込み2 |
| 文字列の復唱 | `sensor_key_81` | 3 | 上限5 |

コップの問題を引き算として読むと正解は4。参照版とゲストの両方が誤答した。冒頭のコードも上限内に完成していない。検査したのは移植前後での計算と入出力の一致で、質問への正答率は測っていない。

配置の検証は各起動の推論前に完了した。主試験の[起動1](2026-12-26-nuc-uefi-vm/primary/run-1.log)、[起動2](2026-12-26-nuc-uefi-vm/primary/run-2.log)、[起動3](2026-12-26-nuc-uefi-vm/primary/run-3.log)は全て低位と高位で3通りを検査。低位は `0x7de02000` か `0x7de01000`、高位は `0x107fd67000`。3起動×2領域のいずれも連続配置は21,280/42,560、規則どおりに配置・集計すると42,560/42,560、別規則で集計すると21,280/42,560。毎条件4,864行でビット差なし。最終版の3起動でも同じ6件ずつを確認した。

## 4. まとめ

- H1とH2は規定の9回答に達しなかったため判定保留。完了した部分では複数回の起動と同一TCP接続への再質問、ゲスト内での推論、復号まで確認できた。未完了分の一致は推測しない。
- H3は仮定した二つのアドレス規則の範囲で支持。規則を取り違えると50%になる。実機のDIMM割り当て、帯域、GPUの計算能力や実効速度は確認していない。
- [最終版の単体・起動・異常系ログ](2026-12-26-nuc-uefi-vm/release-tests.txt)、[ビルドと実行](../nuc/README.md)、[比較処理](../cmd/pillm/nuc_confirm_test.go)、[1 TB仮想NVMe](2026-12-26-nuc-uefi-nvme.md)を参照。再現時は重い試験を並行させず、1件ずつ実行する。検証に使ったゲストを全て停止して記録を終了した。
- 次の問いは実機UEFIが有線NICのSNPを公開し、モデルなしの診断結果をMacに返せるか。
