# UEFIで3B出力層の重み読出しを比較する

[研究記録](../2026-12-29-nuc-igpu-weight-stream.md)の実験専用。NUC11PAHi3のIntel UHD Graphicsで、QW41 Cの151,936行を省略せずに計算する。測定対象は出力層。モデル全体の生成速度は求めない。[旧常駐版](../2026-12-29-nuc-igpu-session/README.md)の同時実行数を336に固定して使用する。

## 比較条件

| 指定 | 変更箇所 |
|---|---|
| `base` | 4 KiBページ、元の重み命令（BTI 0xff） |
| `direct` | 16行担当内の3個の重み読出しのみBTI 0xfd |
| `cache` | 0xff、ステートレスアクセスのMOCSを2にする |
| `llc` | 0xff、ステートレスアクセスのMOCSを5にする |
| `huge` | baseのうち実際に2 MiBへまとめられる重みだけ大ページにする |
| `directhuge`、`cachehuge`、`llchuge` | 対応する読出し指定と大ページを組み合わせる |

全て同じ物理配置とデータを使用。EUに見える重みの番地は変えない。全条件で先頭の3Dモード中に非コヒーレントの指定を明示する。BTIの変化は実効経路の変化を保証しない。cacheとllcは入力とストアも含む指定で、該当するテーブル値が既に設定されている場合のみ試す。L3、LLC、PATのグローバルな設定は変更しない。上表の各条件では周波数要求も送らない。

## Mac上の確認

リポジトリ直下でPython 3.11以降を使用。最初のテストはモデル、鍵、実機不要。元の4種類と変更した4種類の機械語、EFIダイジェスト、入力を確認する `--check` には[ローカルのモデルと活性](../2026-12-28-nuc-igpu-uefi/vocab.py)が必要。この段階では送信しない。

```sh
set -e -o pipefail
w=experiments/2026-12-29-nuc-igpu-weight-stream
b=build/nuc/igpu-weight-stream
python3 -I -B "$w/test_stream.py"
python3 -I -B "$w/compute.py" | diff -u "$w/compute.log" -
python3 -I -B "$w/stream.py" --check
```

[ホスト12構成](host14.log)、[実データを使用したCPU参照](ref14.log)、[事前照合](preflight14.log)、仮想機での[初期状態](vm14-session.log)・[非対象GPU](vm14.log)・[署名付き起動](sign14.log)。仮想機のログに出るNUCはテスト用の仮想機である。

[全重みを模擬DMAに置く検査](walk14.log)を再現するには、元のCPUデータを用意して次を実行する。GPU本体とIOMMUは模擬していない。作成したページ表をホストから辿ってデータを照合する。

```sh
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
export NUC_DEV_FEATURES="$PWD/build/nuc/code-draft/host/hidden.bin"
for case in panel::eu_head::tests::full_cpu_reference \
    igpu::ring::eu::head::weights::tests::hardware_page_walk_roundtrips_the_projection; do
  cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
    --target-dir "$b/target" --features native-stream -- --ignored --exact "$case" --nocapture --test-threads=1
done
```

## 実機に重みを1回だけ転送する

[署名付き起動用USB](../../nuc/lanboot/README.md)とMacの専用鍵をペアリング済みのNUCでのみ実行する。Macの10.0.2.100とNUCの10.0.2.15を直結する。USBはNUCに挿したままにする。別の測定アプリが動いているときは先に正常終了させる。

```sh
python3 -I -B -u "$w/stream.py" --boot "$b/cold.log" --timeout 1800
```

Macに待受が表示されてから電源を入れてF10でUSBを選ぶ。署名済みEFIをRAMで検証し、アプリから接続を受けたら、出力層と4入力の194,510,848 Bを専用LANで平文転送する。表示の下端の一部を一時利用する。計算中は電源を切らない。1回目はbaseだけを測り、条件判定用のレジスタ値とページ枚数を返して切断する。モデルをストレージに保存しない。

## 2回目以降と結果の再検査

`--remaining` は初回の観測で実行できる条件を選ぶ。指定順の往復が完了したら空文字列を返す。次はcold.logの1回目だけが終わった時の例。新規ログ名を使用する。測定時はログが増えるたびに先行ログを古い順に `--after` で全て指定する。

```sh
runs=$(python3 -I -B "$w/readout.py" --remaining "$b/cold.log")
test -n "$runs"
python3 -I -B -u "$w/stream.py" --attach "$b/warm.log" --after "$b/cold.log" --runs "$runs"
python3 -I -B "$w/stream.py" "$b/cold.log" "$b/warm.log"
python3 -I -B "$w/readout.py" "$b/cold.log" "$b/warm.log"
```

オフラインの集計は最後の2行のみ。回数の連続性、CPU参照、タイムスタンプの重複、キャッシュ設定、ページ枚数、全52出力のCRC・上位2得点、保護領域、表示復元を検査する。得点の全ビット比較は実機内で行う。初回のCPU参照を1回として扱い、GPUは各投入の第1周を除外する。1入力は同じ先頭入力、2〜4入力は各幅の合計時間を比較する。CPUは入力変換込み、GPUは変換済み、時間は通信・転送・全出力の照合を含まない。28回のGPU計時の合計とCPUからの待機時間の差は計時誤差で負になり得る。

