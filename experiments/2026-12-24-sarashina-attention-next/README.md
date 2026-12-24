# K8V7、4ビット直接積、SiLU、QPU入力の測定を再現する

[長文とAttention](../2026-12-24-sarashina-attention-next.md)・[4ビットの射影](../2026-12-24-sarashina-q4-cpu.md)・[SiLU](../2026-12-24-sarashina-silu.md)・[QPU入力](../2026-12-24-sarashina-qpu-input.md)で共用する。実行用のビルドと使い方は[開発ガイド](../../ja/sarashina/DEVELOPMENT.md)。ここにあるのは測定用イメージの復元とGoでの検算。各コマンドはリポジトリ直下で実行する。

## ログだけで検算

Go 1.27.5で確認した。測定時のモデル、ARMツール、USB接続は不要。同じ種類・測定モード・イメージCRCのログだけをまとめる。試験本体は実行中に全要素をビット比較し、集計器はログに記録されたCRCを照合する。全層の検査は上位2件のIDと各スコア、入力ID列、再利用長、出力バイト列を対象にする。モデル全語彙のスコアは出力していない。

```sh
a=experiments/2026-12-24-sarashina-attention-next
p=experiments/2026-12-24-sarashina-q4-cpu
g=experiments/2026-12-24-sarashina-silu
go test -buildvcs=false -count=1 ./"$a"
go run ./"$a" "$a"/pi-cv-confirm*.log
go run ./"$a" "$a"/cf-confirm*.log
go run ./"$a" "$p"/pi-pcv-check.log
go run ./"$a" "$a"/pi-fv-full.log "$a"/pi-full-live.log
go run ./"$a" "$a"/fs-full.log
go run ./"$a" host "$a"/fs-full.log "$a"/fs-host.txt
go run ./"$a" "$a"/pi-fv-short.log "$a"/pi-short-live.log
go run ./"$a" "$a"/sim-prior-short.log "$a"/sim-short-live.log
go run ./"$a" "$g"/pi-gate-dev.log
go run ./"$a" "$g"/pi-gate-check.log
go run ./"$a" experiments/2026-12-24-sarashina-qpu-input/pi-input-check.log
old=experiments/2026-12-24-sarashina-k8v7-fast
go run ./"$old" window "$old/board-window.log" "$a/pi-kernel.txt"
go run ./"$old" window-profile "$old/board-window.log" "$a/pi-kernel.txt"
```

- `end` は処理後の履歴長、`n` はそのうち新しく処理した件数。時間はミリ秒。Q4の `frames` は1巡の集計対象枚数。1件の確認は265枚全てを照合した後、開発に使った11枚を合計から除く。16件は別に選んだ11枚。Q4の `p1-first-failed.log` は失敗例で、集計器が拒否することをテストした。
- `ms_per_tok` は先頭を除いた生成1トークン当たりのミリ秒。`median_ms` は独立な各巡の時間の中央値。`reduction` は1 − 新中央値 / 旧中央値、`wins` は同じ巡で旧版より短かった回数。中央値同士の比と各対の比の中央値を区別する。区間ごとの中央値の和は全体の中央値と一般に一致しない。
- 全層の `staged` は入力を4回に分けたときの初回時間の合計。冒頭を再利用した6対は最初のトークンを除いた続きの秒数を個数で割る。短文は質問ごとにセッションを作り直し、全問の続きの個数 / 続きの合計秒数を使う。`PROFILE` の重なり時間を待ち時間から再度引かない。
- 全層の `route` の短縮率はAと各条件の中央値同士の比。`paired` は同じ巡ごとに1 − 新/旧を計算してから中央値と範囲を取る。QEMUのA→CはAttentionのみ、C→Bは新Attentionのまま射影だけを変えた差。単独の実行版Lに対を作らない。CPU経路Fでは `projection` は `unpack` から埋め込み行の `embed` を引き `cpu` を足した時間。先に要求内で足してから各巡の中央値を取る。
- `host` はQEMUプロセスの累積CPU秒の差を観測時間で割る。ファイルは先頭が `seconds cpu tag`、各行がMacの実時間（秒）、`ps -p <QEMUのPID> -o time=` の値、最新の `TRIAL tag`。途中から計測し、長い入力では約10秒、同じ入力の6巡では約1秒間隔で記録した。試行をまたぐ区間はどちらにも入れない。2点未満の行は空欄。1に近いなら時間当たりほぼ1コア分のCPU時間を得たことを示す。コアの種類、クロックや帯域、他の負荷が同じことまでは分からない。
- `icount` は仮想時間であり、実時間の試行と混ぜない。QEMU 11.1.2、Apple Silicon M2、Goの単一テストで起動。仮想マイクロ秒 × 1,000 / 16 が概算の命令数になる。

