# Tiger Lakeの実行ユニットでQW41の内積を計算する

2026-12-28 JST、Codex。[コマンドストリーマー](2026-12-28-nuc-igpu-uefi-surface.md)の続き。

## 1. 仮説

20:30 JST。前段でNUC実機のRCS0、GGTTの一時利用と復元、固定のMI_MATHによる内積は確認した。GPUで多数の行を並列に処理するEUの実行、GPU仮想アドレス空間に指定したRAMの読書き、QW41の符号付き整数積和が可能かは未確認。

仮説。ユーザーが許可した同じ範囲で、専用RAM内の有効なページだけを参照する小さなプライベートページ表、固定の計算シェーダと実行設定を追加すると、EUが複数の異なる入力を読み、各レーンまたは各スレッドが積和を並列に計算して結果をRAMに戻せる。CPUやMI_MATHで内積結果を出力先へ代入しない。どのステップで処理が止まったか、シェーダだけが作れる値が書き戻されたかを区別する。

対立仮説。エンジンの電源、状態の初期化、アドレス変換、キャッシュの整合性、GPU命令の形式のいずれかが不十分で、MIの完了だけが確認できるか、何も返らない。合成入力の一致は性能を保証しない。フォルトや未完了の場合はメモリを保持し、強制リセットをしない。通常のCPU用UEFIと分離する。

## 2. 先行研究の調査

20:30〜20:37 JST。IntelのTiger Lake PRM、公開のIGT GPU Tools、Intel Compute RuntimeとIntel Graphics Assemblerを参照。調べた語はGPGPU_WALKER、GPGPU R0、TS_EOT、untyped surface、stateless A32、Gen12LP、PIPELINE_SELECT、preemption。実機のドライバは使わない。