既定で常駐する。状態だけなら `python3 -I -B "$w/stream.py" --attach "$b/status.log"`。終了時に限り同じコマンドで新しいログ名と `--finish` を使う。異常後は自動再投入しない。終了後はGPU用領域を保持して停止するので、次のアプリには電源を入れ直す。

## 定格範囲での別測定

周波数要求は `native-rated` ビルド限定。再ビルド時は `native-stream` を `native-rated` に置き換え、ホストと仮想機で再検査する。[ホスト](host16.log)、[初期状態](vm16-session.log)、[非対象GPU](vm16.log)、[署名付き切り替え](sign16.log)。旧版で推奨値の変動を含めて比較した際の[停止記録](board-15c.log)は `python3 -I -B "$w/stop.py"` で照合できる。実機用に用意したバイナリの場合は上記の `--check` と `--boot` の両方に次の2引数を追加する。

```sh
--efi "$b/esp16/EFI/BOOT/BOOTX64.EFI" --sha256 0be22ab1278edbb510b01992b790563dbe57ca9a746269ef46d5a8a6a09a4b4b
```

同じ起動で先に通常条件をすべて完了させる。NUCの表示、CPUとの照合、GPU投入・終了の確認、復元の条件は同じ。GuCのリセット状態、申告された範囲、元の要求値、直前の観測値のいずれかが不適合なら該当条件を試さない。リモートから任意の値や番地は指定できない。計算中の電力消費と発熱が増える可能性がある。

| 指定 | 内容 |
|---|---|
| `mid` | baseで600 MHzを要求する |
| `rated` | baseでGTの申告するRP0（最大1,250 MHz）を要求する |
| `rateddirect`、`ratedhuge`、`rateddirecthuge` | 上記の対応する読出し指定に同じRP0の要求を加える |
| `ratedlow`、`ratedone`、`ratedtwo` | 追加探索でbaseにRP0を要求し、同時実行上限を64、112、224に変える |

`python3 -I -B "$w/rated.py" --remaining "$b/cold.log" "$b/warm.log"` で通常条件の後に可能な比較順を確認する。未対応なら空欄。追加の各回は同じ `stream.py --attach` で、先行ログをすべて `--after` で指定する。初回の `mid` を単独で実行し、`IGPU RATE` の要求と読戻し・復元、`IGPU FREQ` の実測を確認してから次の条件に進む。復元に異常があれば中止する。

- `IGPU RPS request` が処理前の値。`IGPU RATE` の `target` が要求、`applied` が投入直前の読戻し、`restored` が処理後の読戻し。通常条件ではこの3欄は未使用を表す `ffffffff`。ソフトウェアの要求値が実際に適用される保証はない。
- `rated.py` に全ログを古い順に渡してオフライン集計する。追加探索の6回を含める場合に限り `--explore` を付ける。平均は処理中の標本の算術平均。GPUクロックや重み読出し量はセンサーやDRAMの連続測定値ではない。電力制限、電圧、熱保護、BIOS、SSDに変更を加えない。

## 保存した実機結果の再集計

[通常動作の対照](stock16.log)、[定格内の動作点](rated16.log)、[追加探索を含めた結果](explore16.log)、[過去の入力数での加重平均](mix16.log)。同じ起動の4入力でGPUは200 MHz時の26.44 msから、定格要求で実測1,100 MHzの9.90 msに短縮した。[次の入力共有版](../2026-12-29-nuc-igpu-panel-share.md)では同じ起動内の対照を取り直した。

```sh
w=experiments/2026-12-29-nuc-igpu-weight-stream
python3 -I -B "$w/stop.py"
python3 -I -B "$w/stream.py" "$w"/board-16{a,b,c,d,e,f}.log | diff -u "$w/time16.log" -
python3 -I -B "$w/rated.py" --explore "$w"/board-16{a,b,c,d,e,f}.log | diff -u "$w/explore16.log" -
python3 -I -B "$w/mix.py" "$w"/board-16{a,b,c,d,e,f}.log | diff -u "$w/mix16.log" -
```

## 再ビルド

[従来のビルド環境](../2026-12-29-nuc-igpu-session/README.md)で手元の案内データを設定し、`native-stream` だけを有効にする。生成時刻などでイメージが変わる場合は、新たに検証した同じファイルとSHA-256を `--check`、`--boot` の両方に `--efi PATH --sha256 HEX` で渡す。

```sh
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
  --target-dir "$b/target" --features native-stream -- --test-threads=1
make nuc-efi NUC_EFI_FEATURES='--features native-stream' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -I -B experiments/2026-12-29-nuc-igpu-session/vm.py "$b/rebuilt" "$b/new-cold.log"
python3 -I -B experiments/2026-12-28-nuc-igpu-uefi/probe.py vm "$b/new-vm.log" \
  --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
```

GPU機械語の照合は[重み指定の監査](../2026-12-29-nuc-igpu-weight-access/README.md)、仮想機専用の鍵を使った署名付き検査は[LAN起動の再現手順](../2026-12-28-nuc-igpu-stripe/README.md)に従う。

### 周波数要求の異常系を調べるホスト専用テスト

次は数値のモックだけを操作する。EFIにはリンクしない。実機上の周波数は変更できない。

```sh
mkdir -p "$b"
rustc --edition 2021 --test -D warnings "$w/request_model.rs" -o "$b/request-model"
"$b/request-model" --test-threads=1
```
