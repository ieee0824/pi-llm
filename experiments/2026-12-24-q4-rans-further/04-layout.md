# 4　4ビットの並べ方・差分・小辞書で何が減るか

[5分野の要約](../2026-12-24-q4-rans-further.md) ／ [現行配分による計算](size-bounds.md) ／ [出典一覧](sources.csv)

2026年12月24日　｜　[従来の可逆圧縮調査](../2026-12-24-compression-directions/01-lossless.md)　｜　[現行の配分](../2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.csv)

**同じタイル内で似た行を隣に置いても、今の静的rANSが見る記号の個数は同じ。** 順序に意味が生まれるのは、参照元の行（親）と違う位置だけを記録する、隣の値から次の値の確率を変える、同じ部分列を辞書で参照するといった場合。[旧Sarashinaの親参照で節約した112,365 B](../2026-12-22-sarashina-fmatrix.md#保存できた重みの長さ)のうち110,143 Bは入出力の語彙表に集中した。ただしこれは**旧形式のゼロマスク版に対する差**。現行290,107,570 Bから追加で減るバイト数は未確認。

ここでいう可逆は、[SFM2の `iso-direct-vocab`](../../ja/sarashina/README.md#290-mbにした方法) の全整数コード、最大絶対値のBF16ビット列、倍率を共有する範囲、元の行・列と語彙ID、正規化係数を取り戻せること。係数を元の順序に戻して同じ演算に渡す。BF16から4ビットに丸めた際の誤差は残る。以下は論文・公開実装と保存済み記録からの整理で、今回の再圧縮や推論の測定はない。

## 1　同じ頻度表で変わるもの

[符号器](../2026-12-22-sarashina-fmatrix/src/entropy.go#L13-L60)は[タイルごとに整数、最大値の下位・上位の3系列](../2026-12-22-sarashina-fmatrix/src/entropy.go#L98-L117)を独立に持つ。各系列の記号 `a` の個数を `n(a)`、合計4,096に正規化した頻度を `f(a)` とすると、この確率表での理想符号長は次式になる。

> Σ n(a) × log₂(4,096 / f(a)) ビット

同じタイルの同じ系列内で行、列、32個単位の塊を入れ替えても、頻度表も式の値も変わらない。圧縮済みの独立なタイルを置き換えずに順序だけ入れ替えれば本体の合計長も同じ。系列内の再符号化では[有限状態の更新・バイト出力](https://github.com/rygorous/ryg_rans/blob/master/rans_byte.h#L56-L92)が順序に依存し、無圧縮へ切り替わる境界もあるので、実バイト長の完全一致までは言えない。

**タイルをまたいで行を移す場合**は記号の個数が表ごとに変わり得る。元の分割と新しい分割でタイルを表す変数をそれぞれ T、T′、記号を C とする。頻度の丸めを除いた理想符号長の差は1個当たり `H(C|T) − H(C|T′)`。ここで H は観測された記号の分布から計算するエントロピー。似た分布のタイルをまとめても、もともと別の確率表で表せていた偏りは増えない。統合だけなら理想符号長は同じか長くなり、表の削減分と競合する。[既存の上限計算](../2026-12-24-compression-directions/01-lossless.md#現在の290-mbの内訳)では全3系列の頻度表・開始状態等をすべて合わせても最大352,350 B。

### 並べ替えを元に戻す費用

[入出力は各102,400行×1,280列](../2026-12-22-sarashina-fmatrix/0.5b/matrices.json#L1-L77)。下表は片方の表について、逆順列を1方向だけ固定長で格納した算術例。変換が既知で一意に定まる場合は順列表を省ける。数値は順列の最小符号長を表さない。

| 対応を保存する範囲 | 1件の幅と個数 | 片方の表の付加量 |
|---|---:|---:|
| 語彙全体で自由に行を交換 | 17ビット × 102,400 | 217,600 B |
| 各4,096行のタイル内に限定 | 12ビット × 102,400 | 153,600 B |
| 全行共通の列の順列 | 11ビット × 1,280 | 1,760 B |
| 32列の塊40個の順列を全行で共用 | 6ビット × 40 | 30 B |
| 同じ40個を行ごとに別の順で並べる | 6ビット × 40 × 102,400 | 3,072,000 B |

タイル内の行交換だけでも1係数当たり `12 / 1,280 = 0.009375` ビット。列を交換する場合も、量子化後のコードを元の倍率と結び直せる必要がある。順序変更後にグループ最大値を計算し直すと、可逆な並べ替えの範囲を越える。

[Lemireらの式](https://arxiv.org/pdf/1207.2189#page=5)では、各列を縦に読んだ同値の連続区間の総数は「列数＋隣接行のハミング距離の和」。似た行を隣に置くと変化点の数が減る仕組みを説明できる。4ビット列では変化した位置に加えて新しい値も要るため、この和の最小化とファイル長の最小化は一致しない。

[Koike-AkinoのQwen3の部分比較](https://arxiv.org/pdf/2611.07233#page=5)はSwiGLUの連続32チャネルをチャネル順に書き、8通りのランダムな共有置換でZstandardのサイズが18〜92 B縮んだ。元の順番まで戻すために32個の番号を各5ビットで付け足す例では20 Bかかる。論文は関数の保存を扱い、ここで追加した20 Bは比較用の換算。Zstandardの部分列一致は現行rANSの頻度表にはない。

## 2　何を親にすると予測できたか

同じタイルで、復号済みの親コードを P、子を C、可逆な差分を D とする。P ごとに C と D が一対一なら `H(D|P) = H(C|P)`。親を条件に使わず差分だけを一つの頻度表で持つ場合の理想的な利益は次の通り。

> H(C) − H(D) ＝ I(C; P) − I(D; P)

I は相互情報量。右辺では、親から子について分かる量から、差分に残る親との依存分を引いている。独立な親なら差分化だけで理想符号長は短くならない。子を見て親を選ぶ場合には、復号側が同じ親を特定する情報も要る。

[現行のコード](../2026-12-22-sarashina-fmatrix/src/projection.go#L60-L89)は整数 −7〜7 に8を足した1〜15。通常の引き算では差分が −14〜14 の29通りあり、固定長なら5ビット。差を15で割った余りなら15通りで、親に加えて1〜15に戻せる。4ビット同士のXORも可逆で0〜15の16通り。いずれも一致時はゼロになるが、それ以外の分布は異なる。最大値が違う親から整数だけをコピーする場合も、子の最大値は別に復元する。

| 親の候補 | 原典で分かったこと | 現行との違い |
|---|---|---|
| 入力表と出力表の同じ語彙ID | [Lopardoら、表1のIdentity列](https://arxiv.org/pdf/2603.26663#page=4)で、重みを共有しない入出力表の対応行の平均コサイン類似度はOLMo-1B-0724が0.012、Pythia-2.8Bが−0.001 | 同じIDなら親番号を省ける一方、ベクトルの近さは自明でない。他モデルの平均コサイン類似度からSarashinaの整数コードの一致率や相互情報量は分からない |
| 語彙表の中で語を構成する部分語 | [Herrera、付録A表5](https://teamide.dev/research/papers/ingot.pdf#page=22)のQwen3.8-27BのBF16で、BPEの結合木を使った正味の節約は入力0.011、出力0.065ビット/係数。出力はID 65,536未満に限定。[本体の圧縮結果](https://teamide.dev/research/papers/ingot.pdf#page=7)では両表にこの方式を使っていない | [本機の語彙はSentencePiece Unigram](../../ja/sarashina/src/text.rs#L1-L5)。BPEの結合履歴は前提にできない。文字列の分解で候補を一意に指定できるか、選択番号が必要かで費用が変わる |
| 隣の層の同じ行・列 | [Rothsteinら、第6節・図5](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=8)で、Qwen2.5-0.5B/1.5Bの同じ役割・形の隣接BF16行列250組の相関係数の中央値は＋0.0004。[Herrera、表4](https://teamide.dev/research/papers/ingot.pdf#page=21)でも同じ位置の前層を使うと符号長が増えた | 分布や形が近いことだけでは個々の値を予測できない。単純な同位置の線形予測に対する反例 |
| 同じ行列で復号済みの行、または別の層から選んだ行・列 | [Herrera、表5](https://teamide.dev/research/papers/ingot.pdf#page=22)のQwen3.8-27BのBF16第36層で、先行テンソルから選んだ親による正味の節約はgateで0.033、upで0.025ビット/係数。[第35層のqの探索](https://teamide.dev/research/papers/ingot.pdf#page=7)では最良の親の91%が同じ行列内の先行行 | [Ingot Mode 7](https://raw.githubusercontent.com/dcherrera/Foundry/main/ingot/FORMAT.md)は1単位最大8参照で、予測値を確率表選択に使い、元のBF16を符号化する。Q4の単純な引き算や実機の短縮量を示す数値ではない |

同じ[表4](https://teamide.dev/research/papers/ingot.pdf#page=21)で、重みを画像のように見て順序情報込みで並べ替えた場合、4テンソル中1件は0.013、他は0.004ビット/係数以下の節約で、二次元の近傍予測MEDは増加した。層内の特定の対応が効く場合と、タイルの物理的な隣接を利用する場合を分けて読める。

## 3　旧FMatrixの記録から分かる辞書の範囲

[旧0.5Bの集計](../2026-12-22-sarashina-fmatrix.md#重複と疎性の結果)は全行列で倍率を32個ごとに付けたQ4Pair32。重複は[同一行列・同一列位置で2回目以降のコピーを数える](../2026-12-22-sarashina-fmatrix/src/stats.go#L134-L150)。[親参照](../2026-12-22-sarashina-fmatrix/src/patch.go#L61-L146)はタイル内に限定し、直前行と8コードずつ4区間のハッシュ候補を比較。符号反転・最大値の差し替え・部分修正も含むため、重複の統計と採用件数は一致しない。

| 旧Q4Pair32の対象 | 最大値込みの重複行 | 整数のみの重複群 | 最大値込みの重複群 | マスク版から親参照で減った量 |
|---|---:|---:|---:|---:|
| 入力表 | 112 | 6,302 | 4,954 | 55,158 B |
| 出力表 | 112 | 9,890 | 5,761 | 54,985 B |
| 中間168行列 | 0 | 303 | 29 | 2,222 B |
| 170行列全体 | 224 | 16,495 | 10,744 | 112,365 B |

出典は[語彙表別の保存値](../2026-12-22-sarashina-fmatrix/0.5b/matrices.json#L1-L77)の `MaskBytes − PatchBytes` と[全体の保存値](../2026-12-22-sarashina-fmatrix.md#保存できた重みの長さ)。中間168行列は全体から両表を引いた値。親参照の削減分の約98.0%が両語彙表にある。

さらに、[行の重複判定](../2026-12-22-sarashina-fmatrix/src/stats.go#L41-L58)は全コードと全最大値を含む。重複行を1本除くごとに、同じ列位置の重複群が `1,280 / 32 = 40` 個減る。従って、**全10,744群のうち8,960群（83.4%）は既に224本の重複行で説明でき、行を除いて残るのは1,784群**。行辞書と群辞書の重複を別々の利益として足せない。全10,744群を密な18 Bから仮に0 Bまで省けても193,392 B。これは旧形式で同一位置の完全一致だけを数えた規模で、列位置を横断する辞書や近似一致＋完全な補正の上限ではない。

### どの4ビット表と比べるか

- [原版FMatrixのPatchLeft](https://github.com/ieee0824/fmatrix/blob/b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77/patchleft.go)は代表への参照と厳密な補正を持つ。[Sarashinaの原版比較](../2026-12-22-sarashina-fmatrix.md#重複と疎性の結果)では整数をFP32で表現して判定し、全タイルが密に戻った。Patch16まで進んだ例はない。
- [独自の旧SFM1](../2026-12-22-sarashina-fmatrix.md#保存できた重みの長さ)は、同じQ4Pair32で密な最大値込み446,206,349 B、ゼロマスク可443,981,932 B、さらに親参照可443,869,567 B。整数・最大値に直接rANSを使った別方式は378,971,981 B。後者に親参照を重ねた結果はこの比較にはない。
- [別の100Mモデル](../2026-12-22-hundred-rowpatch.md#4-まとめ)では密Q4の54,065,616 Bが行差分で20,661,196 Bに縮んだ。複製履歴から親子が既知で、基底の1段下に子を置けた条件。同じ報告のFW50では群差分15,475,876 Bに対し行差分16,930,316 Bに増えた。

現行SFM2では[入力表の最初のタイルは64個ごと、残り24枚は行ごと](../2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.csv#L2-L26)、[出力表は32〜768個ごと](../2026-12-22-sarashina-mixed/results/plans/iso-direct-vocab.csv#L267-L291)。量子化の刻みが変わるので、旧形式の重複数をそのまま当てはめられない。

## 4　小辞書と補正の費用

[旧Patchの書式](../2026-12-22-sarashina-fmatrix/src/patch.go#L113-L154)では32個の整数と最大値を丸ごとコピーする場合、タグ2 B＋親行番号2 B。変更が k 個あれば位置マスク4 B＋置換値 `⌈k/2⌉` B、最大値が違えばさらに2 B。変更1個で同倍率なら9 B、別倍率なら11 B。密な18 Bより短くても、[現行の配分](../2026-12-24-compression-directions/comparison.md#L11-L19)から換算した32係数当たりの平均は入力約7.60 B、出力約10.76 B、中間約12.95 B。これらは最大値と表を含む領域平均で、特定の32個に割り当てられた実バイト数ではない。

疎な修正では、位置の書式も効く。32箇所中1個だけ変更と分かっていれば位置は5ビット、2個なら496通りで9ビット。固定32ビットマスクとの差が出る半面、変更個数や書式の指定と新しい値は別に必要。全行列の32係数ごとに選択フラグを生で1ビット置くだけで `24,780,800 / 8 = 3,097,600` B。旧Patchは既存の最大値の予約領域をタグに使っており、この費用を全群に払った方式ではない。

[HardCompressの可逆な辞書例](https://www.isqed.org/English/Archives/2021/ISQED_2021_Papers/pdf/4A-3-208.pdf#page=2)は一致時に番号、不一致時に元の値、どちらにも識別ビットを置く。その原理を8コードの部分列に当てはめた仮の内訳は次の通り。

| 例に置く条件 | 費用 |
|---|---:|
| 1タイル当たり256項目、各項目8コードを4ビットで保持 | 辞書本体1,024 B |
| 4,096×1,280係数を8個単位にし、各単位に生の1ビット | 識別だけで81,920 B |
| 辞書の各一致 | 8ビットの番号。不一致は従来の符号で保持 |

この仮定で一致した部分列の元の符号長を `Lᵢ` ビットとすると、他の系列や確率表を一切変えない概算でも `Σ( Lᵢ − 8 ) > 663,552` ビットが必要。頻出するゼロ列は既にrANSでも短く、単純な一致率だけで採算は決まらない。[Rothsteinらの表7](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=7)でも、GGUFのQ4_K 530テンソルでzstd-19の圧縮比は1.040倍、112,640 Bの学習辞書を計上した条件は0.998倍に下がった。辞書の構成自体は上の算術例と異なる。

## 5　整数列をビット面に分ける場合

4ビットを B₀〜B₃ に分けて面ごとに独立の確率表で書くと、同じ標本の理想符号長は `Σ H(Bᵢ) ≥ H(B₀,…,B₃) = H(C)`。現行の15値の表は同じコード内のビット同士の依存も暗黙に表現する。上位ビットを条件に下位ビットを順に書くと、理想的には元の同時エントロピーに戻る。さらに短くなる根拠は、**複数の係数にまたがって連続する面や予測可能な変化**など、1係数の表からは見えない構造にある。

- [Bitshuffle第4.2節](https://arxiv.org/pdf/1503.00638#page=7)と[公開実装](https://github.com/kiyo-masui/bitshuffle/blob/master/src/bitshuffle.c#L33-L79)は小ブロックのビット行列を転置してLZ4へ渡す。1バイトに隣接8値の同じ桁を集めるため、短い相関は長い同一バイト列になりにくい。ここで使えるのは可逆な転置部分。電波観測データの精度削減は対象外。
- [EBPCの図1](https://arxiv.org/pdf/1908.11645#page=3)は先頭語と隣接差分を分離し、差分をビット面にして隣り合う面のXOR等を符号化する。SFM2の符号では−1→0は `0111→1000` で4桁とも変化し、0→1は `1000→1001` で1桁だけ。数値差、コードのXOR、差分後の面間XORは別の量を捉える。
- [XNCの公開変換](https://github.com/IDSL-SeoulTech/XNC/blob/main/xnc_data_transform.py)はFP16埋め込みを32個の数値ずつ区切り、隣接する数値のXORと上位桁の条件付き反転を使う。[著者のビット数集計](https://github.com/IDSL-SeoulTech/XNC/blob/main/xnc_comp_result.py)は9・12・16ビットの3種類に値ごとと塊ごとの識別ビットを加える。[報告の平均1.34倍](https://pure.seoultech.ac.kr/en/publications/xnc-xor-and-not-based-lossless-compression-for-optimizing-unquant/)は4ビット化モデルでもFP16で残した埋め込みが対象。現行の4ビット整数にはこの指数部がない。
- [Heilper・Singer、第4.4節](https://arxiv.org/pdf/2508.19263#page=12)のFP4では、連続4値から各2桁を束ねてバイトにしても有用な短縮は得られなかった。[Q4_Kの表7](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf#page=7)ではzstd-19の1.040倍が面分解後1.043倍。圧縮後同士では `1 − 1.040/1.043 ≈ 0.29%` の縮小。FP4もQ4_Kも現行の対称整数＋静的rANSとは異なる。

## 6　16行ごとの途中読みと参照の連鎖

[開発版の埋め込み索引](../../ja/sarashina/src/embed_index.rs#L1-L38)は各タイルの各系列で16行ごとに位置とrANS状態を保持し、先頭から最大15行を読み飛ばす。[索引の数値部分](../../ja/sarashina/src/sfm.rs#L62-L71)は `25 × 3 × (4 ＋ 256 × 8) = 153,900` Bで、モデルとは別。整数を4本のビット面に分け各面が同じ大きさの独立した再開索引を持つなら、最大値2本と合わせて6本となり、307,800 Bになる。面をまとめて区切ればこの倍増は必須ではない。

直前行の差分を参照する場合、再開時にrANS状態だけがあっても親行は再現できない。片方の語彙表の各16行区間に親1行分の整数を固定長で別置きする例では、最大値を除いても `6,400 × 1,280 × 4 / 8 = 4,096,000` B。区間先頭を親なしで書けばこの複製費用を避けられるが、区間をまたぐ類似性は使えず、区間内は必要な親も復元する。列方向の走査で1行を多数の離れた場所に分散すると、同じ索引で1行を切り出せなくなる。

[WebGraphの実装](https://github.com/vigna/webgraph/blob/master/src/it/unimi/dsi/webgraph/BVGraph.java#L431-L441)は後方参照の窓幅と連鎖段数を別に管理する。既定は7と3。直前の1行しか参照しなくても参照が連なると先頭まで遡り得るからだ。[CBMの二値隣接行列](https://arxiv.org/pdf/2409.02208#page=8)では、近い行を木にして差分を表すとCSR比でcoPapersCiteseerは9.8倍に圧縮できた一方、CoraとPubMedでは参照関係の負担が残り、ほぼ改善しないか悪化した。二値では異なる位置が分かれば値が定まる。15値の整数には置換値も必要となる。

[本機の読み方](../../ja/sarashina/README.md#290-mbにした方法)には、タイルを順次復元する経路と起動時にGPU向けに展開する経路がある。別の層や入力表を親にすると、対象タイルを読む時点で親の再読または保持が必要になる。保存容量の短縮、展開後の常駐量、1語ずつ引く際の復号量は別々に変わり得る。

## 一次資料

| 一次資料（原題リンク） | 確認箇所 | 何の根拠か |
|---|---|---|
| [ryg_rans](https://github.com/rygorous/ryg_rans/blob/master/rans_byte.h) | RansEncRenorm、RansEncPut、RansEncFlush | 頻度表が同じでも状態と出力位置は順序に依存 |
| [Reordering Rows for Better Compression: Beyond the Lexicographic Order](https://arxiv.org/pdf/1207.2189) | 第3.1節 | ハミング距離と連続区間数 |
| [Neural Compression over Equivalence Classes: Exact Gauges and Functional Rate–Distortion](https://arxiv.org/pdf/2611.07233) | 第4.1節、Qwen3の32チャネル | 部分列を利用する圧縮器での置換効果 |
| [Weight Tying Biases Token Embeddings Towards the Output Space](https://arxiv.org/pdf/2603.26663) | 第4.1節、表1 Identity | 同じ語彙IDの入出力ベクトルの直接比較 |
| [What Is Left in Trained LLM Weights?](https://teamide.dev/research/papers/ingot.pdf) | 技術報告第5節、付録A表4・5 | 語彙の結合木、並べ替え、隣接層と選択した親の差 |
| [Ingot FORMAT.md](https://github.com/dcherrera/Foundry/blob/main/ingot/FORMAT.md) | Mode 3 Row access、Mode 7 match | 行単位の再開、親の参照方向と個数 |
| [Practical Limits of Lossless Compression for bf16 Transformer LLM Weights, with Companion Measurements on Q4_K Tensors in GGUF Q4_K_M Files](https://ijcaonline.org/archives/volume187/number120/rotem-ijca-2026-a71cdd2650e6.pdf) | 表7、第6節、図5 | 辞書込みの費用、ビット面の差、隣接層での反例 |
| [fmatrix — PatchLeft](https://github.com/ieee0824/fmatrix/blob/b52ba87bd58a292bbc0e4b27ebf63a4f06c95a77/patchleft.go) | PackPatchLeft、Unpack | 原版の参照幅と補正、独自のQ4版との区別 |
| [HardCompress: A Novel Hardware-based Low-power Compression Scheme for DNN Accelerators](https://www.isqed.org/English/Archives/2021/ISQED_2021_Papers/pdf/4A-3-208.pdf) | 2〜3ページ、Illustrative Exampleの可逆部分 | 辞書の一致と不一致を区別する費用 |
| [A compression scheme for radio data in high performance computing](https://arxiv.org/pdf/1503.00638) | 第4.2節、[Bitshuffle実装](https://github.com/kiyo-masui/bitshuffle/blob/master/src/bitshuffle.c) | ビット転置とLZ4の役割 |
| [EBPC: Extended Bit-Plane Compression for Deep Neural Network Inference and Training Accelerators](https://arxiv.org/pdf/1908.11645) | 図1 | 隣接差分を面に分けた後のXOR |
| [XNC: XOR and NOT-Based Lossless Compression for Optimizing Unquantized Embedding Layers in Large Language Models](https://doi.org/10.1109/ISCAS56072.2025.11043916) | 著者所属機関の抄録、[公開実装](https://github.com/IDSL-SeoulTech/XNC)の変換と符号長計算 | FP16の埋め込みで成立する桁の省略条件 |
| [Lossless Compression of Neural Network Components: Weights, Checkpoints, and K/V Caches in Low-Precision Formats](https://arxiv.org/pdf/2508.19263) | 第3.4・4.4節 | FP4の桁を束ねても短縮できなかった例 |
| [WebGraph — BVGraph.java](https://github.com/vigna/webgraph/blob/master/src/it/unimi/dsi/webgraph/BVGraph.java) | 格納形式、DEFAULT_WINDOW_SIZE、DEFAULT_MAX_REF_COUNT | 後方参照の範囲と段数を別に制限 |
| [Accelerating Graph Neural Networks with a Novel Matrix Compression Format](https://arxiv.org/pdf/2409.02208) | 第2節、第3.3節、図1 | 行間の差分を木で表す方法と参照費用が勝つ例 |
