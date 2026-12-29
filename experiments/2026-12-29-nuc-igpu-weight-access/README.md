# 重みだけのA32読出し指定をオフラインで検査する

[仮説、仕様と判定](../2026-12-29-nuc-igpu-weight-access.md)。この実験はホスト上で特定の3個の読出し命令を調べる。起動用EFIの作成、実機への送信、設定レジスタの変更は行わない。キャッシュのヒット率や実機の正しさは判定できない。

リポジトリのルートでPython 3.11以降を使う。アドレス検査と異常系テストだけなら、モデルとIGAは不要。

```sh
ea=experiments/2026-12-29-nuc-igpu-weight-access
er=experiments/2026-12-28-nuc-igpu-reuse
ba=build/nuc/igpu-weight-access
python3 -I -B "$ea/test_access.py"
python3 -I -B "$ea/audit_access.py"
```

[モデルとIntel IGAを用意](../2026-12-28-nuc-igpu-uefi/README.md)し、次を続ける。手元のパスが異なる場合は `iga` を変更する。CPUで使った元データとツールは[一括計算の実験](../2026-12-28-nuc-igpu-reuse/README.md)に合わせる。

```sh
mkdir -p "$ba"
iga=build/nuc/igpu-uefi/tmp/eu/out/IGAExe/iga64
set -e -o pipefail
python3 -I -B "$ea/audit_access.py" --iga "$iga" --cpp "$ba/disassembled.inc" | diff -u "$ea/audit.log" -
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
clang++ -std=c++20 -O3 -ffp-contract=off -fno-fast-math -Wall -Wextra -Werror \
  -I"$ba" "$er/execute.cpp" -o "$ba/execute"
python3 -I -B "$ea/verify_model.py" "$ba/execute" | diff -u "$ea/execute.log" -
```

[命令差の検査](audit_access.py)は現行の固定配列の再生成、対象3要求だけの置換、再アセンブル、逆アセンブル、全ビット照合の順で行う。照合後にCPUでの逐次実行に限って両種の読出しを同じメモリ参照として扱う。[検証用プログラム](verify_model.py)は一時ディレクトリにCPU参照を1組ずつ用意し、[元の開発ログ](../2026-12-28-nuc-igpu-reuse/dev-eu.log)と[留保ログ](../2026-12-28-nuc-igpu-reuse/reserve-eu.log)との全行一致を要求する。比較後は一時ディレクトリを片付ける。
