# Tiger Lake内蔵GPUの3B出力層で7 GB/sしか出ない理由を調べる

2026-12-28 JST、Codex。Intel NUC11PAHi3、UEFI、Qwen2.5-Coder-3B-Instruct、QW41 C。[全語彙の初回結果](2026-12-28-nuc-igpu-uefi-head.md)の続き。

## 1. 仮説

22:13 JST。前回、重み194,478,080 B、151,936行×2,048列の射影1回で、GPU WORDは27.5019 ms、DP4AのBYTEは27.3949 ms、CPU 4本で4.8192 msだった。ここでの5.68倍は1位置の出力層のみ。重みのバイト数を所要時間で割った値はBYTEで7.10 GB/s。GPU時刻の合計と投入完了までのTSC換算時間の差は全8本で約0.093 msだった。したがって前回の測定区間ではLAN、初回の重み変換、CPU側の投入だけで差を説明できない。

- H1。従来のMEDIA_VFE_STATEでは最大64スレッド、1グループ1スレッド。独立した読み込みを処理中に保持できる数が不足し、読み込み待ちが演算時間より大きいなら、同じEU命令とメモリ配置で同時実行数を増やすと短くなるはず。
- H2。従来はSIMD8の各レーンで32 Bずつの読出しを繰り返し要求する。64 B単位の片方しか使わず、同じ入力も繰り返し読む。重みと入力のメモリ要求をまとめるか、使えるキャッシュ経路の選択で時間が減る可能性がある。
- H3。小さな領域の繰り返しや算術を減らした対照でも同じ時間なら、メモリ帯域よりも固定された実行経路や発行レートの影響が強い。低いGT動作周波数、ページ変換や測定区間の違いも切り分ける。
- いずれも全行の出力ビットが変わるなら本番候補にしない。効果が小さい・再現しない場合はその仮説を保留する。CPUによる生成、電源保護、UEFIが所有する範囲は維持し、GPU設定やクロックを永続的に変更しない。

## 2. 先行研究の調査

2026-12-28 22:16–22:21 JST。Intel PRM、Intel compute-runtimeのDebian同梱ソース、Intel oneAPI、Web検索とarXiv、公開実装を調べた。検索語は Tiger Lake MEDIA_VFE_STATE, SIMD vectorization memory access, Intel iGPU roofline bandwidth, SYCL matrix vector Q4。UEFIのこの機種で同一のパネルを直接比較した報告は見つからなかった。

