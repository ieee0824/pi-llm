# Pi Zero WでQwenの生成速度を実測する

[研究記録](../2026-12-26-qwen-15tps-plan.md)に仮説、先行研究、判定基準、失敗した候補を含む経過を時刻順にまとめた。対象は初代Pi Zero W、Qwen2.5-Coder-0.5B-Instruct、QW41 C、4bit重み、4,096位置、1系列。QEMUでは実機のGPU速度を測れない。

## 12問での確認結果

**Pi Zero Wの継続生成は反復補正ありで11.865→12.906、なしで12.550→13.657トークン/秒。** 採用版は[調整版の起動手順](../../ja/sarashina/QWEN.md#計算結果を保って生成を速くする実験版)にある `qwen-trio-tuned`（実験名joinadd、CRC32 `a4827d68`）。[旧版と調整版の識別情報](tables/frozen.tsv)は8問での選定後、確認12問を実行する前に固定した。速度の目標は両設定で15。4巡とも全体では届かなかった。

| [未使用12問](heldout.txt) | 補正なし（A） | 補正あり（D） |
|---|---:|---:|
| 旧→新、コード6問（トークン/秒） | 12.440→13.529 | 12.046→13.095 |
| 旧→新、説明6問（同） | 12.671→13.799 | 11.673→12.704 |
| 旧→新、初回平均（秒） | 4.791→4.783 | 4.790→4.783 |
| 旧→新、入力処理を含む速度（トークン/秒） | 10.002→10.693 | 9.571→10.237 |
| 継続時間の短縮率 | 8.11% | 8.06% |
| 速度差の95%区間（トークン/秒） | +1.070〜+1.148 | +1.019〜+1.064 |
| 旧と新で共通の4個組の重複率 | 35.31% | 17.52% |

[全192回答](tables/final.tsv)で、同じ設定の旧版と調整版の確定ID、上位2候補の得点とID、EOS、本文を照合して一致した。[設定別・分野別の集計](tables/final-confirm.tsv)の `all` は各設定で全12問×4巡、`code` はCとGo、`explanation` はプログラミングと計算機に関する説明。[質問別と1問除外時](tables/final-questions.tsv)の `qNN` は各問の4巡合計、`exceptNN` はその1問を除外した残り11問。[95%区間](tables/final-intervals.tsv)は4巡をまとめ、コードと説明の各6問を旧版・調整版の対で10,000回再抽出した。計測したPiは1台。

**先読みの成功区間と全体を区別する。** [補正ありで2個同時に確定した区間](tables/final-cadence.tsv)は16.11トークン/秒、1個だけ確定した回は106.80 ms/個だった。後者には提案しなかった回と提案を外した回が両方入る。[旧新版の時間差](tables/final-gains.tsv)のうち `cost_effect_ms` は全層計算1回当たりの時間による分、`count_effect_ms` は全層を計算する回数による分。今回の採用版は後者が0で、全層を通る時間が短くなった。

[反復率とループ](tables/final-repetitions.tsv)は1問を1回だけ数え、`full` はEOSを除いた全文、`common` は補正あり・なしの短い方までを集計した。[速度と反復を設問ごとに並べた補助表](tables/final-details.tsv)は1巡目を見た後で追加した。Aの10問目は4巡とも15以上だったが、4個組の重複率は81.03%だった。Dでは全問15未満。単独の最速値から平均速度を見積もるのは難しい。

[起動時の計測](tables/final-startup.tsv)では、ファームウェアのロードと索引作成の合計が約1.48秒増えた。`break_even_answers` はこの差を平均の回答時間短縮で回収するのに要る回答数。Macの計時 `update_s` はRAMへ起動イメージを再送し、重みを再利用したときの時間で、上記2区間と一部が重なる。

[長文の補助試験](tables/long-windows.tsv)では上限を512にしたが、2問ともモデルが先に生成を終えた。長さは337個と276個で、257個目以降の継続速度は2問を合わせて11.531→12.695トークン/秒。512個目での速度は分からない。

**先読みだけで15に届くか。** [別の4問で測った補正ありの時間](tables/metering-prices.tsv)は、提案なしで1個100.42 ms、外れで1個124.15 ms、成功で2個124.13 ms。Macで正しい候補を後から選ぶと仮定しても、現行候補の範囲では[開発4問で13.85](tables/metering-routes-dev.tsv)、[前回8問で14.43](tables/metering-routes-check1.tsv)トークン/秒という試算だった。該当行は `D / oracle-original / all`。選択肢ごとの上限の解釈と、候補を増やした場合は[単価を使った試算](../2026-12-26-qwen-15tps-plan.md#単発と先読みの成否を分けるh30)にまとめた。

## 何が同じで、何を変えたか

| 記号 | 内容 |
|---|---|
| A | 先読みあり、反復ペナルティなし |
| D | 先読みあり、出力中の直近3個に続く同じ4個組に1.20倍の反復ペナルティ |
| old | 前回の[反復対策版](../2026-12-25-qwen-trio-penalty/README.md)。測定対照のCRC32は `616d01b8` |
| profile | 所要時間の内訳だけを加えた診断版 |
| G1 | GPUに渡す仕事をつなぐ。down、gate、両方のchain |
| G2 | 仮の2位置目のペナルティ対象の準備をGPUの処理中に行うmask |
| R1 | 補正対象の提案を休むskip、別の候補へ移るnext |
| R2 | 実機の費用で判定の境界を変えるprice、次点と末尾一致の候補も追加するwide |
| aux | gate受取、入力の先読み、キャッシュ、射影、積と転送、Attention、語彙を切り分ける |
| lanes、scans | 1位置の命令と読出し順、候補の集計 |
| prefix | downの端数を計算する間に、空いた4基で主部の最初の8、12、16群を計算 |
| hints、touch | ARMの入力・回収・SiLUで、キャッシュに先読みする距離を比較 |
| cluster | 1、2、3、4、6、12基ごとにgate・upの読出し順に重みを並べ直す。RAM内で可逆 |
| vocab | 語彙の全探索・候補の再採点で読み取り専用の重みへの経路を変える |
| cover | 2・3ヘッドのAttentionでVの後半も直前の時刻から読み始める |
| lex | 先頭149,760語だけRAM上で並べ替えて候補の読み飛ばしを減らす。lexreadは再採点の読出し経路も変更 |
| duplex2 | 先読みの2位置でgateとupの重みを2系統から1本交互または4本ずつ要求 |
| sums | 正規化の二乗和を列ごとに同順のまま、独立な2列の命令だけ交互に並べる |
| order | 同じ2位置のAttentionを、3ヘッド先、2ヘッド先、同じKV順で投入 |
| stream | 2位置のdownのうち最後の128行を計算中に、次の入力を先読み |
| prefixmore、solo | downの主部の前倒し量を変更。前者は2位置、後者は1位置 |
| fringe | 1位置の端数にも、入力の読み出しと積和を重ねる命令列を適用 |
| tune | 積の転送で一度に処理する要素数だけを変更 |
| range | 検査付きコピーと積の先読み距離を、末尾の境界を確認しながら変える |
| peel | gateの最初の1,536行か3,072行をARMが処理中に、GPUで残りを計算 |
| cascade | gateを1,536＋3,072行、upを3,072＋1,536行に分けて、出力の回収と次の計算を重ねる |
| residual | 出力射影Oとdownの結果を受け取るときに、有限値検査と残差加算をまとめる |
| queues | AttentionのKとVを別のキューで読む。1キューに各2件または各4件まで |
| short | gate・upの分岐を移動して待ちを埋める。ARMの8要素ずつの処理を4回に展開し、2組ずつまとめて書く条件も比較 |
| fan | 1位置のAttentionで14個のヘッドを8、10、12基に配る。2位置は12基のまま |
| bridge | 2位置のAttention出力を検査しながらO射影の入力に直接並べる。先読み有無と回転表の共有も比較 |
| ahead | FFNの単発downで重みの先読みを4件から2系統×4件に増やす。perfの計数で実機比較の要否を判定 |
| packing | 起動時の語彙の並べ替えを4バイト単位、または8行×8語に分けて実行し、lexと同じ重み配置を作る |
| relay | 旧版、4分割（cascade）、先の5施策（mix5）、両方の併用（overfeed）を正順・逆順で再測定 |
| fill | GPUの書き忘れ検出用のNaNを、VFPの16語・32語、または整数レジスタ4語ずつで初期化する |
| panel | 分割したupの各区間で、積を256個ずつ並べるか、レジスタから直接2位置の順に並べる |
| warm | 2位置のFFNで、次に使う入力をもう一方のTMUで1群前から読んでおく |
| rotary | 回転角の表を層間で共有、ヘッドを連続して処理、Attention出力を先読み。各単独と3案の併用 |
| perf | 基準機能のwidth0とmix5のwidth5。V3Dのカウンタを1位置と2位置に分けて集計。速度の採否には使わない |
| traffic | width5と同じ計算で、gate主部の実行中にARMが別領域を読み、GPUとの競合を調べる。幅別・層別に交替。速度の採否には使わない |
| mirror | GPUで読む重みのアドレス数を診断のときだけ12、6、4、3、2、1通りに変える。正常な計算を直後に行って全要素を照合。速度の採否には使わない |
| clocks | 同じ通常の生成の開始、終了、待機の3点でSDRAMの要求値と実測値を別々に照会。0、4294967295は欠測 |
| sweep | gate主部の重みを別のQPUプログラムで読み、行列積を省いてXORで検査。読み出し間隔6条件。物理バスの最大速度を示す値ではない |
| handoff | 通常の4分割で、直前の出力を処理するARM側の仕事をGPU実行中に行うconcurと、GPU完了まで遅らせるserialを比較 |
| poll | GPU完了確認の間に384回の減算を挟むpauseと、通常のwidth5を比較。タイムアウトとUSBの確認は両方で有効 |
| dual | 1位置のgate・upで入力を前処理し、重みの要求を2つのTMUに1件交互または4件ずつ送る。各TMUは最大4件 |
| combined | 開発4問で旧版、機能を切った同時点のplain、4分割のoverfeed、ARMの改善などを加えたstaged3、追加の配置変更を加えたjoinedを比較。最後の1案を引数に指定。transferで選んだpasso2、passadd2、turnadd2に順にjoinpass、joinadd、jointurnが対応 |
| transfer | 直接配置のpasso2、これにOとdownの受取時の加算を足したpassadd2、直接配置の代わりに角度・ヘッド・出力読出しを変えたturnadd2を比較。末尾の2とstaged3はGPUへ送る命令の選択を直した版 |
| combo | 旧版、計算経路の採用候補、先読みの判定だけを変えたprice、両方を合わせた版を前回の8問で比較 |
| metering | 選定した版と、出力時の時刻だけで単発・失敗・成功の時間を分けるmeterを比較。FFN内部にタイマを足さない |
| G / joinadd | 開発4問で残った計算経路。FFNの4分割と端数の処理、ARMとGPU間の受渡し、Attention、語彙探索などを組み合わせたもの |
| R / price | 提案と検証の所要時間を考慮し、先読みを行うか判断するしきい値を変更したもの |
| G＋R / joinaddr | joinaddとpriceの両方を有効にした版。A・Dは反復補正の指定で、この3版のすべてに適用できる |
| rates | 主な行列5種類を読む論理バイト数から、継続生成全体と射影区間だけでの必要速度を計算 |
| impact | 同じ幅のgate主部、または読み出しと検算だけの速度を全射影に当てはめる試算。実測した生成速度はtok_s列のみ |
| budget | mix5と、その時間を幅・成否・区間に分ける追加計測版mixprobeを比較 |
| scale | Macで主部の倍率の符号・指数・仮数を可逆圧縮して復元。実機に適用しない |
| refine / mix5 | 開発4問で選んだ入力準備、積の転送、Attention、FFN単発、候補順位の5つをまとめた版と、単独で最速のinputsを再測定 |
| S、M、P | 1位置だけ進める、2位置の計算で先読みを外す、2個とも確定する場合の時間。最初の2つは1個確定 |

通常の測定では日本語の質問を1件ずつ独立に送り、256個またはEOSで終える。Piの時計で `1,000,000 × Σ(出力数 − 1) / Σdecode_us` を計算する。先頭の1個を除き、出たEOSは数える。短い回答と長い回答の速度を単純平均しない。実時間には質問の符号化、入力処理、語彙索引を作る初期化、USB転送など別の費用もある。

[開発4問](../2026-12-25-qwen-trio-penalty/dev.txt)と[前回の8問](../2026-12-25-qwen-trio-penalty/heldout.txt)を探索に使う。[新規12問](heldout.txt)は実行前に[SHA-256](heldout.sha256)を固定し、候補が決まるまで使わない。学習素材の全体との重なりは未確認。同じ量子化版の同じモード同士で、全位置のID、次点ID、各得点の32bit、EOS、長さ、出力テキストを照合する。これだけでは生成内容の正しさや、元の非量子化モデルとの一致は判定できない。

## 内部のバスが詰まっているかを調べるには

1. GPUで同じ計算を続け、CPU側で読むデータだけを変える。[traffic](tables/traffic-bus.tsv) の `seq64` と `hot64` はどちらも64 KiBを読む。前者は順に新しい領域へ進み、後者はキャッシュに収まる範囲を繰り返す。`lo_pct` と `hi_pct` はGPUの処理時間の増加率の範囲。`tmu_diff_us` は重みなどを要求する装置（TMU）からの返答を待った時間の差を12基平均で換算した値。経過時間と足さない。
2. [mirror](tables/mirror-mirror.tsv) ではGPUが読むアドレスの種類だけを減らす。[sweep](tables/sweep-sweep.tsv) では実際の2,580,480 Bを読み切り、積和の代わりに検算する。どちらも生成結果に使わない診断用。最速の読出しも、このアクセス順での実測であって機器の定格ではない。
3. [計算式](analysis/rates.go)を実際の生成に当てはめる。主な5行列を24層分読むと、1回に `24 × 896 × (3 × 4,864 + 1,152 + 896) × 20 / 32 = 223,641,600 B`。4bitの32個に倍率などを含めて20 B。先読みが当たると同じ読出しで2個進む。[4問での集計](tables/relay-rates.tsv)の `pass=0` が合算。1個当たりのMBを、行列計算に使える時間 `1,000 / 15 − other_ms_step` で割ると必要なGB/sが出る。MBとGBは10進。
4. [通常の並行処理を直列にした試験](tables/handoff-handoff.tsv)では、GPUの実行時間に対し、CPUがどれだけメモリ待ちを増やすかと、並行処理が[回答の時間](tables/handoff.tsv)をどれだけ縮めるかを別々に調べた。[完了照会の頻度](tables/poll-vs-width5.tsv)と[読み出しの振り分け](tables/dual-vs-width5.tsv)は別の変更。どの場合も、区間の短縮だけで採用を決めない。

5. [4分割した主部の試算](tables/handoff-overlap.tsv)で、GPUの命令実行時間と重みを読むだけの時間を照合する。各行の前半は1回当たり。後半の速度は単発と2位置の両方を実測回数で合わせたもの。`both` は両者を完全に重ねた仮定、`free_read` は命令実行だけが残る仮定で、どちらも実機で新たに達成した速度ではない。

[確認12問のD](tables/final-rates.tsv)では、採用版で5行列の処理に1個当たり63.952 ms、そのほかに13.534 msを費やした。1個当たりの重み150.35 MBとそのほかの時間が同じなら、15トークン/秒に必要な行列処理速度は2.351→2.830 GB/s。[全行列をgate主部の速度で処理できた場合](tables/final-impact.tsv)も14.87〜14.90トークン/秒の試算になる。

ここで使った重みの量は、各行列を計算するのに必要な論理量。語彙の探索、KV、書き戻しなどの転送を含むDRAMの実測バイト数や、AXIバスの使用率には変換できない。特に[クロックの実測値](tables/clocks-clocks.tsv)が0のときは要求値を実測値として使わない。

## 保存記録の再集計

リポジトリのルートで実行する。通常の再集計には実機やモデルの重みは不要。元のトークナイザがあるときは2行目の検査で質問から入力IDを作り直し、出力の復号も検算する。

```bash
p=experiments/2026-12-26-qwen-15tps-plan
bash "$p/verify.sh"
bash "$p/verify.sh" --tokenizer
```

[studies.txt](studies.txt)に集計ごとの順序を、[device](device)に実測のログを測定ブロック単位で保存する。各アーカイブにはウォームアップ、実行前後の状態、イメージ情報、質問の順序、全トークンのトレースが入る。トレースが欠けたり重複したりすると集計を止める。結果の表は[tables](tables)にある。表の `pass=0` は各巡を合算した行。

`transfer` と `combined` の選定には[専用の判定](analysis/pick.go)を使う。表の `work_us` はFFN、O、Attention、その他の合計。`eligible` はその段階の条件を満たすこと、`selected` は最速との差と優先順も考慮して残した1案を示す。`transfer` の場合、短縮率が0.20%を超え、対象部分も短くなることが条件に入る。一般の `vs-*` と `decision` は1%か基準のばらつきから決める別の条件を使う。

- [計測負荷](tables/instrument-decision.tsv)、[単発・外れ・成功の費用](tables/prices.tsv)、[FFNの時間内訳](tables/phases.tsv)。並行処理を含むため、GPU実行中にARMで使った時間は待ち時間と区別する。
- [GPUの投入単位](tables/g1.tsv)、[GPUとペナルティ準備の組合せ](tables/gpu-decision.tsv)、[先読みの判定](tables/route-decision.tsv)。表中の短縮率は `100 × (1 − 変更後の時間 / 旧時間)`。
- [残差の加算とAttention出力の移動](tables/transfer-pick.tsv)からpassadd2、次の[5構成](tables/combined-pick.tsv)からjoinaddを選んだ。[旧版を繰り返し起動したときのばらつき](tables/stability.tsv)は、同じ4問に繰り返し答えたときのもの。
- [8問での組合せ](tables/combo.tsv)と[1個当たりの時間差](tables/combo-interaction.tsv)では、Gが計算の改善、Rが先読み判定の変更。`R_saved_ms` は旧版にRを足した場合、`R_after_G_saved_ms` はGにRを足した場合。正は短縮、`interaction_ms` は後者から前者を引いた値。先読みの効果が計算の改善後にどれだけ変わるかが分かる。
- [1個と2個の確定を分けた集計](tables/combined-cadence.tsv)は、確定時刻の差から先読みが当たった区間を復元する。全回答について2個ずつ確定する組の数とファームウェアの採用数を照合。`pair_tok_s` は当たった区間だけの速度、`imputed_tok_s` は隣り合う単発2回をすべて成功に置き換えた試算。生成全体の実測は `tok_s`。
- [Macの試算](tables/routes.tsv)は前回のトークン列に沿って隠れ状態を計算したもの。単価を固定した近似と実機の速度は分けて読む。`oracle` は先の正解を知る仮定で、実行時に選べない。

[5項目の選定表](tables/select.tsv)は、開発4問の[入力・Attentionなど](tables/aux.tsv)、[FFN](tables/lanes.tsv)、[順位計算](tables/scans.tsv)を [select.go](select.go) で計算し直す。区間の集計表（ファイル名の末尾が `-parts.tsv`）で `ms_gate_up` から `ms_misc` までは継続1個当たりのms。後半の `ms_*_search` は最初の1個を含めて検索した位置当たりのmsで、前半の時間と重なる。`build_s` と `load_s` は起動時の値で、回答ごとに加算しない。

## 再実験の準備

[計測機のビルド環境](toolchain.txt)はApple SiliconのMac。ARM1176向けRust部分は`nightly-2026-02-12`を使い、`armv6-none-eabihf`にビルドする。CとアセンブリにはHomebrewのLLVMを使用した。QEMUの試験はARMの制御と出力の検査に限り、速度はPiの記録を使う。

[Qwenのビルド手順](../../ja/sarashina/QWEN.md)でQW41 Cとトークナイザを用意する。重みのファイルは `build/qwen/boot/model.sfm`、元のトークナイザは `build/asm-comparison/qwen-0.5b`。[前回の資産](../2026-12-25-qwen-10tps/assets)をそのまま使い、追加学習はしない。以下は実機を使わない。

### 本試験に必要な2版を作る

実行ログにある `a24f2c2` は、測定に使ったMacで別作業のx64 UEFI対応を含んでいたローカルの履歴。公開用のPi版は `72bf471` から作った。切り分けた直後に採用版の5バイトが異なったため、Rustがエラー表示用に記録する `net.rs` の行番号を調べた。処理順とバッファの受け渡しを説明するコメントを加えて行位置をそろえた後、採用版と計測版をそれぞれ再ビルドし、どちらも実機で使用した起動ファイルと全バイト一致した。重みの一致は別途SHA-256で確認した。

関連する[FFNの調査](../2026-12-26-ffn-literature.md)のうち、個別の探索用スクリプトにはPythonを使ったものがある。配布用ビルド、実機での対話、この実験の保存ログの集計には不要。[1位置の試験](../2026-12-26-ffn-single.md)のビルドとQEMUの起動記録では、Mac固有のディレクトリ名を省いた。

旧版のビルドにはコミット `72bf47123e6591980cf5e09653aeb22ab6bf0c06` の履歴が必要。Macで起動イメージ、実験用と配布用の一致、QEMUの短文を検査する。`sim.sh` が今回生成するログは `build/` に置かれる。

```bash
set -euo pipefail
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
make build/pillm qwen-trio-tuned
bash "$p/analyze.sh"
bash "$p/control.sh"
bash "$p/build.sh" joinadd
cmp "$b/joinadd/boot/kernel.img" build/qwen-trio-tuned/boot/kernel.img
awk -F '\t' 'NR>1 {print $4"  build/qwen-goal/"$1"/boot/kernel.img"}' "$p/tables/frozen.tsv" | shasum -a 256 -c -
for v in old joinadd; do
    bash "$p/image.sh" "$v"
    bash "$p/sim.sh" "$v"
done
```

単価の診断も行う場合に限り、`bash "$p/build.sh" meter` と `bash "$p/sim.sh" meter` を追加する。診断用の起動イメージは配布用と分けておく。

### 開発中に試した変更を個別に確認する

以下は検査の例。各変更が必要とするビルドと実行順は[実験記録](../2026-12-26-qwen-15tps-plan.md#5-実行ログ)を参照。

```bash
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
bash "$p/analyze.sh"
bash "$p/control.sh"
bash "$p/build.sh" price
bash "$p/image.sh" old price
bash "$p/sim.sh" price
bash "$p/boundary.sh"
bash "$p/bus.sh"   # bus版の生成後。QEMUでアドレス、集計とタイマーを検査し、ARM命令列を照合
bash "$p/mirror-test.sh"   # mirror版の生成後。実際の読出し先の変更と照合を模擬した行列出力で確認
bash "$p/sweep-check.sh"   # 専用のVC4コードを再アセンブルし、全読出しと検査結果を再生
bash "$p/bus.sh" sweep     # ARMで同じアドレス指定と検算を確認
bash "$p/handoff-test.sh"  # concur・serialの生成後、処理順、回数、失敗時の分岐を確認
bash "$p/bank.sh"
bash "$p/scores.sh"
bash "$p/router-check.sh"
```

[control.sh](control.sh)は以前のコミットを別ディレクトリに展開し、旧版のSHA-256を照合する。[build.sh](build.sh)の引数は各実験に対応する。結果は `build/qwen-goal/名前/boot/kernel.img`。重みと既存の `build/qwen-trio-penalty` には書き込まない。QEMU上の速度は採用判定に使わず、[短文](sim)の検査ではA・Dで同じ選択と得点になることを確認する。[router-check.sh](router-check.sh)はMacで中間状態を再計算する。`--cached` を付けた場合は中間状態を再利用し、入力IDと正解列は再照合する。

VC4の命令列は[再組立](assemble.sh)と[Goインタプリタによる再生](replay.sh)を分ける。前者にはvc4asmのバイナリとincludeが必要。後者はGPUを使わず、既存と同じ数値順になるか、全レーンが所定のアドレスだけを参照するかを検査する。USBや電気的な安定性を再現する試験ではない。

```bash
bash "$p/assemble.sh"
bash "$p/dispatch.sh" bounded
bash "$p/dispatch.sh" storearm
for mode in entriesold entries entriesorder entrieslex; do bash "$p/dispatch.sh" "$mode";done
for mode in relayjobs1old relayjobs2old relayjobs1 relayjobs2; do bash "$p/dispatch.sh" "$mode";done
for task in chain project head condense duplex duplex2 dual prefix prefixmore solo cluster lex stream peel ahead8 warm; do bash "$p/replay.sh" "$task"; done
for task in mix5 mix5-feed lines lex lexread order1 order2 order3 fan10 fan12 bridge bridgepld hint32 hint64 peel cascade overfeed ahead8 mix8 spanwarm linewarm downwarm matwarm dual1 dual4; do bash "$p/dispatch.sh" "$task"; done
bash "$p/sums.sh"
bash "$p/quad.sh" old shortback leadback four paired unrolled mix5 shortmix
for task in chain project inputs clean feed tile head condense stripe1 stripe2 stripe1p stripe2p \
    prefix8 prefix12 prefix16 cluster12 cluster1 cluster2 cluster3 cluster4 cluster6 rankread pickread vocabread; do
    bash "$p/dispatch.sh" "$task"
done
bash "$p/stable.sh"
bash "$p/bank.sh"
bash "$p/bank.sh" --peel
bash "$p/bank.sh" --cascade
for task in relayp8 relayp28 relays12 relays28 relaybothp relayboths; do
    bash "$p/dispatch.sh" "$task"
done
bash "$p/build.sh" overfeed
for task in fill16 fill32 fillarm;do
    bash "$p/build.sh" "$task"
    bash "$p/dispatch.sh" "$task"
done
bash "$p/fill-code.sh" | cmp - "$p/tables/fill-code.tsv"
for task in panel256 panelreg; do
    bash "$p/build.sh" "$task"
    bash "$p/dispatch.sh" "$task"
done
bash "$p/bank.sh" --panel
bash "$p/panel-code.sh" | cmp - "$p/tables/panel-code.tsv"
bash "$p/bank.sh" --residual
bash "$p/bank.sh" --transfer
bash "$p/bank.sh" --rotary
go test -buildvcs=false "$p"/scale/*.go
go run -buildvcs=false "$p/scale/main.go" build/qwen/boot/model.sfm | cmp - "$p/tables/scale.tsv"
bash "$p/scores.sh"
for task in hints touch range tune; do
    while read -r name rest; do
        if [[ $name != old && $name != banks ]]; then bash "$p/build.sh" "$name"; fi
    done < <(bash "$p/plans.sh" "$task")
done
bash "$p/hint-check.sh"
bash "$p/hint-check.sh" range
bash "$p/bank.sh" --hints
for name in cluster12 cluster1 cluster2 cluster3 cluster4 cluster6 lex lexread lexwords lextile; do
    bash "$p/build.sh" "$name"
    SARA_ASSETS="$PWD/$b/work/assets" QWEN_VERIFY_MODEL="$PWD/build/qwen/boot/model.sfm" \
        cargo test --locked --offline --manifest-path ja/sarashina/Cargo.toml \
        --features "$(cat "$b/$name/features.txt")" --target-dir "$b/host"
done
```

起動の比較は、初期化が重複しないよう最終12問のブロックごとにRAM版を起動し直す。`-mode startup` は、モデル検証・配置変換などの `load_us` と別途計時する検索表の組み立て `search_build_us` を1起動分ずつ平均する。再接続やファイル転送は含めない。`break_even_answers` は同じ質問構成で起動費の増分を回収するまでの回答数で、入力を含めた1回答の平均時間差から求める。回収できない場合は `NA`。

末尾の `old_update_s` と `new_update_s` はMacで計ったイメージ更新全体の時間。直前のイメージが配置を戻す作業にも左右される。上記の起動費と重複するため、別々に読む。最終試験では `boot.log` に起動イメージの全バイト転送、重みの再利用、新しいCRCの起動状態、時間を記録する。

## GPUの命令を選ぶ検査

単発用と2位置用を同時に入れた最初の版では、個別の命令の再生とCPU版の出力照合に通っても、[実機で単発の起動検査に失敗した](interrupted/transfer1-passo.tar.gz)。後に通る2位置用の分岐が、前の分岐で選んだ単発用の命令を上書きしていた。[追加試験](entries.c)では実際の `q_start` を実行し、GPUのレジスタへの書込みだけをRAMに置き換える。8種類の投入で88組の入力番地・命令番地を調べる。`entriesold` は上書きをテスト用コピーの中だけで再現し、間違った命令番地の検出を確認する。失敗時と同じ問題を含む旧イメージは実機用スクリプトで除外する。

[24層の入力準備を通した試験](entries-handoff.log)では、単発用と2位置用の両方を有効にし、単発は12群、2位置は18群を前倒しする。各層の入力を処理するたびに、GPUに渡す入力・命令の番地と順番を検査する。`relayjobs1old`、`relayjobs2old` は上書きが起きる場合の単発と2位置。前者だけで番地の相違を検出する。QEMUでは完了通知と計算結果をテスト側から返す。

## ARMの投入からVC4の出力まで照合する

H3eとその組合せを作成した後、以下で[ARMの命令投入](snapshot.c)と[GPU命令の再生](snapshot_test.go)をつなげる。MacとQEMUだけで実行できる。`snapshotold` は試験専用のコピーにだけ古い上書きを戻す。これらのELFは実機へ送らない。

```bash
for v in staged3 passo2 passadd2 turnadd2 joinpass joinpassr joinadd joinaddr jointurn jointurnr; do
    bash "$p/build.sh" "$v"
done
bash "$p/dispatch.sh" snapshotold
bash "$p/dispatch.sh" snapshot
bash "$p/replay.sh" snapshot
bash "$p/sessions.sh" # 6種類の組合せで対話、EOS、上限拒否、入力の再利用を照合
```

ARMが書いた実行番地にある6種類の機械語と、各イメージに入っている機械語を照合する。次にARMの指定した入力番地、整形後の入力、重みの配置を使って各レーンで命令を再生する。1回目の計算で得た途中の和を2回目の読出しに使う。ARM側では2回目の命令を収録するためだけに有限値を仮置きする。仮の値は再生処理に渡さない。タイミング、キャッシュ、12基の同時実行はこの検査の対象外。

## リンク後の命令列を比較する

個別に確認した命令列が組合せ後にも選ばれているかは、対象と参照用のELF・起動ファイルを残しておき、関数ごとに比較する。ELFの先頭アドレスと長さから起動ファイル内の該当箇所を取り出す。同じ命令が別のアドレスに配置されても比較できる。アドレスや長さを取得できないときは失敗とする。

```bash
bash "$p/arm-match.sh" staged3 fetch128:qw_copy_checked,qw_mul_checked \
    lines64:qw_interleave2 old:qw_gate_run,qw_pack_row
bash "$p/arm-match.sh" passadd2 addboth:qw_add_checked bridge:qw_bridge_o \
    staged3:qw_mul_checked,qw_copy_checked,qw_interleave2
bash "$p/linked.sh" # 参照イメージと候補が全て残っている場合
bash "$p/linked.sh" --saved # 保存済みの表で関数・サイズ・ハッシュの整合性を検査
```

## 追加RAMを調べる

[実機で使った160版のメモリ配置](tables/layout.tsv)で、旧版から採用版への静的な占有量は81,254,400→81,319,936 B（+64 KiB）。採用版では重みを足すと372.25 MiB。実行中に使うスタックやRAM更新用の予約領域はこの合計に含めない。転送する起動ファイルは7,194,332→7,260,380 B。

ビルド時に使った全イメージが残っている場合は `bash "$p/layout.sh" > "$b/measured-layout.tsv"` で登録済み試験の情報を再集計できる。各ELFから起動イメージを復元して全バイトを照合し、実機ブロックのCRC・SHA-256・ファイル長が一致するものだけを出す。`text_sha256` はARMの実行命令セクション、`sha256` は定数とGPU命令を含む全体。機能の指定が同じでもソースの時点や配置によって異なる場合がある。作業用コピーだけで変更したヒントや命令列の違いは、末尾の機能一覧だけで区別できない。

ビルド後にELFの各セクションと転送するkernel.imgを照合する。`link.ld` にある配置と `start.S` の初期スタック位置、`ja/sarashina/src/dev.rs` のRAM更新領域を使う。

```bash
go test -buildvcs=false ./"$p/layout"
go run -buildvcs=false ./"$p/layout" "$b/old" "$b/mix5"
```

`image_B` は転送するファイルの大きさ。`low_B` は0x8000から静的作業領域の末尾までで、コード、初期値、BSS、KVを含む作業領域と整列のためのすき間をすべて含む。`stack_gap_B` はそこからモデル先頭までの差で、実行時のスタック使用量は測っていない。モデルは309,012,032 B。376 MiBから384 MiBまでの8 MiBはRAM更新に使う作業領域で、モデルはそこへ複製しない。各領域の残りを足してひとつの大きな配列に使うことはできない。

## 実機を使うとき

[board.sh](board.sh)は現在、1回の呼び出しを[Macの計測キュー](../../MEASUREMENT_QUEUE.md)に1件として投入し、結果を待って出力先に回収する。あらかじめ手動の対話を終了し、別の端末で `make cli && ./build/pillm queue worker` を起動しておく。worker が起動済みのUSB開発版にRAM転送する。SDへの書込み、電圧の変更、常時のクロック固定は行わない。初回はモデル転送、以降はイメージ交換と起動時の照合・索引作成が主になる。`plans.sh` は順序の表示だけを行う。

先頭に `--prepare` を付けると入力の確認と `job.json` の作成までで、投入しない。通常実行は `queue.id` に受付番号を残す。待っている端末が閉じた場合や worker 停止で終了値75を受け取った場合は、worker 起動後に `bash "$p/board.sh" --collect "$out"` で同じ出力先に回収する。新たな測定は始まらない。キューの利用に切り替えた後の[実機確認](../2026-12-27-measurement-queue.md)は、以下の過去の性能測定とは別に記録した。

```bash
bash "$p/plans.sh" route
bash "$p/plans.sh" aux
bash "$p/plans.sh" lanes
bash "$p/plans.sh" scans
for task in prefix refine hints cluster vocab budget touch cover lex perf cascade rotary duplex2 sums order stream prefixmore relay fringe tune solo traffic mirror clocks sweep range peel residual queues handoff poll dual short fan bridge ahead packing warm fill panel transfer; do
    bash "$p/plans.sh" "$task"
done
bash "$p/plans.sh" combined joinadd
bash "$p/plans.sh" combo joinadd joinaddr
bash "$p/plans.sh" final joinadd
bash "$p/plans.sh" long joinadd
bash "$p/plans.sh" metering joinadd
```

### 12問の本試験だけを繰り返す

上の2版を用意してから、worker を起動した状態でリポジトリのルートからBashで実行する。先にRAMに重みを置き、動作照合を済ませる。続く16ブロックで192回答を測る。各ブロックの間に他のジョブが入ることがあるため、連続した比較が必要な場合は同じ時間帯の他の投入を避ける。今回の実機では冷却・再起動込みで約2時間半を要した。実行するたびに新しい保存先を使う。

```bash
set -euo pipefail
p=experiments/2026-12-26-qwen-15tps-plan
b=build/qwen-goal
work=$(mktemp -d "$b/repeat.XXXXXX")
bash "$p/plans.sh" final joinadd > "$work/order.tsv"
bash "$p/board.sh" old load A 1 "$work/load" </dev/null
blocks=()
while read -r v stage setting pass name; do
    bash "$p/board.sh" "$v" "$stage" "$setting" "$pass" "$work/$name" </dev/null
    blocks+=("$work/$name")
done < "$work/order.tsv"
"$b/measure" -tokenizer build/asm-comparison/qwen-0.5b -mode confirm "${blocks[@]}" | tee "$work/confirm.tsv"
```

### 短い開発試験を繰り返す

例として開発4問を1巡する。起動イメージのCRC32と同じQEMU記録が必要。再ビルドでCRCが変わった場合は差分と試験結果を調べる。過去の記録を上書きしない。

```bash
work=$(mktemp -d "$b/repeat.XXXXXX")
bash "$p/board.sh" old dev D 1 "$work/old"
bash "$p/board.sh" price dev D 1 "$work/price"
"$b/measure" -tokenizer build/asm-comparison/qwen-0.5b "$work/old" "$work/price"
```

異常終了、回答終了時に79℃以上、電源・クロックの異常、GPU検査失敗、同じ位置の得点に差があれば測定を止める。開発中は75℃以上で18秒、77℃以上で30秒休止した。8問の測定で一度78.82℃に達したため、次の確認12問と単価測定（`QWEN_METERING=1`）では72℃以上で18秒、75℃以上で30秒、77℃以上で45秒休止する。512個の補助試験は最低45秒、72℃以上で75秒、75℃以上で110秒休む。いずれもウォームアップか独立した回答の直後に測った値を使い、休止時間は回答時間に含めない。

新規12問と長文の前に、[固定記録](tables/frozen.tsv)で確認したイメージと同じかを[検査](frozen-check.sh)する。確認12問では設定が変わるたびに起動イメージを再転送し、RAM上の重みを再利用する。旧版1巡目の記録をそれぞれ `final1-1`・`final1-2`、`long1-old` として同じ親ディレクトリに置く。旧版が先に完走するように順番を守る。単価測定の4ブロックだけは、旧版との比較とは別に、選定版と追加計測版の両方で `QWEN_METERING=1 bash "$p/board.sh" …` と指定する。
