# Qwen4 OpenCode 会話再利用の検査

[計画](../2026-12-31-nuc-qwen4-session-cache-plan.md)・[実験記録](../2026-12-31-nuc-qwen4-session-cache.md)・[実機の評価手順](board.md)・[通常の使い方](../../nuc/QWEN4.md)。

## 準備とMac上の検査

リポジトリ直下で実行する。[Qwen4の準備](../../nuc/QWEN4.md)で固定語彙、参照バイナリ、外付けCache上のモデル、丸め表を準備する。[4スレッド版](../2026-12-29-nuc-qwen4-smp/README.md)と同じ鍵、ランチャー、Bochs、QEMUを使う。署名鍵や重み、テストで受信したFP32配列をリポジトリに入れない。

```bash
set -euo pipefail
p=experiments/2026-12-29-nuc-qwen-moe
s=experiments/2026-12-29-nuc-qwen4-smp
g=experiments/2026-12-29-nuc-qwen4-gates
x=experiments/2026-12-31-nuc-qwen4-session-cache
w=build/nuc/qwen-moe
d="$w/smp/session-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$d"
keys="$HOME/Library/Application Support/pi-llm/lanboot"
stage=build/nuc/igpu-restart/loader21
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
python3 -I -B "$p/chunks.py" "$Q4_CACHE" nuc/src/qwen4/pages.sha256
for suite in experiments/2026-12-{29,30,31}-nuc-qwen*/test_*.py; do
    if test -f "$suite"; then python3 -I -B "$suite"; fi
done
python3 -I -B "$x/shadow.py" | cmp - "$x/shadow.json"
python3 -I -B "$x/board.py" --offline | tee "$d/offline.log"
for slots in 1 2; do python3 -I -B "$x/client_check.py" --offline --slots "$slots"; done
cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
    --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
CARGO_PROFILE_RELEASE_PANIC=unwind cargo +nightly-2026-02-12 test --locked --release -j1 --lib \
    -Zbuild-std --target x86_64-apple-darwin --target-dir "$d/x86" \
    --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
make -j1 nuc-qwen4 NUC_RESTART_ESP="$d/esp"
efi="$d/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$efi" | cut -d' ' -f1)
rustc +stable --edition 2021 -O "$g/bounds.rs" -o "$d/bounds"
"$d/bounds" "$NUC_Q4_LIBM"
python3 -I -B "$g/verify.py" "$NUC_Q4_LIBM" "$efi"
```

## 仮想機

`vm.py` は署名付き切替を一時鍵で検査し、Bochsを2構成で順に検査する。前版は手元の32K修正版。別の保管先を使う場合は出所と照合値を確認し、`--old` と `--old-sha` を指定する。続いて実機用のランチャーと鍵を使った転送中断・再開の検査を行う。どちらもこの時点でのEFIのSHA-256に固定する。再ビルドしたら検査はやり直す。

```bash
python3 -I -B "$x/switch32.py" "$efi" --sha256 "$sha" --check
python3 -I -B -u "$x/vm.py" "$efi" "$sha" "$d/vm" | tee "$d/vm.log"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$efi" "$sha" "$d/boot.console" "$d/boot.log"
grep -Fq "Q4_SESSION_VM_OK both $sha" "$d/vm.log"
grep -Fq "Q4_VM_OK $sha" "$d/boot.log"
```

## 実機

下記の切り替えは**旧32K版でモデル全体が常駐している状態から1回だけ**行う。旧アプリ終了時にRAM上のモデルと追加配置が消える。他のクライアントを停止し、外付けCacheの接続と照合を確認する。USB上のランチャーはそのまま使う。LANはMacとNUCを直接接続し、モデルは平文で転送する。

```bash
python3 -I -B -u "$x/switch32.py" "$efi" --sha256 "$sha" --log "$d/board.log"
python3 -I -B -u - <<'PY' | tee "$d/limits.log"
import sys
sys.path.insert(0,"experiments/2026-12-29-nuc-qwen4-smp")
import bench
from channel import client
from layout import require
with client() as q:
    n,state,wide=q.hello()
    require(n==0 and wide and q.session_supported(),"probe order")
    for length in (8193,32768):
        cmd=f"Q4 TEST fast 4 {length}"
        resp=q.ask(cmd)
        print(resp)
        require(resp.startswith(cmd+" "),"unexpected probe")
        stats=bench.stats(resp[len(cmd)+1:].split(" ",1)[1],4)
        require(all(stats["entered"]),"no cross-core test")
    q.state(state)
    require(q.status()==(0,1,1),"unexpected model state")
print("Q4_LIMITS_OK")
PY
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log" | tee "$d/transfer.progress"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log"
```

491ページの照合が終わったら[実機比較](board.md)の出力先を `out="$d/bench"` とし、短文と開発用4Kから順番に実行する。短文試験で追加配置を準備した後、HTTP/SSE経由でも検査する。HTTP検査は専用アダプターへ合成した会話ヘッダーを渡し、NUCが生成した実際の応答を使う。OpenCodeの画面は起動しない。

```bash
python3 -I -B "$x/client_check.py" --board --slots 2 > "$d/client.json"
```

実機の計測中に別のクライアントを起動しない。試験を終了したら会話用の状態を解放し、通常ASKと固定16位置の復帰を検査する。

```bash
python3 -I -B "$x/regression.py" --board
./nuc/NUC-Qwen4.command --status
```