| 原典 | 参照と判断 |
|---|---|
| [Intel Vol.9 pp.320–323](https://cdrdv2-public.intel.com/703063/intel-gfx-prm-osrc-tgl-vol-09-render-engine.pdf#page=320)、[pp.349–350](https://cdrdv2-public.intel.com/703063/intel-gfx-prm-osrc-tgl-vol-09-render-engine.pdf#page=349) | VFE、CURBE、インターフェイス記述子、WALKERとペイロードの順序。R0.1はX方向のグループ番号。CURBEからR1とR2に異なる符号付き入力を渡す。 |
| [Vol.2a](https://cdrdv2-public.intel.com/791308/intel-gfx-prm-osrc-tgl-vol02a-commandreference-instructions.pdf#page=1149) pp.483、693、711、713、1138、1149、1232、1274以降、[Vol.14](https://cdrdv2-public.intel.com/705836/intel-gfx-prm-osrc-tgl-vol-14-work-arounds.pdf#page=9) pp.8–10 | プロセッサの初期状態が異なるためIGTの短いパケットをそのまま使えない。3Dからの遷移時にCS停止を伴うフラッシュを行い、STATE_BASE_ADDRESSは3D側で設定する。VFEの最小スレッド数は64。初期化されていないL3、状態の引継ぎ、一貫性はリスク。 |
| [Vol.6 pp.34–41](https://cdrdv2-public.intel.com/703060/intel-gfx-prm-osrc-tgl-vol06-memory_views-rev2.pdf#page=34)、[Vol.2d pp.303–304](https://cdrdv2-public.intel.com/703050/intel-gfx-prm-osrc-tgl-vol-02-d-command-reference-structures.pdf#page=303)、[TS_EOT p.1033](https://cdrdv2-public.intel.com/703050/intel-gfx-prm-osrc-tgl-vol-02-d-command-reference-structures.pdf#page=1033) | 48bitプライベートページ表とSIMD8 A32読書き。R0を112番台のレジスタへ複写してThread SpawnerへEOT。記述子の予約ビットの扱いは実例との差異を調べた。 |
| [IGTのGen12シェーダ](https://chromium.googlesource.com/chromiumos/third_party/igt-gpu-tools/+/refs/heads/factory-14162.B/lib/gpgpu_fill.c)、[状態構築](https://chromium.googlesource.com/chromiumos/third_party/igt-gpu-tools/+/refs/heads/factory-14162.B/lib/gpu_cmds.c)、[Gen12LPの定義](https://github.com/intel/compute-runtime/blob/master/shared/source/generated/gen12lp/hw_cmds_generated_gen12lp.inl) | IGTはi915初期化済み、SIMD16、media block write。公開のGen12用検査例の逆アセンブルで命令形式を確認。EOT記述子にIGAが不明とするビットがあるため本試験の独自の命令では仕様の初期値を優先。SBAはGen12用22ワードを使う。 |
| [Intel Graphics Assembler](https://github.com/intel/intel-graphics-compiler/tree/dc90fedc4c4380b6731eb5cf05d4e3f5f4d67ac2/visa/iga) | Macの一時領域でCMake 3.31.6を使ってビルド。Mac固有のヘッダ、x86専用オプション、librt、ポインタの配置を巡るリンクエラーを修正。Apple Siliconで起動し12p1=TGLを確認した。アセンブラや別のOSを実機に持ち込まない。 |

## 3. 実験

### 実行前の計画

20:37 JST。ここまでのアセンブラのビルドと公開例の読解は道具の準備。以下の新しいシェーダとパケットは未実行。

- 前段のNUC、USB、直結LAN、画面の下端、EFIの領域確保、コールド状態検査と3回の復元を固定。内蔵SSD、BIOS、リセット処理、既定CPU版を変更しない。1起動1提出。3つのMI内積はシェーダに先行する対照。演算の成否を分けて記録する。前と同様にDMAが不確かな場合は解放しない。
- 主指標はEUの符号付き32bit整数内積の一致数/16。QW41 Cの1グループ16行、32列の合成入力。係数0〜15、負数と正数、符号付き16bitの両端、ゼロを含む。16行が別々の結果を持つこと。SIMD8×2グループ、重みの並びはCPU版と同じ。CPUの直接計算と照合し、追加のレーン別の識別値、重みと入力の読取りを検査。EU用出力は元のガードで開始。EU出力とCPU正解は別メモリで、CPU正解をGPU用データや命令に埋め込まない。
- ホスト側ではアセンブルと逆アセンブル、メッセージの種類、プライベートページ表のアドレスと権限、投入可能な範囲、模擬誤答・ガード破損・途中停止時の扱いを確認。仮想機は未対応デバイスでの拒否のみ。実機は1回、パケットの通過位置、フォルト、3つの完了タグと16行の結果、終端マーカー、アイドル、ページ表と元の画面の復元を検査。1項目でも違えば計算成功としない。追加の切り分けは探索扱い。数値試験のみで、訓練・テスト分割、モデル性能・精度や時間の改善の判定は行わない。

### 実行記録

20:37 JST。上記で固定。

20:38〜20:44 JST。Intel Vol.14 p.52、54のACCクリアとHDCへの書込みフェンスに従い、終了前に応答のあるフェンスとその応答の消費を入れた。深度キャッシュのフラッシュ時はVol.2a p.1145の一般的な注意事項とVol.14 p.8の個別回避策が異なり、後者に合わせてDepth Stallを組み合わせた。最初の[アセンブルと再生成結果](2026-12-28-nuc-igpu-uefi/eu-iga.log)は144命令2,304バイト、再生成も一致。実機用のファイル内に命令列が1か所あることを確認した。32回の乗算、読取り4回と書込み5回、フェンス、TSへの終了通知を逆アセンブルで確認。[ホストのテスト](2026-12-28-nuc-igpu-uefi/eu-host.log)全体で80合格、失敗0、13無視。CPU版の既存の抽出処理と16×32個の重み、32個の入力を照合。4段のページ表の各512エントリを確認し、専用の5ページだけをマップ、そのうち書込みは出力1ページだけ。テスト専用の仮想完了では、マーカーだけ、結果の欠損、境界破損などを拒否。[対象外GPUのOVMF](2026-12-28-nuc-igpu-uefi/vm5.log)で新たなSIMDを含む7操作を検査。以前のUSB版を退避して[14,450,688バイトの検査版](2026-12-28-nuc-igpu-uefi/stage5.log)の更新と読戻し、取り出しを完了した。

20:45 JST。[再起動後の観測](2026-12-28-nuc-igpu-uefi/board-5-scan.log)は前回と同じ。3回の復元後に、[初のEU提出](2026-12-28-nuc-igpu-uefi/board-5-simd.log)。終了は `IGPU STOP arithmetic-mismatch`。実行キューは空に戻り、ポーリング9回、head=tail=0x1b80、RCS status=0x18001、CSB=0x1001、fault=0、4マーカー到達。対照のMIは3/3一致。EUで行識別、入力前半、入力後半、重み先頭ワードは各16/16、符号付き内積は **8/16**。画面と96個のPTEは4回とも復元、最後にBYE。

探索観測。誤差（GPU−CPU）は各8レーンの0〜3が0、4〜7が+123200で、2グループとも同じ。入力の総和15400のちょうど8倍だった。16bitの2要素を並べた重みのゼロ点を引く命令が、SIMD8のスレッド内で通常の実行マスクのままSIMD16になっていた。前半8ワードすなわち4レーンだけで補正した場合、全観測値を説明できる。入力・期待値をこの結果に合わせて変更しない。

## 4. まとめ

EUへ仕事を配り、入力と圧縮済み重みを読み、データポートを通じてRAMへ書き戻すところまで実機で確認した。全16行の一致という仮説には反する。8行が違い、原因候補は実行マスク。提出1回で性能や再現性は未評価。アセンブラの依存関係解決だけでは必要なチャネルを有効にできない。

[初回生成コードのハッシュ](2026-12-28-nuc-igpu-uefi/eu-iga.log)、[アセンブル方法](2026-12-28-nuc-igpu-uefi/assemble.py)、[状態・入力の構築](../nuc/src/igpu/ring/eu.rs)。[実行マスクの比較](2026-12-28-nuc-igpu-uefi-mask.md)では元の入力と別入力を使う。
