# Macの通常対話とNUCの継続生成

[事前計画と判断](../2026-12-30-nuc-qwen4-terminal-load.md)・[未使用の2問](questions.json)・[時間を空けて6件ずつ](tables.md)・[過去と同じ2問を連続で8件](same.md)

## 記録から再計算する

リポジトリのルートから次を実行する。NUC、Cache、重み、実行用の鍵を使わない。

```bash
set -euo pipefail
k=experiments/2026-12-30-nuc-qwen4-terminal-load
python3 -I -B "$k/test_terminal_load.py"
python3 -I -B "$k/audit_prompts.py" "$k/results"
python3 -I -B "$k/terminal_report.py" | cmp - "$k/tables.md"
python3 -I -B "$k/same_questions.py" | cmp - "$k/same.md"
```

再生はサーバーの全受信行とクライアントの要求を検査し、時刻は各回の記録を使用する。事前の詳細照合は行ごとの大量の先頭得点を除き、ダイジェスト、経路、上位2件、CPU保護、構成を検査する。公開記録に含めない先頭得点の生データは実機用の保存先で `--raw` を付けて照合できる。通常の対話では先頭全得点の転送を要求しない。各回の受信直後の時刻は `runs.jsonl` に記録し、出力はテキストとしてのみ扱う。

## 実機で再現する場合

[前の比較](../2026-12-30-nuc-qwen4-sustained/README.md)の版 p とRAM配置を維持する。起動し直す必要はない。専用LANに接続し、他のクライアントから同じNUCへ接続しない。既にモデルが常駐していれば、[Macの語彙処理](../../nuc/QWEN4.md#モデルが実機のramにある場合)だけで動く。

この記録に使った [EFI p](../2026-12-30-nuc-qwen4-contiguous.md) は16,734,208バイト、SHA-256 は `ce9d79590caa67592b7bdf937b5ea7b5ae7aff67bbe76159172533c355eba755`。後から追加した [版 r の送信試験やQ8の処理](../2026-12-30-nuc-qwen4-steady/README.md#版-r-の検査) は使っていない。別のビルドで再現する場合は、同じ計算方式を指定しても異なる実験として区別する。

以下で `v` に新規の保存先を指定する。既存の記録は置き換えない。

```bash
set -euo pipefail
k=experiments/2026-12-30-nuc-qwen4-terminal-load
v=build/nuc/qwen-moe/smp/line/terminal-load
test ! -e "$v"
caffeinate -i python3 -I -B -u "$k/audit_prompts.py" "$v" --run --raw
caffeinate -i python3 -I -B -u "$k/terminal_load.py" "$v" --run --raw
python3 -I -B "$k/terminal_report.py" "$v" --raw
caffeinate -i python3 -I -B -u "$k/same_questions.py" "$v" --run
python3 -I -B "$k/same_questions.py" "$v"
```

最初に従来の4スレッド方式と選抜した方式で新しい2問を比較する。続いて通常対話に戻し、最初の1件で共通16位置を用意してから、各組に入る前に60秒ずつ待つ。この休止は `terminal_load.py` だけの測定条件。対話アプリと最後の8件では休止を設けない。ターミナルへの出力先をメモリ上の文字列にして、逐次復号を含めた処理を実行する。実際の画面の描画は計測しない。

通常の質問にはリポジトリのルートから `./nuc/NUC-Qwen4.command --limit 128` を使う。終了は `/detach`。各行は独立した質問で、重みと共通の冒頭16位置はNUCのRAMに残る。
