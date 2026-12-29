# 単独と複数位置を同じ起動で比較する計画とメモリ確保の結果

**NUC11PAHi3での結果**　重みを2組使うこの版は[計算前にメモリ確保で停止](board-10-allocation.log)した。GPUの時間は得られていない。実測には重み1組の[常駐版](../2026-12-29-nuc-igpu-session/README.md)を使う。新しい配置だけの比較は[読出し範囲の検査](../2026-12-29-nuc-igpu-footprint/README.md)を参照。

リポジトリのルートで失敗の状態とCPU部分を確認し、別の起動で測った一括処理の結果から幅別の試算を再現できる。ここでは実機には接続しない。

```sh
t=experiments/2026-12-28-nuc-igpu-stripe
r=experiments/2026-12-28-nuc-igpu-reuse
python3 -I -B "$t/failed_cpu.py" | diff -u "$t/failed-cpu.log" -
python3 -I -B "$t/budget.py" --reuse "$r/board-9.log" | diff -u "$t/budget9.log" -
```

[計画・結果・限界](../2026-12-28-nuc-igpu-stripe.md)。対象はUEFIのNUC11PAHi3とQW41 C。既存の[単独](../2026-12-28-nuc-igpu-speed/README.md)と[複数位置](../2026-12-28-nuc-igpu-reuse/README.md)に加え、重みの128＋128＋64 Bの各要求ごとに、8本のスレッドが使う部分を隣接させた版を各周1回試す。8回×4周で32区間、56組の全語彙得点を独立に検査する。通常のCPU推論は変わらない。

## 当初の2組同時常駐の再現手順

[LAN起動](../../nuc/lanboot/README.md)の初回ペアリング済みUSBと、専用LANで直結したMacを使う。送信先は10.0.2.15のNUCのRAM。パスはリポジトリのルートから指定する。既定のファイルは検査済みの `build/nuc/igpu-stripe/esp10/EFI/BOOT/BOOTX64.EFI`。ログには存在しないファイル名を指定する。起動待ちが時間切れで受信がなければそのまま再試行できる。途中まで受信したログは残すので、再試行では別名を使う。

```sh
t=experiments/2026-12-28-nuc-igpu-stripe
r=experiments/2026-12-28-nuc-igpu-reuse
u=experiments/2026-12-28-nuc-igpu-uefi
b=build/nuc/igpu-stripe
mkdir -p "$b"
python3 -I -B "$r/board.py" --stripe --check
python3 -I -B -u "$r/board.py" --stripe --board "$b/new-board.log" --timeout 600
```

1. `--check` はソケットを開かず、署名鍵も使わない。EFI、組み込んだ5種類のEU命令列、固定モデルと入力、CPU記録を照合する。
2. `--board` の起動待ち中にNUCを電源断状態から起動し、F10でPILLMを選ぶ。USBを入れ替えない。Macからは署名付きの検査版EFIを送り、相手が起動して構成と画面の退避復元を確認した後、出力層と4入力を1回だけ平文で送る。新しい重みの配置はNUCで同じデータから生成する。画面下端に一時的な乱れが出る可能性がある。
3. 実行後は表示・状態の復元、全行照合、PONG、BYE、オフラインの再集計まで確認する。GPU用メモリは電源断まで保持する。完了が不明なら上書きや強制的な再投入はしない。[保持と終了の注意](../2026-12-28-nuc-igpu-uefi/README.md)も参照。BIOSや内蔵SSDに変更は加えない。

```sh
python3 -I -B "$r/board.py" --stripe "$b/new-board.log"
python3 -I -B "$t/budget.py" --log "$b/new-board.log"
```

`board.py` は初回の周を除き、同じ周・位置の単独版と別配置を比較する。幅2〜4はその幅と同じ数の単独版の合計が対照。すべて3周同方向かつ中央値10%以上の短縮が `shorter=1`。`budget.py` は別にCPUと比較する。CPUの入力準備を含む値とGPUの計算区間を使い、両者の実際の競合や新たな転送費用はまだ含めない。行分担の値は行数比例・同時進行を仮定した計算。

## アドレスと命令列の再現

Python 3.11以降、Clang C++20、[モデル・活性・Intel IGAの準備](../2026-12-28-nuc-igpu-uefi/README.md)を使用する。最初の3コマンドは実モデル不要。`IGA` は12p1対応の実行ファイルへの絶対パス。

