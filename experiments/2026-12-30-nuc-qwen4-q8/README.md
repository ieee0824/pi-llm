# 同じ出力を保ったまま Q8_0 の処理時間を比べる

[仮説と判定基準](../2026-12-30-nuc-qwen4-q8.md) ・ [段階別の数値](tables.md) ・ [続きの複数行列実験](../2026-12-30-nuc-qwen4-joint/README.md) ・ [ターミナルの使い方](../../nuc/QWEN4.md)

対象は Qwen4-35B-A3B の Q4_K_M。モデル中の Q8_0 行列、入力の変換、重みを使い回す範囲を変更した。モデルファイル、計算する専門家、FP32 の履歴、貪欲生成は共通。h と j は測定用の EFI の区別。g は PR #47 時点。速度を比較する際は各 EFI 内の対照を使う。

## 保存済みの結果の再計算

リポジトリのルートで実行する。Python 3.11 以上を使用。ネットワーク、実機、モデルや鍵は不要。

```bash
set -eo pipefail
q=experiments/2026-12-30-nuc-qwen4-q8
j=experiments/2026-12-30-nuc-qwen4-joint
python3 -I -B "$q/test_q8.py"
python3 -I -B "$j/test_joint.py"
python3 -I -B "$q/reproduce.py" h | cmp - "$q/tables.md"
python3 -I -B "$q/reproduce.py" j | cmp - "$j/tables.md"
```

`reproduce.py` は実験時のバイナリの SHA-256 を各検査ログに照合する。次に転送と単体測定を再生し、各段階を実行順に再計算する。手元にない秘密鍵や EFI を復元するものではない。各段階の `wire.log` は送受信の記録、`runs.jsonl` は試行順、時間、トークン、上位の得点ビットとダイジェスト、`summary.json` は分布・周ごとの勝数・判定。確認用の `reference.json` に Mac の独立した出力を保存する。重み、署名鍵、起動バイナリ、初回の生スコアは含めない。

- `Q4 PHASE` の 6 整数は初回までと全体について、モデル内・そのうち Q8・さらにそのうち入力変換を順に表す TSC 差分。各区間は入れ子で、足し合わせない。後続は全体から初回分を引く。後続の分母には停止を含めた予測数から 1 を引いた数を使う。
- Mac 受信時刻は質問送信直前から。初回は最初の予測まで。継続表示は先頭を除いた表示トークン数を最初から最後の予測までの秒数で割る。停止用トークンは表示数に含めず、受信に要した時間は含める。全語彙を読み戻す時間と接続準備は外す。
- 計時とは別の詳細試行で、選択した 8 専門家と係数、全予測の全語彙の FP32 得点を照合する。各計時試行でも最初の全語彙、毎回の上位 2 件の ID・得点ビット、停止位置、全 CPU の復元を検査する。Mac の参照実装との比較は出力を対象とする。
- `--raw` は実験用の非公開ディレクトリの初回スコアとトークン化の再検査用。公開用ログの再生では付けない。テストに使った JSON、スコア、ログは上書きしない。

## 再測定用の準備

[前回の準備手順](../2026-12-29-nuc-qwen4-smp/README.md)に従い、変数 `p s g d w stage keys efi sha` と環境変数を設定し、固定した数学定数・モデル・実機専用鍵を用意する。現在のソースは [4 位置版 k](../2026-12-30-nuc-qwen4-block4/README.md) で、h と j の全方式を含む。h と j は実際には別々に仮想機を通し、切替ごとに重みを転送した。k を新規に試す際は両実験を同じ起動で再実行できる。新規にビルドした EFI に保存済みの SHA を流用しない。

```bash
set -euo pipefail
q=experiments/2026-12-30-nuc-qwen4-q8
j=experiments/2026-12-30-nuc-qwen4-joint
bash "$p/build-reference.sh"
ref="$w/reference"
python3 -I -B "$q/image.py" "$efi"
python3 -I -B -u "$j/bochs_joint.py" build/nuc/25/bochs "$efi" "$d/bochs-j"
python3 -I -B -u "$p/verify_boot.py" "$stage" "$keys" "$efi" "$sha" \
  "$d/boot-j.console" "$d/boot-j.log"
```

例は確認済みの旧版 `old` が g の場合。旧版が h の場合は `source_flag=--from-q8`。j から k に進む場合は `source_flag=--from-joint`。旧イメージは実際に常駐しているアプリに合わせる。署名付きの仮想機検査、機能確認、実機へ送るバイナリのハッシュ照合を行う。

```bash
source_flag=--from-batch
oldsha=$(shasum -a 256 "$old" | cut -d' ' -f1)
python3 -I -B -u "$s/vm_switch.py" "$stage" "$old" "$efi" "$sha" \
  "$d/switch.console" "$d/switch.log" --old-sha "$oldsha" "$source_flag"
python3 -I -B "$s/switch.py" "$efi" --sha256 "$sha" --check "$source_flag"
```

## 直結 NUC での測定

下記は常駐しているアプリを終了し、RAM にある重みを解放する操作を含む。Mac と専用の有線ケーブルで直結して、同時に接続するクライアントは 1 つに限る。仮想機の全検査に合格し、物理的な接続先を確認したうえで、専用ランチャーが起動している NUC だけを使う。全 491 区画を平文で送り RAM に置く。USB・BIOS・内蔵ストレージには書き込まない。アプリが止まったり状態の照合が失敗した場合は後続の測定を行わない。

```bash
python3 -I -B -u "$s/switch.py" "$efi" --sha256 "$sha" "$source_flag" --log "$d/board.log"
python3 -I -B -u "$q/micro.py" "$d/micro" --run
python3 -I -B -u "$j/probe.py" "$d/probe.log" --run
caffeinate -i python3 -I -B -u "$p/measure.py" transfer "$d/transfer.log"
python3 -I -B "$s/analyze.py" transfer "$d/transfer.log"
for phase in kernel input edge; do
  caffeinate -i python3 -I -B -u "$q/q8study.py" "$d" "$phase" --run --raw
done
caffeinate -i python3 -I -B -u "$q/q8study.py" "$d" confirm --run --raw --reference "$ref"
if python3 -I -B -c 'import json,sys; sys.exit(not json.load(open(sys.argv[1]))["recheck"])' "$d/confirm/summary.json"; then
  caffeinate -i python3 -I -B -u "$q/q8study.py" "$d" recheck --run --raw --reference "$ref"
fi
```

`kernel` は逐次入力で 6 方式、`input` は選択したカーネルで入力のまとめ方 3 方式、`edge` は境界と最大長の正しさのみ、`confirm` は未使用 2 問。詳細照合を毎回先に行い、順序の異なる周から選ぶ。確認で入力だけが通ったときに限り、旧カーネルで `recheck` を行う。各段階の後に `--run` と `--reference` を外すと、指定した段階までを再生できる。Mac の出力を再生成する場合は未使用の参照出力先が必要。