## 実行用のビルドと検査

[更新時の転送ログ](pi-deploy.txt)には直前の比較イメージを起点とした差分を記録した。別のバージョンからの転送量は変わる。ハッシュ一覧はビルド時の記録で、モデルや過去のバイナリはGitに含めていない。

```sh
make cli sarashina-dev-kv-fast sarashina-dev-kv-fast-bench
./build/pillm dev sim --kv-fast --prepack --length 6 '日本の首都はどこですか。'
SARA_KV_FAST=check go test -buildvcs=false -count=1 -v -timeout 15m ./cmd/pillm -run '^TestDevKVFast$'
```

[ホスト側の検査](host-tests.txt)は下の手順で実行できる。各 `features=` の後はその回のテスト名と合否。ARMインライン命令とQPUはホスト上で実行されない。

```sh
set -eu
a=experiments/2026-12-24-sarashina-attention-next
sed -n 's/^features=//p' "$a/host-tests.txt" | while IFS= read -r features; do
  SARA_ASSETS="$PWD/build/sarashina/dev-kv2048/assets" cargo test \
    --manifest-path ja/sarashina/Cargo.toml --locked --offline --release \
    --target-dir build/sarashina/attention-next/host-tests --features "$features" \
    --lib -- --include-ignored --test-threads=1
done
```

[Piの9構成](variant-matrix.txt)の `text data bss` はELFの各領域のバイト数、`image_bytes` は転送前のファイル長。先頭の2列を `s` と `i` に割り当てて下のように再現する。ビルド先を分けているので普段の起動用イメージは置き換えない。

```sh
s=2
i=2
b=build/sarashina/attention-next
make -j1 SU="$b/variant" SU_ASSETS=build/sarashina/dev-kv2048/assets \
  SARA_GATE_SCHEDULE="$s" SARA_INPUT_REUSE="$i" sarashina-dev-kv-fast-pi
shasum -a 256 "$b/variant/boot/kernel.img"
```

Piで実行用をRAM起動しGPU検査が済んだら、チャットを閉じて以下を実行すると上限超過、2,047入力＋1出力、接頭辞の再利用と編集、短文復帰まで確認できる。ファームウェアの転送機能はこのテストに含まれない。

```sh
SARA_KV_FAST_BOARD=pi-kernel go test -count=1 -buildvcs=false -timeout 3h -v \
  ./cmd/pillm -run '^TestDevKVFastBoard$'
```

同じ実行用イメージで、[駅の5入力](station-input.txt)と最初の1件の順位記録を再生する場合は、次の2コマンドを順番に実行する。1つ目は[通常の対話](station-story.txt)、2つ目はセッションを変えた[1個ごとの記録](station-trace.txt)。[対話の前](station-before.txt)と[後](station-after.txt)の状態も保存した。テストはRAMの実行イメージとGPU検査を確認してから質問する。QEMU用の確認出力は[単体](sim-bench.txt)と[CLI](sim-cli.txt)。

```sh
./build/pillm dev chat --kv2048 --keep-open --reuse --length 128 \
  < experiments/2026-12-24-sarashina-attention-next/station-input.txt
SARA_STATION_BOARD=1 go test -count=1 -buildvcs=false -timeout 6m -v \
  ./cmd/pillm -run '^TestStationStoryBoard$'
```

## 比較用ソースの復元

[ビルドの前提](../../ja/sarashina/DEVELOPMENT.md)を用意し、`make cli sarashina-dev-kv2048` で元の重みと2048用の資産を準備しておく。使用したSFM2は290,107,570バイト、CRCは `96b9bf49`、配置後は `e6d9b407`。重みを再配布しない。[測定時バイナリのSHA-256](images.sha256)も記録した。ビルドはプロジェクトのRust nightly-2026-02-12、ARM1176用ターゲット、LLD 20。診断ソースはベースコミットのコピーに順に差分を当てる。下の `k` を変更して1つずつ作る。作業中のソースとSDには書き込まない。

