# Tiger LakeのGPUコマンドストリーマーにUEFIから固定計算を投入できるか

2026-12-28 JST、Codex。前段の[電源・状態観測](2026-12-28-nuc-igpu-uefi.md)の実機返信待ち。NUCはUEFIのみ。

## 1. 仮説

19:53 JST。ここまでの観察はPCI IDとアーキテクチャ資料に限られ、NUCで計算用に使えるキューやGGTT空きがあるかどうかはまだ分からない。Intel資料でExeclistと論理リングを用いること、キューが空かどうかを示す状態ビットを先に確認している。

仮説。既存の描画・表示に未使用であることを確認できる領域に、自分で割当ててDMA用にマップしたページだけを結び付け、専用の小さいコンテキストを提出すれば、UEFIからGPU上で固定の整数命令を実行できるかもしれない。まず命令を読取るコマンドストリーマーの実行と、シェーダのEUに仕事を投入する段階を分ける。GPUが演算した結果と完了確認、メモリと制御状態の安全な回収が条件。CPUで同じ値を書いた場合、キューの進捗やGPUクロックが観測できただけの場合、既存のマッピングを変更する必要がある場合には合格としない。

対立仮説。ファームウェアが使用中、保護されたDMA、予約済み仮想アドレス、引き渡せない実行コンテキスト、エンジンの初期化条件、または復元できない状態が残るため、既存のUEFIアプリ内で安全に計算できない可能性がある。リセット、IOMMU無効化、BIOS変更、内蔵ストレージの変更は試さない。

## 2. 先行研究の調査

19:50〜19:56 JST。実機の電源試験の準備と並行してIntel PRMと公開ドライバを確認した。仮説記入前に確認していた一般的なキュー仕様は前節に記載。追加の調査は「Render command streamer」「MI_MATH」「context restore inhibit」「GGTT invalidation」「Gen12 register state」。公開ドライバの実例はハードウェアの専有を前提としている。

