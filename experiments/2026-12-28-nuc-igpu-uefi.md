# Tiger Lake内蔵GPUをUEFIから直接制御するための実機条件

2026-12-28 JST、Codex。19:39 JSTの方針指定により、NUC実機はUEFIベアメタルに限定する。[別経路の事前調査](2026-12-28-nuc-igpu.md)で準備した実験用Linuxは実機に持ち込まない。内蔵SSD・BIOS・起動順序は変更しない。

## 1. 仮説

19:40 JST。既知の観察はNUC11PAHi3でPCI 0000:00:02.0の8086:9a78が見え、GOPが1つあること。既存EFIで計算しているのはCPUのみ。GPUの電源、ファームウェアによるレンダーエンジンの占有、アドレス変換やメモリ保護の状態は分からない。

まずUEFIのPCIプロトコルと、給電状態に依存しない限定したレジスタの読取りで、GPUの初期状態、既存の表示領域とアドレス空間を判定できるかを確かめる。GPUが停止中、アクセスを拒否、値の矛盾、機種違い、あるいは観測だけでは判別できない場合はその段階で保留する。計算の成功には別途、GPUへの投入と結果の読戻しが必要。CPUによるBltやデバイスの検出を演算実績として数えない。

## 2. 先行研究の調査

19:40〜19:42 JST。Intel Tiger Lake PRM、EDK IIとIntel i915の原実装で「TGL context submission」「Gen12 forcewake」「PCI IO BAR」を確認した。同じNUCにUEFIから計算を投入した実装は未確認。