```sh
set -eu
k=cf
b=build/sarashina/attention-next
a=experiments/2026-12-24-sarashina-attention-next
p=experiments/2026-12-24-sarashina-q4-cpu
g=experiments/2026-12-24-sarashina-silu
u=experiments/2026-12-24-sarashina-qpu-input
reuse=0
mkdir -p "$b"
tmp=$(mktemp -d "$b/rebuild.XXXXXX")
git archive 73abbb9 ja/sarashina | tar -x -C "$tmp"
src="$tmp/ja/sarashina"
f=scale-words,gate-4,attn-4,prefix-cache,pack-lanes,unpack-4,collect-words,scale-cache,scale-banks,sd-8,verify-arm,verify-pld,kv-k8v7
target=sarashina-dev-kv-fast-bench
more=kv-fast-bench
case "$k" in
  s1|v1) steps=s1 ;;
  s2) steps="s1 s2" ;;
  s3) steps="s1 s2 s3" ;;
  v2) steps="s1 v2" ;;
  v3) steps="s1 v2 v3" ;;
  v4) steps="s1 v2 v3 v4" ;;
  v5) steps="s1 v2 v3 v4 v5" ;;
  s4|s5|cv|cs|cf|fs|fv)
    cp "$src/src/kv_vfp.rs" "$src/src/kv_old_vfp.rs"
    sed 's/kv_vfp\.rs/kv_old_vfp.rs/g' "$src/src/kv_fast.rs" > "$src/src/kv_old.rs"
    case "$k" in
      cv|cs) steps=cv ;;
      fs) steps="cv cf fs" ;;
      *) steps="cv $k" ;;
    esac ;;
  p1) a=$p; steps=p1 ;;
  p2) a=$p; steps="p1 p2" ;;
  p3) a=$p; steps="p1 p2 p3" ;;
  pc|pcv) a=$p; steps=pc ;;
  gate|input)
    awk '/^--- / { emit=($2=="matmul.rs") } emit' "$a/patches/cv.patch" | patch -s -f -p0 -d "$src/src"
    for file in accel.rs kv_fast.rs kv_scalar.rs kv_vfp.rs prepack.rs q4_cpu.rs q4_cpu.S; do
      cp "ja/sarashina/src/$file" "$src/src/"
    done
    if [ "$k" = input ]; then patch -s -f -p0 -d "$src/src" < "$u/input.patch"
    else patch -s -f -p0 -d "$src/src" < "$g/gate.patch"; fi
    steps="" ;;
  *) exit 1 ;;
esac
for step in $steps; do patch -s -f -p0 -d "$src/src" < "$a/patches/$step.patch"; done
case "$k" in
  v*|cv|pcv) more=kv-vfp,kv-fast-bench ;;
  fs) target=sarashina-dev-kv-fast-sim; more=kv-fast ;;
  fv) target=sarashina-dev-kv-fast-pi; more=kv-vfp ;;
  gate) target=sarashina-dev-kv-fast-pi; more=kv-vfp,gate-overlap ;;
  input) target=sarashina-dev-kv-fast-pi; more=kv-vfp,gate-overlap,input-groups; reuse=2 ;;
esac
CPATH="$PWD/ja/sarashina" make SARA_GATE_SCHEDULE=0 SARA_INPUT_REUSE="$reuse" SZ_SRC="$src" SU="$b/$k" \
  SU_ASSETS=build/sarashina/dev-kv2048/assets SU_FEATURES="$f,$more" "$target"
```

S1〜S3はスカラー探索、V1〜V5は短ベクトル探索、CVは実機での確定版、CSは同じソースからの最初のスカラー確認。S4/S5は配置の再探索、CFは再確認用。FVとFSが長文の全層比較。P1〜P3はCPU射影の探索、PC、PCVは確認用。GATE・INPUTは別実験の全層Y。上の22種類で、差分から戻した `src/` と計測時の作業コピーが一致することを確認した。ビルド先を変えて22種類を再リンクし、すべての `kernel.img` が計測時のファイルと同じバイト列になることも確認した。ビルドディレクトリ、依存ツールなどでバイナリのCRCは変わり得る。