| 原典 | 該当箇所 | 判断 |
|---|---|---|
| [Intel TGL Vol.8](https://cdrdv2-public.intel.com/703062/intel-gfx-prm-osrc-tgl-vol-08-command-stream-programming.pdf#page=27)、[Vol.2a](https://cdrdv2-public.intel.com/791308/intel-gfx-prm-osrc-tgl-vol02a-commandreference-instructions.pdf#page=1041) | Vol.8 p.23〜29とVol.2aのMI_LOAD_REGISTER_IMM、MI_MATH、MI_STORE_REGISTER_MEM、MI_STORE_DATA_IMM。64bit ALU、ソース2つと累積器の符号化。 | MI_MATHに乗算はない。重みの符号とビットをCPUで命令順に変換し、入力の2倍、加算・減算をCSで行う。EUでのDP4Aとは処理も使うハードも違う。 |
| [Vol.2c 前半](https://cdrdv2-public.intel.com/703046/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-1.pdf#page=918)、[後半](https://cdrdv2-public.intel.com/703047/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-2.pdf#page=1151) | RCSのGPRは0x2600〜267F。Execlist Statusのbit0は次に実行するものもないときに1。キュー設定0x2510以降とLoad 0x2550。リング制御の変更にはコンテキスト復元が必要。 | 直接テールポインタだけを書き換える案は採用しない。予約bit、先行コンテキスト、エンジン初期化と電源管理との関係に注意する。 |
| [Vol.6](https://cdrdv2-public.intel.com/703060/intel-gfx-prm-osrc-tgl-vol06-memory_views-rev2.pdf#page=28)、[Vol.2d](https://cdrdv2-public.intel.com/703050/intel-gfx-prm-osrc-tgl-vol-02-d-command-reference-structures.pdf#page=291) | GGTTのページは4KiB、PTEは8バイト。clientの物理アドレス上限は39bit。コンテキスト先頭もGGTT内に置く。 | 未所有のRAMを物理アドレスで直接参照しない。PCI I/OのCommon Bufferのデバイスアドレスを取得し、一時的に必要な範囲しか使わない。 |
| [Fuchsiaの投入処理](https://github.com/artem/fuchsia-mirror/blob/master/src/graphics/drivers/msd-intel-gen/src/engine_command_streamer.cc#L95-L120)、[Gen12の状態](https://github.com/artem/fuchsia-mirror/blob/master/src/graphics/drivers/msd-intel-gen/src/register_state_helper.h)、[i915の初期状態](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_lrc.c#L455) | Gen12の実例ではリセット、非レガシーモード、HWSPの設定を行ってから新規の論理リングを使う。 | 実装を比較用に参照。UEFIの既存ユーザーがいる状態でのGPUリセットは採用しない。HWSPが解放済みメモリを指し続ける手順も不可。 |

## 3. 実験

### 実行前の計画

19:56 JST。まずホストで命令列自体を検査する。実機の動作条件は前段の観測を見てから独立に記録する。この時点でUSBに書いたのは電源・状態観測だけ。

- 既存のQW41 1群の32個の符号なし4bitコード、零点8、符号付き16bit入力を使用。固定の合成入力で全16コード、正負とゼロ、最小・最大を含む。GPUメモリのアドレスは自身の出力ページ内の固定位置だけを符号化する。命令はNOOP、LRI、MI_MATH（LOAD、ADD、SUB、STORE）、SRM、STORE_DATA_IMMに限定する。CPUでの直接内積を正解とし、GPU用パケットを独立のデコーダで読んだ符号付き64bit結果が全試行で一致すれば符号化段階に限って支持する。
- 各単一コード16種×各位置32種の計512件、およびシード0〜255の混在256件、全±端値・ゼロケースを試す。誤ったアドレス、範囲外、短い命令と不明命令も拒否する。内部の計算のみ。学習・データ分割・速度測定なし。実機ではCPUの出力を代入しない。デコーダはホストのテストだけに含める。
- 独立な結果として記録するものは命令列、実機からの完了と結果、安全な後片付けの3つ。エンジンでの実行がない段階でGPUを動かせたとは判定しない。

### 実行記録

19:56 JST。上記で固定。

19:58 JST。[命令列のテスト](2026-12-28-nuc-igpu-uefi/stream.log)を実行。各係数・位置512件と混在256件と端値12件の計780件すべて一致。混在と端値の268件でパケットは640〜3,200バイト。アドレスの範囲外、改変、打切り、不許可の演算を拒否した。ホストの独立した[テスト用デコーダ](../nuc/src/igpu/stream/tests.rs)による結果である。

19:59〜20:01 JST。[先行する実機観測](2026-12-28-nuc-igpu-uefi.md)でRCS0のGFX_MODEは0、CSBは0x7007、キューは空でHWSも0と確認した。[GFX_MODE bit 3](https://cdrdv2-public.intel.com/703046/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-1.pdf#page=1063)の変更にはリセットを要するため変更しない。[HWS_PGA](https://cdrdv2-public.intel.com/703046/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-1.pdf#page=1222)には専用ページが必要。[レンダーのレジスタ状態](https://cdrdv2-public.intel.com/703063/intel-gfx-prm-osrc-tgl-vol-09-render-engine.pdf#page=58)と2つのドライバの初期状態を照合した。初回のエンジン状態は復元を抑止し、コマンドストリーマーの設定だけを使う。

20:02 JST。実機操作前の次段の計画。使用するのは今回の実機とリビジョン、GGC、キュー、GOP等が一致し、ACKを取得できる場合だけ。ホストではページ表・コンテキストとトランザクションを模擬し、使用済みの候補、DMA上限、途中失敗、解除漏れ、結果なしのタイムアウトを検査する。1台のVMでは対象外機種での拒否を再確認する。

1. 別操作のMAPでPCI I/OのCommon Bufferを割当て、返されたデバイスアドレスを使う。固定候補のうち前後も含む全PTEが0で、表示領域より十分遠い場所だけを利用。既設PTEは変更不可。64bitのPTEを設定して読戻し、TLBを同期してから全て元に戻す。3回のうち1回でも条件が合わなければ投入へ進まない。アドレスの決め打ち、取得不能なアドレスの物理アドレスでの代用をしない。IOMMU設定は変更しない。
2. MAPを通過した後、別の固定操作で再度検査して一度だけ提出。対象のRCS0が観測時の空き状態で、既存のキューに有効な要素がなく、HWSPが未使用の場合に限る。Global HWSP、PPHWSP、レジスタ状態、リング、空のPML4、出力は全てこのアプリのページ。GFX_MODEを変更しない。初回から未所有のアドレスへ提出しない。
3. 固定入力は3群を1回の提出にまとめ、1群32列、符号・端値・ゼロを含む。完了タグ、64bit全結果、境界ガード、キューがアイドルに戻ったこと、状態ページとキュー・PTE・ACKの後処理を検査する。1つでも満たさなければ計算成功とは報告しない。HWが参照中か確認できない場合はページの解放やアドレスの再使用をしない。未確定のDMAを残した状態で次のOSやアプリに移行しない。ハードウェア自身が進めた履歴やカウンタは復元対象外。端末は試験後に電源を切る。計時結果は性能判定の対象外。

20:09 JST。ホスト試験を追加してから実機へ進む。用意した96ページのうち、各32個の入力は第1群が最小値・最大値の交互、第2群は逆順、第3群は前後16個で相殺、各群の係数は0〜15を2周する。検査するのは、符号付き結果、未使用のガード、変更可能なページ以外の全ワード、使用中のSQ、未割当て窓の欠如、各書込みの失敗時の後処理、応答なし・不完全な完了時の保留、再使用の拒否。テストの模擬デバイスが値を返しても実機の証拠にしない。OVMFでは実GPUがないので未対応デバイスの拒否と順序の検査だけ行う。ファームウェアの[PCI IOの定義](https://github.com/tianocore/edk2/blob/master/MdePkg/Include/Protocol/PciIo.h)とIntel Vol.2c前半p.1039のGFX_FLSH_CNTの読値も確認した。

20:11〜20:14 JST。初回のホスト検査と、SQの未使用要素・レジスタ所有権を復元時にも確認するよう修正した後の再検査で各70合格、0失敗、13無視（[最終のGPU関連抜粋](2026-12-28-nuc-igpu-uefi/ring-host.log)）。9件がリング用。通常の構成ではこの機能は無効。1CPUの[OVMF](2026-12-28-nuc-igpu-uefi/vm3.log)でPROBE前および対象外IDの後の各WAKE・MAP・ALUを拒否し、応答継続とBYEを確認した。NUCの[旧アプリを終了](2026-12-28-nuc-igpu-uefi/board-2-exit.log)。[検査したファイル](2026-12-28-nuc-igpu-uefi/stage3.log)と同一のEFI（SHA-256先頭4fa2c422、14,414,848バイト）のみをUSBに書き、再読込・照合、取り出しを行った。設定ファイルは不変。

20:15〜20:16 JST。[実機のPROBE](2026-12-28-nuc-igpu-uefi/board-3-probe.log)成功。最初の[MAP](2026-12-28-nuc-igpu-uefi/board-3-map.log)で `witness=1 scans=5 occupied=5 sq=0000`、`IGPU STOP no-empty-window`。5候補とも、前後1ページを含む98エントリのどこかでゼロ以外を1つ以上読んだ。最初の非ゼロで各候補を打ち切ったため全490エントリが使用中と推定できない。ビット0やアドレスの分布もこの版のログからは分からない。2、3回目のMAPおよびALUは計画通り中止、GGTT書込み、HWSPとキューの変更、DMAの確保と提出はいずれもなし。両ドメインのACKが0へ戻り、別接続で[画面・PCI設定・電源状態とPING](2026-12-28-nuc-igpu-uefi/board-3-after.log)を再確認。

## 4. まとめ

ゼロで未使用を判断できるという前提に実機の5候補が反した。標本は1起動、最初の試行で停止したため成功率やばらつきは評価できない。固定の整数パケットは命令列の数値テストのみ合格。コマンドストリーマーの実行、GPUによる計算一致、EUの実行、推論の速度はいずれも判定保留。既存のマッピングが安全に使えるかをこの観測だけから判断しない。

[実装](../nuc/src/igpu/ring.rs)、[メモリ配置](../nuc/src/igpu/ring/image.rs)、[PCI I/O境界](../nuc/src/igpu/efi/dma.rs)、[検査手順](2026-12-28-nuc-igpu-uefi/README.md)。GPUの未使用領域がどんな表現なのか、またUEFIがアプリ用に明示的に公開する領域だけで試験できるかを[次の実験](2026-12-28-nuc-igpu-uefi-surface.md)に分ける。