| 著者・原典 | 確認内容と反例 | ここでの使い方 |
|---|---|---|
| Intel [Tiger Lake Vol.2a](https://cdrdv2-public.intel.com/791308/intel-gfx-prm-osrc-tgl-vol02a-commandreference-instructions.pdf) pp.467–468, 677–678, 694–698, 1116–1117, 1285–1286、[2d](https://cdrdv2-public.intel.com/703050/intel-gfx-prm-osrc-tgl-vol-02-d-command-reference-structures.pdf) pp.650–652, 731, 972, 986、[9](https://cdrdv2-public.intel.com/703063/intel-gfx-prm-osrc-tgl-vol-09-render-engine.pdf) pp.345–346, 638–640 | VFE最大スレッド数は1を引いた値で指定、下限64、スライス当たり1024以下。フロントエンド上限は実際の並行数を保証しない。Fused EUでは対で同グループから送る。IDDは1グループ1–112、スレッド別定数も渡せる。A32 OWordはdword 2に16 B単位のオフセット。 | スレッド上限とグループ当たりの数を分けて変える。変更前はstall入りPIPE_CONTROL。BTI 0xffを維持。0xfdは2スレッドが同じ64 Bにアクセスできず、共通入力を読めないので除外。 |
| Intel [compute-runtime 22.43.24595.41](https://github.com/intel/compute-runtime/blob/22.43.24595.41/shared/source/helpers/preamble_bdw_and_later.inl) と [Gen12LP](https://github.com/intel/compute-runtime/blob/22.43.24595.41/shared/source/gen12lp/preamble_gen12lp.cpp) の programVfeState と addPipeControlBeforeVfeCmd、[oneAPIのTiger Lake例](https://www.intel.com/content/www/us/en/docs/oneapi/optimization-guide-gpu/2024-2/thread-mapping-and-gpu-occupancy.html) | 実装も上限とURBエントリ数を独立設定し、URBエントリ1を使う。グループは同一DSSに収める。 | 1エントリだけを理由に直列実行と判断しない。OSドライバの電力制御や全状態設定は導入しない。 |
| A. R. de Carvalho [Roofline Analysis and Performance Characterization for Intel Integrated GPUs](https://fenix.tecnico.ulisboa.pt/downloadFile/844820067126726/Extended_Abstract_Afonso_Carvalho.pdf) pp.8–9、[Intelのベクトル化例](https://www.intel.com/content/www/us/en/docs/oneapi/optimization-guide-gpu/2025-0/sub-groups-and-simd-vectorization.html) | Gen9.5のメモリ測定では大きいベクトルが小さいものに負ける例がある。要求数、キャッシュに収まるか、アクセスのまとまりが効く。 | 理論値をXe-LPに外挿せず、同一パネルの通常、縮小領域、算術削減を比較する。 |
| Wuほか [Efficient LLM inference solution on Intel GPU](https://arxiv.org/abs/2401.05391) §§3–4、[llama.cpp SYCL mmvq.cpp](https://github.com/ggml-org/llama.cpp/blob/master/ggml/src/ggml-sycl/mmvq.cpp) の mul_mat_vec_q_reorder | 前者は大規模GPUで移動の削減と融合、後者は行をサブグループで分担し並べ替えた量子化ブロックを処理する。 | 行内の並列縮約は今回のFP32加算順を変え得る。既存の16行パネルで各レーンが1行ずつ担当。1行内は従来通り64項を順に足す。 |

初期仮説にグループの大きさを追加した。1グループ1スレッドではペアの相手がない可能性と、8スレッドで配布回数自体が減る効果は、両者を同時に変える測定では分離できない。GPUのタイムスタンプ周波数をEUの動作周波数と区別する。

## 3. 実験

### 実行前の計画

2026-12-28 22:21 JST。ベース befd668 の native-head を残し、実験用 native-speed を追加する。NUC11PAHi3、UEFI、直結LAN、同じQW41 Cの194,478,080 B。前回と同じ[vocab.py](2026-12-28-nuc-igpu-uefi/vocab.py)で固定した隠れ状態4本を使う（受信全体 194,510,848 B、CRC32 1414f2c0）。7/14は開発・ウォームアップ、4/6、5/11、2/3の各1回が今回の比較用。全て過去に測定済みなので横比較は探索。新規の学習や乱数なし。追認する場合にはGPU条件の選択に未使用の別位置を選ぶ。

- 各条件で毎回異なる出力バッファを使い、4位置×10条件を1回の投入にまとめる。位置ごとに順序を交互に反転。位置ごとにCPUの単体と4本も測定。各GPU時間はVFE再設定後から完了フラッシュまで、個別の前後のタイムスタンプ差をTSCによる校正でmsに換算。別にCPU側の投入から完了確認までを記録する。比較の主指標はウォームアップ以外の3位置の中央値、最小・最大と対ごとの比も示す。論理GB/sの分子は本物の全行計算の重みバイトのみ。LAN・変換・GPUからの結果の検査は含めない。
- アプリが全要素をCPUのf32ビットと比較し、転送領域、ページ表、番兵、表示、マッピング、終了状態も検査する。ホストでもCRC、上位2件、時刻を照合する。差異、保護違反、停止の疑いがあれば失敗を記録し安全に停止。GPUは事前に決めた処理だけを実行し、電源断までDMAメモリを保持。既存のUEFI、BIOS、内蔵SSD、GPU周波数は変更しない。
- 対になる3件全てが同じ方向で、中央値が10%以上短縮した場合に実用上の改善とする。5%未満なら主因として弱い。10%以上長くなるものは棄却、それ以外は保留。極小領域とXORの結果は原因の切り分けに限定する。どちらも実際の射影の速度に算入しない。CPUとの逆転は4本のCPUと比べて別に判定。トークン生成速度への換算はしない。

| 名前 | 最大数・グループ内数 | 変える箇所 |
|---|---|---|
| base64 / base336 | 64 / 336、各1 | 前回のBYTEバイナリをそのまま使い上限だけ変える。 |
| group8 / hot8 | 336、8 | SIMD8、同じ散在読出し。hot8は重みを先頭16パネル（320 KiB）に折り返す。 |
| xor8 | 336、8 | 全サイズ、同じ8読出しでdotやスケールを全データに依存するXORに置換。別の整数参照と比較する。 |
| wide16 | 336、8 | SIMD16、各重み列で64 Bの全レーンを使い、入力1組を16行で共有。 |
| block16 / hot16 | 336、8 | 16行、重み128+128+64 B、入力64+32 Bの連続ブロック読出し。hot16も同じ320 KiB制限。 |
| pipe16 | 336、8 | 同じブロックを2組ずつレジスタに先読みしてから演算。 |
| pair32 | 336、4 | 隣接する2パネルを同じスレッドで処理、入力を32行で共有。 |

### 実行記録

実機でコードが動く前に、Intel IGAで再生成・逆アセンブル、命令列のソフトウェア検査、ホストの配列・ページ・パケット検査、UEFI仮想機の誤起動拒否を通す。生成物は build/nuc/igpu-speed、コードと公開可能な記録は[同名ディレクトリ](2026-12-28-nuc-igpu-speed/)に置く。

22:28 JST、実機投入前の補足。クロックの代替説明を残さないため、[i915のGTレジスタ定義](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_gt_regs.h)と[読出しと換算](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_rps.c)、[係数](https://github.com/torvalds/linux/blob/master/drivers/gpu/drm/i915/gt/intel_rps.h)を確認。GPU負荷中の完了ポーリング256回ごとにGEN12_RPSTAT1 (0x1381b4) の19:11を読み、非ゼロ値の範囲と平均を記録する。換算は50/3 MHz刻み。待ちループ全体の標本でありカーネルのサイクル計測ではない。TGL [Vol.2c 第1部](https://cdrdv2-public.intel.com/703046/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-1.pdf) のLNCFCMOCS0、[第2部](https://cdrdv2-public.intel.com/703047/intel-gfx-prm-osrc-tgl-vol-02-c-command-reference-registers-part-2.pdf) の0x9134/38/3cを読み取る。いずれも書込みを許可しない。

22:27–22:33 JST。構築時の検査で命令領域5ページの直後に1ページ余ることを検出。末尾の1ページを未マップのまま残した。再生成済みの[IGA出力](2026-12-28-nuc-igpu-speed/iga8.log)、7/14の先頭・中間・末尾を用いた[逆アセンブル命令の実行](2026-12-28-nuc-igpu-speed/audit8.log)、[ホスト検査](2026-12-28-nuc-igpu-speed/host8.log)と[仮想機](2026-12-28-nuc-igpu-speed/vm8.log)を通した。UEFI実行ファイルは14,518,784 B、SHA-256 `d1cf4bd98f9a7c579d4be9aae6482edf0ddfa0029642fbad9d5eb339a69c61c2`。署名付きLAN起動で同じハッシュをNUCのRAMでも照合した。USBへの書込みなし。[事前確認](2026-12-28-nuc-igpu-speed/scan-8.log)後、[実機全ログ](2026-12-28-nuc-igpu-speed/board-8.log)を取得。

| 条件 | 中央値 ms | 最小–最大 ms | 観察 |
|---|---:|---:|---|
| CPU 単体 | 22.7734 | 22.7688–22.7828 | 別実装の参照。 |
| CPU 4本 | 4.8328 | 4.8153–4.8432 | 40.24 GB/s、入力の量子化を含む。 |
| base64 | 27.4000 | 27.3863–27.4236 | 7.098 GB/s、CPU 4本の5.67倍の時間。 |
| base336 | 27.3879 | 27.3682–27.3987 | 上限だけ変えた差は約0.04%。 |
| group8 | 27.3671 | 27.3410–27.3984 | 実射影で最小の中央値。base64との差は0.12%。 |
| hot8 | 17.2194 | 17.0987–17.2419 | 320 KiBに折り返す対照のみ。 |
| xor8 | 27.3823 | 27.3300–27.3872 | 全重みを読む整数XOR。内積を省いても変わらない。 |
| wide16 | 27.4528 | 27.4226–27.4530 | 16行の入力共有だけで改善なし。 |
| block16 | 27.4000 | 27.3789–27.4360 | 3回の重み読出しと2回の入力読出し。 |
| hot16 | 8.3819 | 8.3770–8.4271 | 320 KiB、block16と命令列が同じ。実語彙の速度ではない。 |
| pipe16 | 27.4058 | 27.3719–27.4138 | 2組先に読み出しても変わらない。 |
| pair32 | 27.5196 | 27.5162–27.5285 | 入力を32行で共有すると微増。 |

[4位置別の結果と対比較](2026-12-28-nuc-igpu-speed/time8.log)。CPUの校正は2,995.386 MHz、タイムスタンプ19.195 MHz。GPU内の40組の所要時間の和979.511 ms、CPU側で投入から完了まで979.462 ms。差は0.005%で、時計間の校正誤差により順序が逆転している。これを負の投入費用と解釈しない。RPSTAT1の生値から取り出した周波数コードは233件全て12（200 MHz）、読み落とし0。DSSマスク7、EU無効化マスク0、1スライス。LNCFCMOCS0の下位インデックスは0（direct）。これだけでキャッシュヒット率やDRAM実帯域を決定できない。

実射影7条件×4入力×151,936行の4,254,208得点がCPUとビット一致。残る3条件の対照も1,823,232値がそれぞれの参照と一致。全40出力の余白、入力、重み、ページ表は変化なし。CPU復元560回、GPUフォルト0、リングのheadとtailは0x3a00、表示98,304語復元、96ページの割当て解除、保持メモリは電源断待ち。最後にPONGとBYEを確認した。

## 4. まとめ

- H1は今回の実用条件に反する。64から336へ増やしても、8スレッドをまとめて配布しても差は0.2%未満。これはVFE上限を変えた検査であり、実際に何スレッドが常駐していたかは未測定。
- H2は全量の短縮では反証。SIMD16化とブロック読出しで発行回数を減らしても、重みの固有バイト数は不変。hot8とhot16の差は2.05倍だが、この2条件間にはSIMD幅、入力の共有、読出し方法の全てが効き得るので単一命令の効果とはいえない。
- H3の「固定費と演算量が支配的」は反証。group8とxor8の差は約0.06%。block16を同じ命令のまま小さな領域に絞ると時間は約69%短縮した。全量での支配要因は大きな重み集合をGPUへ供給する経路と考える。キャッシュ容量・帯域、ページ変換、低いGTクロックや共有メモリのどこが支配するかはまだ分離できない。200 MHz観測のみから周波数に比例する高速化は主張しない。
- 実用上の速度改善は確認できなかった。CPU 4本と同時に動かした測定でもない。現行の推論経路を維持する。[手順と安全条件](2026-12-28-nuc-igpu-speed/README.md)。次は[同じ重みを複数位置で共有し、読出し自体を省く実験](2026-12-28-nuc-igpu-reuse.md)へ進む。