```sh
set -e -o pipefail
clang++ -std=c++17 -O3 -Wall -Wextra -Werror "$t/locality.cpp" -o "$b/locality"
"$b/locality" | diff -u "$t/locality.log" -
python3 -B "$t/budget.py" | diff -u "$t/budget.log" -
python3 -B "$r/test_board.py"
python3 -B "$r/translate.py" "$IGA" "$b/disassembled.inc"
python3 -B "$t/stripe_asm.py" "$IGA" --cpp "$b/stripe.inc" | diff -u "$t/iga.log" -
clang++ -O3 -Wall -Wextra -Werror -std=c++20 -ffp-contract=off -fno-fast-math \
  -DCHECK_STRIPE -I"$b" "$r/execute.cpp" -o "$b/execute"
```

[locality.cpp](locality.cpp)は重みの番地のみを扱い、3通りの順序と4通りの仮想的なLRU容量で全要求を数える。[stripe_asm.py](stripe_asm.py)は[固定の機械語](../../nuc/src/igpu/ring/eu/head/stripe_words.rs)を照合する。GPUの命令単位で順次動作を調べる検査は次の手順。性能のシミュレーションは行わない。

## CPUの参照と全語彙の照合

[開発](dev-eu.log)と[別の8位置](reserve-eu.log)の後に、既知の位置を含む[全719位置](corpus.log)まで実行する場合の例。最後の3位置では幅4を実行しない。検査ごとに未使用の一時ファイルを使い、使用後は重みや活性を含む生成物を消せる。ディスクに書かれる一時データは最大約845 MB。

```sh
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
work=$(mktemp -d "$PWD/$b/check.XXXXXX")
for name in dev reserve corpus; do
  export NUC_REUSE_IN="$work/$name.in" NUC_REUSE_OUT="$work/$name.data"
  case "$name" in
    dev) python3 -B "$t/fixture.py" "$NUC_REUSE_IN" > "$work/$name.ref" ;;
    *) python3 -B "$t/fixture.py" "$NUC_REUSE_IN" "--$name" > "$work/$name.ref" ;;
  esac
  cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
    --manifest-path nuc/Cargo.toml --target-dir build/nuc/igpu-speed/target \
    --features native-stripe -- --ignored --exact panel::eu_head::tests::export_reuse_fixture \
    --nocapture --test-threads=1 >> "$work/$name.ref" 2>&1
  if test "$name" = corpus; then
    "$b/execute" "$NUC_REUSE_OUT" --corpus > "$work/$name.eu"
    python3 -B "$t/corpus.py" "$work/$name.ref" "$work/$name.eu" | diff -u "$t/corpus.log" -
  else
    "$b/execute" "$NUC_REUSE_OUT" | diff -u "$t/$name-eu.log" -
  fi
  rm "$NUC_REUSE_OUT" "$NUC_REUSE_IN"
done
```

入力を[固定済みCPUトレース](../2026-12-28-nuc-igpu-uefi/vocab.py)と照合する。出力層には全行のビット一致を要求する。測定していない分岐や時間の検証には使わない。行の置換を行うコードと、元のパネルに対して目的の番地を計算する検証コードは独立している。

## EFIの再ビルド

`--features native-stripe` は検査専用。履歴上の実験と同じCPU用案内データを含めるには、元の `NUC_GUIDE3` と `NUC_STEP_HEADS` を設定してからビルドする。再ビルドしたEFIの場合、上の実機用コマンドに `--efi "$b/rebuilt/EFI/BOOT/BOOTX64.EFI" --sha256 "$SHA256"` を加え、仮想機に通したファイルのダイジェストを明示する。

```sh
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
  --target-dir build/nuc/igpu-speed/target --features native-stripe -- --test-threads=1
make nuc-efi NUC_EFI_FEATURES='--features native-stripe' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -B "$u/probe.py" vm "$b/new-vm.log" --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
```

[ホスト検査](host10.log)と[仮想機のログ](vm10.log)。QEMUで確認できるのは対象外GPUの拒否と通信まで。検査したファイルを実行しても、UEFIで新しく常用のGPU推論が有効になることはない。

署名付きの切り替えもテストする場合は[仮想機専用の鍵とランチャー](../2026-12-28-nuc-efi-lan.md)を使う。`PROJECT` は前段の16行版、`HEAD` は今回のEFIのパス。どちらも事前の照合で得たハッシュを使う。実機に接続しない。

```sh
python3 -B "$t/test_stripe.py"
python3 -I -B experiments/2026-12-28-nuc-efi-lan/vm.py \
  build/nuc/lanboot/vm-test-final build/nuc/lanboot/vm-test-only "$b/new-sign.console" \
  --project "$PROJECT" "$PROJECT_SHA256" --head "$HEAD" "$HEAD_SHA256" --valid-only
```

[仮想機の切り替え結果](vm-sign.log)。ログの `Verified in NUC RAM` は実機と同じ送信側プログラムが表示する文字列。このファイルの接続先はQEMU内のゲストだけ。