配置を変える場合は `k=s4`、`s5`、`cf` のオブジェクトをそのまま使い、開始部の後ろにのみ空きを入れる。測定用の名前は `cf-128` など。

```sh
linker=$(command -v ld.lld || echo /opt/homebrew/opt/lld@20/bin/ld.lld)
for pad in 128 256 384 512 640 768 896; do
  d="$b/$k-$pad"
  mkdir -p "$d/boot"
  sed "s/ KEEP(\\*(.text.dev_start)) / KEEP(*(.text.dev_start)) . += $pad; /" link.ld > "$d/link.ld"
  grep -q " += $pad;" "$d/link.ld"
  "$linker" --gc-sections --defsym=__model_start=0x05000000 -T "$d/link.ld" \
    "$b/$k/start.o" "$b/$k/cache.o" "$b/$k/hal.o" "$b/$k/rans.o" \
    "$b/$k/target/armv6-none-eabihf/release/libsarashina_zero.a" -o "$d/kernel.elf"
  llvm-objcopy -O binary "$d/kernel.elf" "$d/boot/kernel.img"
done
```

## 実行と出力検査

[試験ドライバ](../../cmd/pillm/dev_attention_study_test.go)は明示的に環境変数を指定したときにだけ起動する。QEMUはPiのポートを開かない。例はCFの1層確認。

```sh
SARA_ATTENTION_IMAGE=cf SARA_ATTENTION_STUDY=confirm SARA_ATTENTION_ROWS=96 \
  go test -count=1 -buildvcs=false -timeout 8h -v ./cmd/pillm -run '^TestAttentionStudyQEMU$'
```

| イメージ | モード | 測定行数 |
|---|---|---|
| s1 / s2 / s3 | smoke、dev | 20 / 16 / 18、80 / 64 / 72 |
| v1〜v5 | smoke、dev | 20 / 20 / 18 / 16 / 20、80 / 80 / 72 / 64 / 80 |
| s4、s5 | dev | 32、20 |
| cv、cs、cf | smoke、confirm、breakdown | 4、96、24 |
| p1、p2、p3 | p-smoke、p-dev | 30 / 60 / 30、264 / 528 / 264 |
| pc、pcv | p-smoke、p-check | 20、3,312 |
| fv、fs | full-smoke、full | 指定なし |
| fv、pi、run、prior | short-check（fv）、short-live（実行用のpi、runと旧版prior） | 指定なし |
| pi | full-live（実行用） | 指定なし |
| gate | gate-dev、gate-に確認4条件を続けた名前 | 指定なし |
| input | input-check | 指定なし |

旧版priorを測る場合は `73abbb9` のソースから `make sarashina-dev-kv-fast-sim` で作ったイメージを `build/sarashina/attention-next/base/run/kernel.img` に用意しておく。診断のルート切替は行わない。実行用は現行ツリーで `make cli sarashina-dev-kv-fast` を使う。

QEMUで仮想命令数を見る場合はモード末尾に `-icount` を付ける。実機は**あらかじめ対象をRAM起動した場合のみ**、上の `SARA_ATTENTION_STUDY` を `SARA_ATTENTION_BOARD` に、テスト名を `TestAttentionStudyBoard` に置き換える。SDの安定版とモデルを保持し、起動中のCRCやGPU検査が不一致なら中止する。例えばFVで長文を測る場合は次の通り。長文の実行中に別プロセスからUSBを開かない。

```sh
set -e
img=build/sarashina/attention-next/fv/boot/kernel.img
plan=$(./build/pillm dev plan --sd-model --if-changed "$img")
printf '%s\n' "$plan"
printf '%s\n' "$plan" | grep -Eq '^model bytes=290107570 .*usb=0$|action=keep payload_usb_estimate=0'
./build/pillm dev run --sd-model --if-changed "$img"
SARA_ATTENTION_IMAGE=fv SARA_ATTENTION_BOARD=full \
  go test -count=1 -buildvcs=false -timeout 8h -v ./cmd/pillm -run '^TestAttentionStudyBoard$'
```

試験後は `make cli sarashina-dev-kv-fast` と `./build/pillm dev chat --kv-fast --ram --keep-open --reuse --length 64` で実行用に戻せる。比較経路を選ぶコマンドは実行用イメージに含めない。電源を完全に切ればSD版に戻る。
