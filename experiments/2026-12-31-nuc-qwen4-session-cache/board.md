# 会話キャッシュの実機比較

[実験記録](../2026-12-31-nuc-qwen4-session-cache.md)と[判定条件](../2026-12-31-nuc-qwen4-session-cache-plan.md)を参照。合成した入力ID列と固定の会話履歴を使う。先行要求の実際の出力を後続入力へ埋め込む処理はない。モデルの出力をコマンドとして実行しない。

## Macで確認

リポジトリ直下で実行する。単体テストにNUCとモデルは不要。`--offline` は[固定語彙と参照ツール](../../nuc/QWEN4.md)で全入力を符号化し、長さ・共通部分・保存候補・重複の有無を検査する。

```sh
x=experiments/2026-12-31-nuc-qwen4-session-cache
python3 -I -B "$x/test_session_board.py"
python3 -I -B "$x/board.py" --offline
```

## 実機の前提

署名付きで検証した会話対応EFIをNUCで起動し、Q4_K_M全491ページの転送を完了させる。CPU 4本、`nt-ar-bc-du16-tvfast`、`mix4` を使う。追加配置がなければ最初の測定前に準備する。ほかのNUCクライアントを停止する。ビルドごとに新しい出力先を選び、同じEFI・モデルの各段階で共有する。出力先の例を以下に示す。

```sh
out=build/nuc/qwen-moe/smp/session1/bench
caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage smoke
caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage dev4k
```

- `smoke` は96入力・上限1と128入力・上限4。無効時の詳細照合、1点と2点の詳細照合および通常計時、従来の固定16位置を確認する。分岐時は先頭79位置が同じ入力を作り、1点で0、2点で64位置の復元を確認する。元の入力に戻る操作、全く同じ入力の再送、会話識別子の変更も含む。
- `dev4k` は4,066入力・上限1から4,182入力・上限8への追記。1点と2点の通常計時を各1回行う。両方式とも4,048位置を復元する想定で、速度は探索値。

## 未使用課題での照合と計時

開発用の結果から保存点数を1または2に固定。以下は1の例。最初の `parity` が設定を記録し、途中での切り替えを拒否する。各段階でエラーが出た場合は後続の測定を停止する。

```sh
slots=1
for task in jp tool; do
    caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage parity --case "$task" --slots "$slots" || break
    caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage timing --case "$task" --slots "$slots" --pairs 4 || break
done
python3 -I -B "$x/board.py" "$out" --stage report
```

- `jp` は日本語のGoコード依頼、`tool` はツール結果を含むPythonコード依頼。両方とも4,066入力・上限1から4,182入力・上限400へ追記。先頭4,059位置の一致で4,048位置再利用を期待する。
- `parity` は無効と有効の各1組。全予測の上位2件のIDと得点ビット、終了条件、経路と全得点のダイジェスト、先頭予測の全得点の生バイトを比較する。各CPUの状態保存と復元を検査する。
- `timing` は同じ入力で監査を切り、無効をA、有効をBとして AB・BA・BA・AB。各A/Bの実行前に履歴を消去し、先行要求と追記要求を別々に測る。無監査時も上位2件のIDと得点ビット、終了条件が一致することを確認する。`--pairs 1` の後で `--pairs 4` にすると、完了分を飛ばして残り3対を測定する。

## 長文の境界検査

各条件とも会話再利用無効で最終入力全体を1回測り、有効で先行要求と最終入力を1回ずつ詳細照合する。上限は1予測。短縮時間の代表値には含めない。32Kの確認は数時間かかる。

```sh
caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage edge8k --slots "$slots"
caffeinate -i python3 -I -B -u "$x/board.py" "$out" --stage edge32k --slots "$slots"
```

## 記録と中断からの再開

- 実行ごとに `.partial` へ1要求ずつ追記相当の更新を行い、全手順の合格後に `.json` へ切り替える。正常終了時には会話状態を消去し、詳細照合なし、固定16の再利用有効に戻す。中断後は原因とNUCの状態を確認し、同じ引数に `--retry-arm` を付けて中断記録を退避し、その条件を先行要求から再実行する。通信異常時に自動再送しない。
- `.ref.json` には合成テストの照合情報を保存する。`.f32` は先頭予測の比較用で、ビルドディレクトリ内に留める。
- `first_s` はASK送信直前から最初の予測受信、`total_s` は同じ時点からEND受信。`wall_s` はセッションの問い合わせ、DONE、結果確認を含む `q.decode` の時間。OpenCodeのHTTP待ちやトークン化は含めない。監査時の `wall_s` には全得点転送も入る。継続速度 `tps` は最初の予測から最後の予測までの時間を使い、表示した個数から先頭1個を引いて割る。400個未満の出力を400個に換算しない。
- `report` は両確認系列の計時を集計する。4対が揃うまでは `timing_pass` が未判定。通常実行での初回構築時間増、追記の初回予測短縮、勝敗、継続速度、UEFI空きメモリの差を使う。最終判断には、各系列の詳細照合、長文、異常系とOpenCode実行時の確認も必要。

## 集計の再検査

実機試験後、同じトークナイザーを使って合成入力を再現し、保存済みの計測結果と照合する。全条件の設定と順序、復元位置、予測、終了条件、SIMD状態、監査時の得点と専門家選択のダイジェスト、先頭得点の保存バイトを再検査する。結果ファイルにはトークン列、鍵や識別子を含めない。短文・開発用4Kだけを先に検査する場合は `collect.py` に `--development` を付ける。

```sh
python3 -I -B "$x/collect.py" "$out" > "$x/measurements.json"
python3 -I -B "$x/board.py" "$out" --stage report > "$x/results.json"
```
