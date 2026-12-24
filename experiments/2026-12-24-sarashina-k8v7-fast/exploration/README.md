# 探索時のARMカーネルを復元する

[実験記録](../../2026-12-24-sarashina-k8v7-fast.md)の開発用試行。通常のビルドに探索用の処理を含めず、各段階の差分だけ残した。重みと実行ファイルは含まない。D1〜D5は開発中に変えたテスト用のRust内部関数があるため、対応するARM向けのビルドで再現する。確認用の `check` と `stages` は実装を固定してから使用する。

## 例

プロジェクトのルートで実行する。普段使うソースを避けるため、作業用のコピーにパッチを適用する。事前に通常のK8V7版と同じ重みとビルド環境を用意する。計測版の `kernel.img` が切り替わるので、同時に複数のビルドや測定を走らせない。

```sh
set -e
study=experiments/2026-12-24-sarashina-k8v7-fast
mkdir -p build
trial=$(mktemp -d "$PWD/build/kv-replay.XXXXXX")
cp -R ja/sarashina "$trial/"
src="$trial/sarashina"
patch -d "$src/src" -p0 < "$study/restore-scalar.patch"
patch -d "$src/src" -p0 < "$study/exploration/to-d6.patch"
# D6から別の試行を復元する場合はこの位置で下表の差分を適用する
CPATH="$PWD/ja/sarashina" make SZ_SRC="$src" sarashina-dev-kv-fast-bench
SARA_KV_FAST=dev go test -buildvcs=false -count=1 -timeout 15m -v ./cmd/pillm -run '^TestDevKVFast$' > "$trial/dev.log"
go run "./$study" layer "$trial/dev.log"
```

`SARA_KV_FAST=smoke` は短い試験、`dev-icount` は命令数の比較。最後に `make sarashina-dev-kv-fast-bench` で元の計測版に戻る。別のビルド場所、コンパイラー、CPUの負荷により時間が変わる。各版の中で同じ入力を処理する0番と比較する。

| 復元対象 | D6のコピーへの追加手順 | 通常時計のログ名 |
|---|---|---|
| D1〜D5 | 5から目的の番号まで順に `patch -d "$src/src" -p0 < "$study/exploration/to-d5.patch"` の末尾の数字を変えて実行 | `dev`、`reuse`、`vmla`、`burst`、`fuse` の順 |
| D6 | そのまま使用 | `fresh`、`fresh2` |
| D7、D8、D9 | D6のコピーに、それぞれ `d6-to-d7.patch`、`d6-to-d8.patch`、`d6-to-d9.patch` のいずれか1つを適用 | `vector`、`tag`、`ablation` とそれぞれの2回目 |

## Piを使った追加探索

Piで測り直したD7〜D9と、D10〜D12の例。1回に1つのディレクトリを使う。最初に固定したスカラー版に戻すため `restore-scalar.patch` をコピーに適用する。D10〜D12はそこから直接復元する。D7〜D9の復元にはD6を経由する。

```sh
set -e
v=d10
study=experiments/2026-12-24-sarashina-k8v7-fast
r=build/sarashina/k8v7-fast
t=$(mktemp -d "$PWD/build/kv-variant.XXXXXX")
cp -R ja/sarashina "$t/"
src="$t/sarashina"
patch -d "$src/src" -p0 < "$study/restore-scalar.patch"
case "$v" in
  d7|d8|d9)
    patch -d "$src/src" -p0 < "$study/exploration/to-d6.patch"
    patch -d "$src/src" -p0 < "$study/exploration/d6-to-$v.patch"
    ;;
  d10|d11|d12)
    patch -d "$src/src" -p0 < "$study/exploration/to-$v.patch"
    ;;
esac
CPATH="$PWD/ja/sarashina" make SZ_SRC="$src" SU="$r/$v/bench" SU_ASSETS=build/sarashina/dev-kv2048/assets sarashina-dev-kv-fast-bench
for mode in smoke dev; do
  SARA_KV_VARIANT="$v" SARA_KV_FAST="$mode" go test -buildvcs=false -count=1 -timeout 20m -v ./cmd/pillm -run '^TestDevKVFast$' > "$t/qemu-$mode.log" 2>&1
done
```

実機を使う場合だけ、開発用ローダーと元のモデルが起動していることを確認して以下を実行する。途中で別のチャットや計測を始めない。試験後に通常の高速化版に戻す。

```sh
make cli sarashina-dev-kv-fast
./build/pillm dev plan --sd-model --if-changed "$r/$v/bench/boot/kernel.img"
./build/pillm dev run --sd-model --if-changed "$r/$v/bench/boot/kernel.img"
for mode in smoke dev; do
  SARA_KV_VARIANT="$v" SARA_KV_FAST_BOARD="$mode" go test -buildvcs=false -count=1 -timeout 20m -v ./cmd/pillm -run '^TestDevKVFastBoard$' > "$t/pi-$mode.log" 2>&1
done
go run "./$study" platforms "$t/qemu-dev.log" "$t/pi-dev.log"
go run "./$study" variants "$t/pi-dev.log" "$t/qemu-dev.log"
./build/pillm dev ask --kv-fast --ram --length 6 '日本の首都はどこですか。'
```

## 条件番号

- 0は元の実装。D1〜D5の1〜5は仮説のB〜F。D2では一時領域をループ外に移した。D3以降の候補はARMの `VMLA.F32` を使う。
- 6と7は積の表を使って過去の1位置、2位置を処理する。D4の8、9、10はそれぞれ内積、重み付き和、両方で一度に4列を読む。11は10と同じ読み方で小さな整数表に替える。
- D5の12〜15は1件のときにキーだけ、値だけ、両方を復号と同時に使う方式と2列展開。16件では2、4、8列と、4列の小さな表。
- D6の16、17、18は1件でキー、値、両方を復号と同時に使い、16件では内積、重み付き和、両方で2件ずつ処理する。19はVを必要な位置から1符号ずつ読む。1件では18、16件では6を基礎とする。
- D7の20、21、22は内積、重み付き和、両方にVFPの短ベクトルを適用する。
- D8の23、24、25は6、18、16に対応し、非ゼロの印つき表で復号する。`KVREAD` の1と2もこの段階では印なし、印つきの積の表。D10とD12を除き、他は1が整数表、2が積の表。
- D9の26〜30は固定長だけ、そこに積の表だけ、VMLAだけ、両方、さらに1件生成で復号と積和を結合。16件では29と30で同じ計算を繰り返す。
- D10の1は固定した高速化版。31はKのみ、32はVのみ、33は両方を4列ずつ明示的な命令順で復号する。34は同じ4列の処理で命令の順をコンパイラーに委ねる。復号単独は0が従来、1が命令を並べた4列処理、2が固定済みの表引き。
- D11の1も固定した高速化版。35・36・37は順にPVを4時刻×1列、4時刻×4列、4時刻×8列の短ベクトルで計算する。38は37にQKの4時刻を組み合わせる。復号は固定済みの表引き。
- D12はD10の4列復号に、積和の変更を組み合わせた。39がD10の1件生成とD7の16件入力、40が39のPVを4時刻化、41は40のQKを8時刻単位に変更、42は41が2回読むキーを2ヘッドで共有する。復号単独はD10と同じ順序。PiとQEMUではこの組み合わせで順位が違う。
