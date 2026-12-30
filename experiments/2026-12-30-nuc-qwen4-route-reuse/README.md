# 隣接入力の専門家の選択を照合する

[計画と考察](../2026-12-30-nuc-qwen4-route-reuse.md) ・ [全条件](tables.md) ・ [専門家の 2 位置の内積](../2026-12-30-nuc-qwen4-expert-pair.md)

Qwen4-35B-A3B Q4_K_M の 40 層すべてについて、選択した 8 件を位置順、層順、選択順位順に記録した。1 位置分は 40 層 ×（ID 8 バイト + 係数 32 バイト）。ID を元の FP32 表現に戻し、層番号を再挿入して実機の経路ダイジェストと照合する。各出力の全語彙のダイジェストと、上位 2 個の ID と得点も確認する。重み、GPU、NUC への接続は記録の再計算には不要。

```bash
set -eo pipefail
u=experiments/2026-12-30-nuc-qwen4-route-reuse
python3 -I -B "$u/test_reuse.py"
python3 -I -B "$u/reuse.py" "$u/results"
python3 -I -B "$u/reuse.py" "$u/results" --confirm
python3 -I -B "$u/tables.py" | cmp - "$u/tables.md"
```

アーカイブを使わず再実行するには、[SMP の最初のビルド手順](../2026-12-29-nuc-qwen4-smp/README.md)で検証済みの外付け Cache 上の GGUF 3 個、`NUC_Q4_LIBM` と `SARA_ASSETS` を用意し、リポジトリのルートから次を実行する。Mac の Rust 実装を 1 問ずつ再生する。実機ログを照合先とする。途中で作る全得点ファイルは照合後に破棄する。

```bash
set -eo pipefail
u=experiments/2026-12-30-nuc-qwen4-route-reuse
d=$(mktemp -d)
cargo +nightly-2026-02-12 build --locked --release -j1 --example qwen4-host \
  --manifest-path nuc/Cargo.toml --features qwen4 --target-dir "$d/host"
exe="$d/host/release/examples/qwen4-host"
python3 -I -B -u "$u/extract.py" "$d" twice circle first_item cities tail_item intervals --host "$exe"
python3 -I -B "$u/reuse.py" "$d" --record
python3 -I -B -u "$u/extract.py" "$d" boxes midpoint --host "$exe"
python3 -I -B "$u/reuse.py" "$d" --confirm --record
cmp "$d/development.json" "$u/results/development.json"
cmp "$d/confirmation.json" "$u/results/confirmation.json"
```

固定部復元を想定し、16 個を除いた入力を 4、2、1 位置ずつに分ける。最後の 1 位置は最初の出力が必要なので別に処理する。選択の複製や削除をせず、同じ重みを何度ロードせずに済むかを調べる。`quad.paired_only_reads` は 3 回出現なら 2 読出し、4 回なら 2 読出し。全件共用ではいずれも 1 読出し。全件を同じ CPU に寄せる場合の分担は推定で、後続の 2 件組方式が用いる 4 CPU 均等割当とは異なる。
