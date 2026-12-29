# QW41 Cの出力層で入力を複数の重みパネルに共有する

[実験記録と全条件](../2026-12-29-nuc-igpu-panel-share.md)。4入力の64行共有＋別配置は中央値6.2550 ms、4本CPUは7.3927 ms。先頭1入力だけではCPUの方が速い。対象は3Bの出力層151,936行。GPUの時間は準備・転送とキュー投入・全結果の回収を含まない。

## 保存した実測を再集計する

リポジトリ直下、BashとPython 3.11以降を使用。NUC、鍵、モデルは不要。受信順、タイムスタンプ、GPUの状態、CPUとの全得点照合の完了、ページ表・表示・周波数要求の復元を検査する。生の全得点は実機内で比較し、LANには一致件数やCRC、上位2件などを記録した。

```sh
set -e -o pipefail
p=experiments/2026-12-29-nuc-igpu-panel-share
python3 -I -B "$p/test_share.py"
python3 -I -B "$p/board_share.py" "$p"/board-17{a,b,c,d,e,f}.log | diff -u "$p/time17.log" -
python3 -I -B "$p/report_share.py" "$p"/board-17{a,b,c,d,e,f}.log | diff -u "$p/report17.log" -
```

[逆アセンブルの集計](iga.log)にはコードのSHA-256、要求回数と要求バイト数を含む。Sの後の数は入力数、Pの後の数は16行単位の担当パネル数。Tは入力の別配置、Jは連続2グループをまとめて読む。4入力のS4P4Tは128 Bを2回と32 Bを1回で4入力を読み、同じ値を4つのパネルに使う。重みの元の表現、各行の64グループの加算順は変えない。1つのスレッドグループが常に128行を覆うよう、担当が16/32/64行のときに8/4/2本を使う。

## Mac上でGPUの命令とCPUを照合する

[以前の準備](../2026-12-28-nuc-igpu-reuse/README.md)と同じモデル、活性、CPUの軌跡、Intel IGAを使用する。`IGA` は実行ファイルの絶対パス。アセンブラの出力からC++20を生成し、レジスタの値を順に計算する。GPUの同期・速度は再現できない。通常はRust定数との照合だけを行い、意図的な再生成のみ `panels.py --write` を用いる。

```sh
r=experiments/2026-12-28-nuc-igpu-reuse
b=build/nuc/igpu-panel-share
mkdir -p "$b"
work=$(mktemp -d "$PWD/$b/check.XXXXXXXX")
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
python3 -I -B "$p/panels.py" "$IGA" --cpp "$work/panels.inc" | diff -u "$p/iga.log" -
clang++ -O2 -std=c++20 -ffp-contract=off -fno-fast-math -I"$work" "$p/execute.cpp" -o "$work/execute"
for name in dev confirm; do
  export NUC_REUSE_IN="$work/$name.in" NUC_REUSE_OUT="$work/$name.data"
  unset NUC_SHARE_SYNTHETIC
  if test "$name" = dev; then
    python3 -I -B "$r/fixture.py" "$NUC_REUSE_IN"
  else
    export NUC_SHARE_SYNTHETIC=1
    python3 -I -B -c 'import sys;sys.path.insert(0,sys.argv[1]);import fixture;from pathlib import Path;fixture.prepare(Path(sys.argv[2]),True,additional=(fixture.four(5,0),fixture.four(7,0)))' "$r" "$NUC_REUSE_IN"
  fi
  cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
    --target-dir build/nuc/igpu-weight-stream/target --features native-share -- --ignored --exact \
    panel::eu_head::tests::export_reuse_fixture --nocapture --test-threads=1
  "$work/execute" "$NUC_REUSE_OUT" | diff -u "$p/replay-$name.log" -
  unlink "$NUC_REUSE_OUT"
done
unset NUC_SHARE_SYNTHETIC NUC_REUSE_IN NUC_REUSE_OUT
```

[ホスト](host17.log)、[全重みのページ検査](walk17.log)、[開発CPU](cpu-dev.log)と[開発再生](replay-dev.log)、[確認CPU](cpu-confirm.log)と[確認再生](replay-confirm.log)。実行用の大きなデータはリポジトリに含めない。

## 実機用の手順

[直結用の準備と制約](../2026-12-29-nuc-igpu-weight-stream/README.md)を参照。単独の `native-share` 機能でビルドし、[常駐](vm17-session.log)、[対象機種の判定](vm17.log)、[署名付き切替](sign17.log)の仮想機検査を行う。[再起動対応版](../2026-12-29-nuc-igpu-restart/README.md)でも同じ測定を利用できる。いずれもMac側のRAM起動用。USB上のランチャーを上書きしない。

次は測定時のファイルを保持している場合の例。再ビルド時は検証済みのファイルとそのハッシュを使う。`--check` はNUCへ送信しない。`--boot` ではこの直結NUCに署名付きのEFI、重み1組と4入力を送信する。計算中に画面下端が一時的に乱れることがある。

```sh
efi=build/nuc/igpu-weight-stream/esp17/EFI/BOOT/BOOTX64.EFI
sha=6f30dec0d95f113cba15fc12dbfa571074d2e3d2dc3a3033aaabc52f3dfbe707
python3 -I -B "$p/board_share.py" --check --efi "$efi" --sha256 "$sha"
python3 -I -B -u "$p/board_share.py" --boot "$b/cold.log" --efi "$efi" --sha256 "$sha"
```

最初はGPUの周波数要求を変更しない。計算中だけ定格内の高性能要求を使う許可がある場合、かつ初回の結果に `available=base,rated,...` が出た場合に限って、次の比較を行える。消費電力・発熱が増える可能性がある。起動済みアプリに任意の値やGPU命令を送ることはできない。

```sh
python3 -I -B -u "$p/board_share.py" --attach "$b/ref.log" --after "$b/cold.log" --runs rated
seq=$(python3 -I -B -c 'import sys;sys.path.insert(0,sys.argv[1]);import board_share as s;print(",".join(s.ORDER[2:]))' "$p")
python3 -I -B -u "$p/board_share.py" --attach "$b/rest.log" \
  --after "$b/cold.log" --after "$b/ref.log" --runs "$seq"
python3 -I -B "$p/report_share.py" "$b"/{cold,ref,rest}.log
```

`--runs` を複数回に分割できる。毎回新しいログ名を使い、`--after` に前回までの全ログを古い順に渡す。最後の通常条件で復元後の動作を確認する。回数、順序、保護領域や照合の不一致で停止する。通信途中で失敗した場合は自動再送しない。`--finish` はアプリを終了する。署名付き再起動を行う場合は先に終了しない。
