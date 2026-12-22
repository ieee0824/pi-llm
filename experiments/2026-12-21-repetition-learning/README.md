# 自分で書いた反復を負例にする

[仮説と実行記録](../2026-12-21-repetition-learning.md)にある3試行。重み・元の文章・生成全文はローカルの `build/repetition-learning/`。集計用はここに保存する。通常のCLI・ファームウェアでは専用の学習損失を使用しない。

## 再現手順

Mac、Go、Metal、Cの文字選択を使う。[主実験](../2026-12-21-prune-grow/README.md)の資料、各 Target の最終重み・第12,288更新のAdamW状態と[ニューロンの検査](../2026-12-21-repetition-neurons/README.md)の3分割を先に用意する。前の実験で使用した文章と同じ部分を再度試験に使わないため、切り出し元のWikipedia、青空文庫、`build/yamanote-names-wiki/`の断片が必要。新規再現では前の出力のない作業コピーを使う。完了した学習・評価は再実行時にハッシュを照合して再利用する。

```sh
export CGO_ENABLED=1
repetition_learning_test() {
    go test -buildvcs=false -count=1 -v -tags metal,pixelsampler -timeout 20h ./internal/train -run "^TestRepLearn${1}$"
}

shasum -a 256 -c experiments/2026-12-21-prune-grow/experiment-code.sha256
shasum -a 256 -c experiments/2026-12-21-repetition-learning/code.sha256
LEARN_DATA=1 repetition_learning_test Data
shasum -a 256 -c experiments/2026-12-21-repetition-learning/data.sha256
LEARN_CHECK=1 LEARN_PAIRS=1 PG_TILE=1 repetition_learning_test '(Loss|Extreme|Pairs|Sites|Threshold)'
LEARN_TRAIN=42,77,123 PG_TILE=1 repetition_learning_test Train
LEARN_EVAL=42,77,123 repetition_learning_test Eval
LEARN_SUMMARY=all repetition_learning_test Summary
```

集計だけ検算するには `LEARN_SUMMARY=archive repetition_learning_test Summary`。保存した入力と生成文のハッシュだけから元の文や反復の位置を復元することはできない。文章から数え直すには元資料とモデルが必要。

## 数え方

- [試行別](scores.csv)、[3試行の平均と標本標準偏差](overview.csv)。`any` は48字以内に一度以上反復、`terminal` は最後で成立した本数。`dup4_pct` は1本45か所で2回目以降に出た4文字列の比率。BPCと正解率では各断片64文字全てを採点する。`reused` は直前の1文字と次の正解文字の組が、すでに入力された部分に少なくとも一度含まれていた場合。`swap_cost_bpc` は最初の24文字を替えたときの、後ろ24文字の損失の増分。
- [対応する書き出しの比較](paired.csv)、[差のばらつき](changes.csv)、[判定](verdict.csv)。モデル名の順に左から右を引く。`resolved` は右だけで発生、`induced` は左だけで発生。`both` は両方で発生した本数、そのうち `different_cycles` は最初に検出した繰り返しが循環移動を除いて異なる本数。[周期の集中](cycles.csv)も同じ単位。
- [関係を問う場合](roles.csv)は1組に2問あり、各問で正解候補のスコアが別候補を上回れば正答。両方向正解と、一方向ずつの対数オッズを足すと正になる組を区別する。[質問なし](loans.csv)は借りた人を候補の基準にしている。誰が次に言及されるのが正解かは決めていない。
- [重みと順番の照合](checks.csv)、[訓練の各区間](training.csv)、[資料の内訳](sources.csv)。各ブロック256更新。負例に与えた回数と、モデルが実際に異なる書き出しで反復した本数を区別した。`ul_nats_sum` は負例の損失の総和で、目的関数の係数を掛ける前の値。初回ブロックの同一性は重み・AdamW状態・生成列・負例提示順・損失を使って点検する。
