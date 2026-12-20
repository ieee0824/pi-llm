# WhiteMatter 45M

100M版の各層のFFNを4,352から1,152チャネルに統合した。前の拡大時に作った複製の元番号は `i % 1152`。gateとupは元番号の行を残し、downは対応する列を足した。拡大後に全層を更新したため、統合前と数値的に完全には一致しない。語彙8,192、幅1,152、5層、共有KVチャネル2は共通。総パラメータは100,653,780から45,357,780に減った。

## 使い方

```sh
make test-merged
build/pillm usb --ping
build/pillm usb "ある日、黒猫は"
build/pillm usb --replay
```

起動イメージは `build/merged/kernel.img`。100M版の起動ファイルは `build/hundred/kernel.img`。識別応答は45M版が `ja-wm45 stats-v1`、100M版が `ja-wm100 stats-v1`。共通の語彙ファイルは [tokens.json](../hundred/tokens.json)。通常は12〜32トークン生成する。初回起動時の実機検査は `build/pillm usb --check`。

## 学習と比較条件

100M版のFP32チェックポイントと[青空文庫の教材](../hundred/manifest.json)を使用。当時の学習にはMacのMLXを使用した。2つの候補はそれぞれ統合直後の重みから開始し、全パラメータを更新した。バッチ8、各区間63トークン、最長320ステップ。40ステップごとに学習に使わない64区間の近似損失を比較した。

- 最初の候補は前回使わなかった各作品の部分から作った。長編の比率が高い。
- もう一つは検証作品の著者5名に絞り、学習用の別作品から各人最大650区間を抽出してシャッフルした。前回の学習本文を含み、区切り位置を変更した。旧データと全63トークンが一致する区間を除外した。同じ作者の別作品への適応を評価しているので、未知の作家への改善は分からない。

精度比較にはモデル選択や照合用のデータから分離した128区間を使用した。MacでPiと共通のINT8推論コードを実行し、正しい直前のトークンを毎回入力して、次トークン正解率と負の対数尤度（NLL、自然対数）を測った。候補制限、温度補正、終了記号は採点に含めない。区間単位の再標本化による95%区間は同じ作品内の相関を考慮しない参考値。

QEMU速度比較は `make fixed-pair`。同じ書き出しで各16トークンを生成し、実行順序を交互に入れ替えて各4回の中央値を比較する。測定用の `fixed.img` だけ終了条件を変更した。計測時間は生成中の推論とサンプリングを含み、書き出し処理と出力送信は除外する。QEMUのタイマーはホストの負荷にも左右され、Piの実時間やCPUサイクルを再現するものではない。

## 再現

[100M版](../hundred/README.md)の教材と学習結果を使う例。2条件とも統合直後の同じ重みから始める。

```sh
make cli
build/pillm prepare fold build/train/wide100/model.safetensors
for task in merged authors; do
  build/pillm train "$task" --seed 100 --batch 8 --steps 320 --init build/prepare/merged/fold.safetensors --run "$task"
done
build/pillm prepare quantize merged build/train/authors/model.safetensors
build/pillm prepare reference merged build/train/authors/model.safetensors
```

変換結果は `build/prepare/merged/` に出力する。以下は公開済みの重みの採点、保存した実験結果の集計、QEMU検証を行う。

```sh
make score-original score-merged
make report
make test-merged
make fixed-pair
```

## 結果

| INT8モデル | 正解数 / 8,064 | 次トークン正解率 | NLL |
|---|---:|---:|---:|
| [100M](100M.log) | 1,823 | 22.61% | 5.06028 |
| [統合直後](fold.log) | 1,825 | 22.63% | 5.06052 |
| [45M・作家別の追加学習後](45M.log) | 1,904 | 23.61% | 5.01330 |

統合だけではほぼ同じで、改善は追加学習後に見られた。[最初の候補](train.log)の検証損失は5.08575、[作家別](authors.log)は5.00961。後者の320ステップ版を採用した。[比較詳細](comparison.log)と[ARM検証](tests.log)。統合直後の採点には、上の fold の直後に `build/pillm prepare quantize merged build/prepare/merged/fold.safetensors` を実行し、出力された `build/prepare/merged/weights.bin` を `build/merged/fold/weights.bin` に置いて `make score-fold` を実行する。

[QEMUの固定長比較](qemu.log)では100M版5.563、45M版10.733トークン/秒で1.93倍。初代Pi Zero Wでは[前回の100M](../hundred/hardware.log)と[今回の45M](hardware.log)に同じ4件を同じ順序で送信。生成時間の合計で割った速度は2.19から4.98トークン/秒（2.28倍）、3.22から7.24文字/秒。応答完了の平均は13.51秒から6.01秒。実機は別の起動で生成長が異なる。両者で同じ続きが出たロボットの入力は15トークンで6.545秒から3.051秒に短縮された。

[追加2件](recheck.log)は毎秒4.96、3.79トークンで、4件の集計に含めていない。速度低下の原因は未確認。SD上の45M版のSHA-256は `1bbb3ce519911d8c3aa0c16a75e5af7d2864d0fe480d13700bf7e75c69bcad65`。
