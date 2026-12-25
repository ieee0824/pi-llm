# Qwenを1問送ったときの時間を分ける

[研究ノート](../2026-12-25-qwen-end-to-end.md)に仮説、先行研究、実行順、失敗、結論を記載した。対象はQwen2.5-Coder-0.5B-InstructのQW41 C、24層、4,096位置、BF16 KV。速度は既存のPi Zero Wでの実測。今回、Macで古いログと機械語を調べ、QEMUで入力再利用を検査した。

## 過去の結果を検算する

リポジトリ直下で実行する。GoとBashだけで、モデル、実機、USB接続、ネットワークは不要。既存の[15 tok/s の記録](../2026-12-25-qwen-15tps/README.md)と [10 tok/s の記録](../2026-12-25-qwen-10tps/README.md)、最初の[転送ログ](../2026-12-24-qwen-coder-zero/transfer.log)、`ja/sarashina` のQPU命令ファイルを読む。実機測定用の未使用入力は読まない。

```sh
x=experiments/2026-12-25-qwen-end-to-end
bash "$x/verify.sh"
```

- [issue.sh](issue.sh) は既存の[命令インタプリタ](../2026-12-23-sarashina-q4-gpu/qpu/kernel_test.go)をビルド用の隠しディレクトリにコピーし、命令発行直前に計測関数を呼ぶ1行を追加する。元ファイルは編集しない。[issue_test.go](issue_test.go) の合成データで計数し、[保存した値](results/issue.tsv)と照合する。制御フローと操作を数える。タイミング、メモリ階層、VC4の丸めを再現するシミュレータではない。
- `go test` はプレフィックス、バッチ境界、間隔の統合、不完全データやクロック異常の拒否を検査。保存した全ログから下記の集計を再生成し、ファイルをバイト単位で比較する。
- [過去ログの一覧](main.go) の `trio / tight / fast / read2` はそれぞれ `-pair.log` の2問に `-prior.log` の3問を順に連結したもの。`read2` は `make qwen-trio-stream` に相当する選定済みの探索候補。Pi実機の結果は事前に記録されたもの。入力が違う、採用IDが違う、応答数が足りないといった場合は集計を中止する。

### 任意の場所に集計を再生成する

```sh
x=experiments/2026-12-25-qwen-end-to-end
go run -buildvcs=false "./$x" -out build/qwen-end-to-end/offline \
  -sim "$x/qemu" -issue "$x/results/issue.tsv"
```

`-sim` を省くとQEMU検査が、`-issue` を省くと命令単位の分析が省かれる。別の設定で比較するときは出力先を分ける。`-out` に出す集計ファイルと、命令検査が出す `issue.tsv` は別。

## 同じQEMU実験を再実行する

[Macでの準備](../2026-12-25-qwen-15tps/README.md#macでのビルドとqemu)で `build/qwen/boot/model.sfm`、トークナイザ、`build/pillm` を用意しておく。このときのモデルのSHA-256は `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`。今回使った `read2/boot/kernel.img` は `a236b689539acbaf55b693619c318a067623544c8d8b478bb6c558abaf85b1ae`、CRC `702fbcd6`。ビルド環境が変わる場合は新旧のCRCを区別する。

```sh
x=experiments/2026-12-25-qwen-end-to-end
y=build/qwen-end-to-end
t=experiments/2026-12-25-qwen-15tps
# すでに検査したread2があれば再ビルドを省ける
bash "$t/build.sh" read2
bash "$x/prefix.sh"
bash "$x/prefix.sh" build/qwen-15tps/read2/boot/kernel.img suffix
bash "$x/issue.sh"
go run -buildvcs=false "./$x" -out "$y/replay" -sim "$y" -issue "$y/issue.tsv"
diff -u "$x/results/prefix.tsv" "$y/replay/prefix.tsv"
diff -u "$x/results/suffix.tsv" "$y/replay/suffix.tsv"
```

[キャッシュあり・なし](prefix.sh) で `pillm dev sim --qwen --trace --length 3` を分けて起動。実際のGPUは使わず、QEMUのCPUのみ。熱、周波数、USBタイミングは実測から分離する。追加の `suffix` は出力が変わる対照。出力IDのほか終了条件、点数、直前と共通の入力位置、16位置ごとの完了境界を確認する。

## ファイルの見方

|集計|見るもの|
|---|---|
|[timing](results/timing.tsv)、[stages](results/stages.tsv)、[horizon](results/horizon.tsv)|計時全体、区間と比率、8個目・32個目・最終まで。through=0はログの最後。stagesのffnとattn_blockは小計。|
|[cadence](results/cadence.tsv)、[prices](results/prices.tsv)|1個の間隔と成功ペアを統合した間隔、fastでの成功と棄却の別計測。|
|[qpu](results/qpu.tsv)、[arm](results/arm.tsv)、[search](results/search.tsv)|幅別の実機計数、同時実行との重なり、候補の採点。FFNの末尾を含めたQPU全体と通常のARM投入は範囲が異なる。|
|[issue](results/issue.tsv)、[dispatch](results/dispatch.tsv)|Macでたどった発行命令。steps_jobは1基1ジョブ。steps_per_qpuは24層、FFN主要部だけ。1・2位置のcounter_delta_pctは実機の発行カウンタとの差。|
|[prefill](results/prefill.tsv)、[prefill_work](results/prefill_work.tsv)|末尾の埋め草と初回時間、同じ順で再利用した場合の発行数。処理位置を4か2の組へ切り上げた値と実入力数は別。|
|[repeat](results/repeat.tsv)、[replicates](results/replicates.tsv)|同一入力の再送とサンプリング、別の4問3巡。|
|[prefix](results/prefix.tsv)、[suffix](results/suffix.tsv)|QEMUでの新規6入力×2設定。括弧内の数は各バッチで最後まで処理した累計の位置。|
|[windows](results/windows.tsv)、[halves](results/halves.tsv)|長文の出力時刻と近似区間。後半の区間は別試行からの差し引き。|
|[setup](results/setup.tsv)、[limits](results/limits.tsv)、[budget](results/budget.tsv)|更新時だけかかる時間、15 tok/sに必要な差、他を固定した条件付き試算。|