| 一次資料 | 調べたこと | 制約と判断 |
|---|---|---|
| [Intel Tiger Lake PRM Vol.8](https://cdrdv2-public.intel.com/703062/intel-gfx-prm-osrc-tgl-vol-08-command-stream-programming.pdf#page=6) pp.2–4 | 実行コンテキストの提出にはエンジンの動作モードとキューの設定が関係する。 | 使用中のエンジンやGGTTをリセットして使う前提は置かない。 |
| [EDK IIのPCI I/O](https://github.com/tianocore/edk2/blob/master/MdePkg/Include/Protocol/PciIo.h#L515-L533) | PCI I/OからGetLocation、PCI設定、BARに限定したMem.Read/Writeを使える。取得したヘッダのblobは `38a81198ddce0098a772128abe5e0a72e085035f`。 | 開いているGOPを外さずGET_PROTOCOLで参照。BAR寸法の確認には既存の記述子を使い、全ビット書込みによる測定をしない。 |
| [i915のGen12給電領域表](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/intel_uncore.c#L1255-L1334)、[GT定義](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_gt_regs.h)、[エンジン定義](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_engine_regs.h#L178-L210) | 0xd84と0x130044は常時読めるACK。0x2000付近はRender、0x9100付近はGTのForcewakeが必要。実装ではbit0をマスク付きで要求しACKを確認。 | 先に常時読める値を見て、次にGTとRenderだけの要求と解除を別操作で試す。常時読み出せない値を読取りだけで判定できるとした当初の仮説は範囲を狭める。失敗時も解除する。カーネル本体・ドライバやOSのプロセスはNUCで動かさない。 |
| [i915のGGTT](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_ggtt.c#L1153-L1214) | Gen8以降、BAR0は16MiB、後半の8MiBがGTT用。 | 未使用に見える領域を空きとして確保したり書き込んだりしない。 |

## 3. 実験

### 実行前の計画

19:42 JST、実装・測定前。旧CPU EFI、同一のLAN設定、同一NUC、BIOSと内蔵SSDは保持する。モデルと学習データはこの試験に不要。以下の機能検証に速度判定はない。

1. ホストの模擬レジスタで対象外機・BAR異常・給電前の所有・ACK遅延・タイムアウト・途中の読取失敗・解除失敗の経路を確認。宣言した起動要求以外の書込み、途中失敗時の解除漏れは不合格。
2. 仮想機1台、物理GPU・SSD・USBの接続なし。従来のCPU EFIと同じLAN設定で、新しい限定コマンドが対象GPUなしで停止し、PING、CAPS、QUITが維持されることを確認。実機の計算を模擬したことにはしない。
3. 実機の第1段階は対象GPUの列挙と常時読めるレジスタのみ。第2段階では機種、BAR属性、D0、ACKの事前状態が合う場合にのみ固定したbitを一時的に要求して、ACK・RCS0の状態・時刻等を採取する。解除とACKの元の値への復帰を毎回要求。第1段階は前後、起動試行は3回を予定、失敗時は中止。乱数なし。時刻が進んでも演算成功とはしない。CPU側の移送値、GOP表示、GGTT、既存キューを書き換えない。
4. 再試験は不成立の経緯を明記する。検査を通っても新規コンテキストの作成、計算投入、ビット照合の可否は別に判定する。

### 実行記録

19:42 JST。上記で固定。

19:45〜19:48 JST。1回目のビルドを整形した後、ホストの通常検査を含む58件成功、13件は既存の無効化された大規模試験。うち新しい5件のテストで途中の各読出し失敗と起動要求の異常を注入した。対象GPUのないVMでは起動前の要求、検出、再度の要求がいずれも拒否され、LANの応答は正常だった。実機実行前の追加で、[GPU側のGGCミラー](https://github.com/torvalds/linux/blob/master/include/drm/intel/i915_drm.h#L46-L57)からGGTT用のサイズ、BAR2のアパーチャ、[EFI IOMMUプロトコル](https://github.com/tianocore/edk2/blob/master/MdeModulePkg/Include/Protocol/IoMmu.h#L12-L18)の公開数も取得する。これらはバスとメモリ保護に関する参考値。公開数0からDMAの可否を決めない。

19:48〜19:49 JST。更新版を[仮想機で再検査](2026-12-28-nuc-igpu-uefi/vm-2.log)。`IGPU WAKE` は事前確認なしで `probe-first`、`IGPU PROBE` は `not-tgl`。続くWAKEも拒否された。前後でPINGに応答し、CAPSはRAM 1、終了時にBYE。実機の旧版 `034fefac788be38c09c65710205faa9d2c0ae83681a52890febf079976e6e6a5` をMacに退避、USB上の `EFI/BOOT/BOOTX64.EFI` だけを `345b02266d459626b9e31ef86c3e67d4e9459258cf71ba02ac9fbb70777d66cd` に更新し読戻し照合。従来の `nuc.cfg` のSHA-256 `6dd7ae057097fd2cc8b88b690d5a52e472005e1d96cb9b6d0df5910f5507b900` は不変。Linux、OpenCLランタイム、OS選択器なし。直結したMacは読取り専用のPROBEを待機。

19:58〜19:59 JST。[実機での読取り](2026-12-28-nuc-igpu-uefi/board-2-probe.log)に成功。PCI 8086:9a78 rev 1、コマンド0x7、電源D0、BAR0は0x603c000000から16MiB。GOPは1920×1080、8,294,400バイト。SAとGPUのGGCは0x02c1で一致し、GGTT用8MiB、EDK IIのIOMMUプロトコルが1ハンドル。BAR2のGetBarAttributesは取得できず、アパーチャの上限は不明。GPUで使えるRAMが8MiBという意味ではない。

[3回の起動と解除](2026-12-28-nuc-igpu-uefi/board-2-wake.log)。毎回GT、RenderともACKが0→1→0。RCSの時刻差は231、232、232カウント（中央値232）。各2回の読出しの間にUEFIから10µs待機しており、クロック周波数の測定ではない。DSSは0x7、EUのレジスタは0、MI_MODEは0x200、Execlist Statusが1、head・tail・base・ctl・HWS・modeはいずれも0、CSBは0x7007。試行後もGOP、PCI、ACKの読取り結果が同じでPINGに応答。画面内容そのものを検査したわけではない。

## 4. まとめ

読取りと一時的な電源要求について支持。読取りだけでRCSの状態を取得する仮説は適用範囲を限定した。ACKの復帰は3/3、2回のサンプル間で時刻が進んだのは3/3。性能、DMAやEUの計算能力は未評価。検査時にキューが空でも、ファームウェアが任意のGGTT範囲を貸し出せることは意味しない。

[制御とガード](../nuc/src/igpu.rs)、[UEFI I/O](../nuc/src/igpu/efi.rs)、[Mac側の手順](2026-12-28-nuc-igpu-uefi/probe.py)、[異常時のテスト](2026-12-28-nuc-igpu-uefi/native-2-tests.log)。UEFIの既定の3Bビルドに `--features native-igpu` を付加する。次に[ファームウェアから割り当てたページだけでの計算](2026-12-28-nuc-igpu-uefi-ring.md)を検査する。
