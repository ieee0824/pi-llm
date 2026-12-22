# Goで再学習する

リポジトリ直下で `make cli test-go`、`build/pillm train --help` を実行する。Go 1.25以上、FP32を使用。既定はCPU。Python・MLXは不要。Pi側のCとアセンブリは従来通り。

## MacのGPUで学習する

Metal対応MacとCommand Line Toolsが必要。既存のCPU版と別にビルドする。

```sh
make prepare cli-metal
build/pillm-metal train ja --device metal --batch 4 --tokens 32 --steps 10 --run ja-gpu
build/pillm-metal train wm --device metal --batch 4 --tokens 32 --steps 10 --run wm-gpu
```

Goでバッチ単位の演算順序を組み、cgoとObjective-C経由でMetalシェーダーを実行する。順伝播、損失、逆伝播がGPU、教材選択、AdamW、検証、保存がCPU。CPU版と保存形式は共通で、`--resume` 時にデバイスを変更できる。演算順による丸め誤差がある。`config.json` は初回のデバイス、`metrics.json` は直近のデバイスを記録する。

通常のTransformerとWhiteMatterが対象。句生成タスク（phrase）、`--names`、各種 `fit-*` はCPUを使う。Metalの作業領域は最大2 GiB。超過時はバッチや言語モデルの系列長を小さくする。GPUが利用できない場合はエラーで停止する。[M2での比較と再現手順](experiments/2026-12-20-metal.md)を参照。

WhiteMatterでは各巡回で対象の偶数位置または奇数位置だけをまとめて計算し、最後の2巡より前では未使用の第5層出力を省く。`--device metal` で自動的に有効になる。[最適化前後の速度とメモリ使用量](experiments/2026-12-20-metal-parity.md)に比較手順を記載した。

## Pixel式の入出力を比較する

青空文庫を用意して、約1MのWhiteMatterでA（文字＋未登録時バイト）、B（バイト）、C（固定3バイトRGB）、D（UTF-8階層）を比較する。[実験記録](experiments/2026-12-20-pixel.md)に評価条件と結果がある。

```sh
make cli cli-metal prepare-books
build/pillm-metal train pixel --run pixel-demo --modes ABCD --steps 64 --seeds 3
build/pillm pixel build/train/pixel-demo/D-42 '吾輩は猫である。'
build/pillm pixel --sample build/train/pixel-demo/D-42 '吾輩は猫である。'
build/pillm pixel --bench build/train/pixel-demo
```

`--modes D --seeds 1` でDだけを学習できる。学習はMacのMetalを使い、各方式・シードの最終重みと符号化情報を同じ名前の `.safetensors` と `.json` に保存する。生成は両ファイルを使い、GoのCPU版で実行する。既定は貪欲生成、`--sample` は温度1で乱数を固定する。生成した部分を引用符で囲み、表示用に置換する前の不正バイト数と未完の末尾を報告する。AdamWの内部状態を含む途中再開には未対応。

### 学習曲線と別の評価窓での比較

```sh
build/pillm-metal train pixel --modes ACD --steps 3072 --seeds 3 --curve --run pixel-long
build/pillm-metal train pixel --modes ACD --steps 1024 --seeds 3 --curve --cooldown-from build/train/pixel-long --run pixel-cool
build/pillm-metal pixel --compare build/train/pixel-long > build/train/pixel-long/comparison.jsonl
build/pillm-metal pixel --compare build/train/pixel-cool > build/train/pixel-cool/comparison.jsonl
```

`--curve` は64更新目、以降256更新ごと、最後の更新で開発用128窓を採点する。`curve.csv` の train は直前の測定からの区間平均、dev はその時点の重みでのBPB。最小の開発BPBを記録した重みを `best/` に保存し、最終重みは実行ディレクトリ直下に保存する。

`--cooldown-from` で前の実行の最終重みを読み込む。追加更新数を `--steps` で指定し、同じ教材とシードでデータの選択を前回の続きから始める。AdamWのモーメントは新しく初期化する。学習率を8更新かけて0.0005に上げ、余弦減衰で下げる。追加中の評価間隔は128更新で、`best/` は追加分の中での最良となる。`--seed 43 --seeds 1` でシードを個別に指定できる。

`--compare` は同じ5作品から開発窓に重ならない256窓を抽出し、各モデルの最良版と最終版のBPB、次の1文字の完全一致数をJSON Linesで出力する。最良版には先頭32窓の貪欲生成とサンプリングを含める。シード42の末尾3例は共通プロンプトで、32窓の集計からは除く。[実験記録](experiments/2026-12-20-pixel-long.md)を参照。

## 保存と再開

[READMEの関係モデルの例](README.md)を途中で止める場合、次のように実行できる。

```sh
build/pillm prepare exercises
build/pillm train kin --batch 64 --steps 405 --run example42
build/pillm train kin --batch 64 --steps 2025 --run example42 --resume
build/pillm train fit-kin example42
build/pillm score-kin build/train/example42/fit-kin.safetensors
make test-kin KIN_WEIGHTS=build/train/example42/fit-kin.safetensors
```

- 通常の学習は既定でシード42、バッチ4、10ステップ。上の例は旧版のバッチ64、2,025ステップを指定している。`--steps` は通算の終了ステップ。既定の学習率はタスクごとの固定スケジュールに従い、終了ステップを短くしても圧縮しない。`--lr` に正の値を指定すると定数になる。
- 出力は `build/train/RUN/` 以下。新規学習で既存のディレクトリを上書きしない。`config.json` に学習条件、`metrics.json` に最終ステップと評価結果、`model.safetensors` に最終重みを保存する。表示される step の loss と acc はそのバッチの更新前の値。
- `state.bin` は重み、AdamWの一次・二次モーメント、ステップ、条件と教材の照合用ハッシュを含む。終了時と `--save-every N` ごとに一時ファイルから置き換える。再開時には同じ条件、教材、実行名を指定する。乱数列は先頭から同じ位置まで進める。途中保存では推論用ファイルは更新しない。
- `--init PATH` は新規学習に同じ形状のFP32重みを読み込む。最適化の状態は初期化される。`--resume` とは併用できない。kin と複数人交換は名前埋め込みをシードから固定するため、元のシードも合わせる。
- `--validate N` で終了時の評価行数を指定する。既定で言語モデルは評価集合の先頭1バッチ、identity は未学習の24問。0で省略。kin の全文評価は調整後に score-kin を使う。学習中の評価による最良重みの選択は行わない。
- `fit-*` は凍結したモデルに対する短い別工程。再実行すると同じ名前の調整結果を更新する。元の重みは変更しない。

## 関係・交換・短文の教材

`build/pillm prepare exercises` で生成する。以下は `build/pillm train TASK` の TASK に指定する。標準Transformerは `--arch tf`、WhiteMatterは `--arch wm`。短文はtf、関係・交換の既定はwm。

|TASK|内容|
|---|---|
|identity|人物の同一性だけを答える簡易検査。240問で学習し、別の24問で評価|
|relation、trace|2人の箱の交換。traceは人物、交換前の所有者、色の3ラベルを学習。幅は `--width 8` が既定。relation は `--staged`、trace は `--repair --init PATH` も指定できる|
|trace --names MODE|旧版の同一性教材を組み込む訓練。plain、alias、only、drill、sphere、ico、extra を選択。extra は重み指定が必要。元の条件に合わせる場合はバッチ64。ico は1,620+135ステップ、extra は810ステップ|
|step、rotate、direct、multi-trace|3人・2交換。局所更新、回転を加えた局所更新、最終回答、逆順の途中ラベル。生成済みシード41〜43を使用。バッチ64、1,755ステップの rotate 後に `build/pillm train fit-swaps --seed 42 RUN` で再帰制御を学習し、fit-swaps.safetensors を出力|
|kin、mix-A、mix-O、mix-L、mix-P|所有・位置・親の局所更新。kin の fit-kin は1段の質問だけで制御2値を調整する。mix-Aは拡大した単一モデル、O・L・Pは各専門モデル|
|grammar、person、person3、person_aux、time、time3、time_shift、lex|日記の文法、人物、時系列、語彙を担当する専門モデル。person_aux は補助損失、time_shift は1ヘッドのキー位置をずらす|
|joint、large、large3|日記の全出力を単一モデルで学習|

複数の専門モデルを混ぜる場合、重みファイルを下の順で渡す。例では公開済みの重みを使う。自分で学習した場合は対応する model.safetensors に置き換える。

```sh
build/pillm train fit-mix --seed 42 mix42 ja/mix4/O_42.safetensors ja/mix4/L_42.safetensors ja/mix4/P_42.safetensors
build/pillm train fit-gate --person person3 --time time gate41 ja/phrase/grammar_41.safetensors ja/phrase/person3_41.safetensors ja/phrase/time_41.safetensors ja/phrase/lex_41.safetensors
```

fit-mix は混合比のみを調整した C.json と、2回のKV交換も学習した D.json を出力する。fit-gate はゲート用1,024件から直前の文字ごとの混合比を gate.json に保存する。既存の phrase と report は公開版を読み続ける。

## 物語と青空文庫

`make prepare` で ja、wm、ten の教材を作る。context、base、hundred、merged、authors には `make prepare-books` を使う。[青空文庫のZIPとモデル変換](MIGRATION.md)も参照。

```sh
build/pillm train ja --steps 1 --batch 1 --tokens 4 --run tiny-check
build/pillm prepare quantize ja build/train/tiny-check/model.safetensors
```

上は4位置だけを対象にした動作確認。全長学習では `--tokens` を外す。第3段階の変換コマンドは入力パスを省略すると従来の学習キャッシュを読むため、新しい重みを使うときは明示する。

|TASK|初期重みと旧版の規模|
|---|---|
|ja、wm、ten|通常版1M、WhiteMatter 1M、10M。初期化から学習可能。旧版のバッチ×ステップは順に16×1400、32×1024、64×768|
|context|同じ青空文庫教材で幅128のtfまたはwmを学習。32×1640|
|base|10Mを remap した hundred/initial.safetensors を --init で指定。32×1640|
|hundred|base を widen した hundred/wide.safetensors から学習。4×128|
|merged、authors|100Mを fold した merged/fold.safetensors から45Mを追加学習。通常版と著者限定版。各8×320|

100Mは重み・勾配・最適化状態だけで約1.6 GB、保存には1実行あたり約1.6 GBと一時領域を要する。CPUで各系列を順に処理するため、全量訓練には時間がかかる。

## 移行時の検査

- Goテストで逆伝播と数値微分、再帰制御、KV交換、未来の入力が過去の出力に影響しないこと、短い教材の学習、FP32再読込、再開結果の一致を確認。
- kin はシード42で初期化から学習。405ステップで保存して再開した重みは2,025ステップ連続実行とバイト単位で一致した。64ステップの制御調整後、MacとQEMUの双方で1,728問に全問正解。実機は未確認。
- identity 単独の簡易検査はシード42、バッチ32、1,080ステップでtfが19/24、wmが16/24。trace と名前教材を混ぜた旧実験とは条件が異なる。
- 公開済み専門モデルで fit-mix のC・D最終損失と旧版との差は各2×10⁻⁸未満。上記 fit-gate の混合比は最大絶対差1.5×10⁻⁷未満。
- 1M・10M・100M・45Mは各1系列、4位置、1更新と保存・再量子化を確認。大規模モデルの収束、過去の全条件の再現、MLXとの速度比較は未検証。GoとMLXは初期化・一部の乱数列・浮動小数点の演算順が異なる。

## Pixel AをPi Zero Wで使う

4,096文字＋256バイトのA方式に対応する。重みと同じ名前のJSONを用意し、拡張子を除いたパスを渡す。

```sh
make test-pixel-a PIXEL_A_MODEL=build/train/pixel-cool-42/best/A-42
```

`build/pixel-a/kernel.img` を従来のPi用SDの同名ファイルと差し替える。Mac側では同じビルドで作った `build/prepare/pixel-a/alphabet.txt` と `build/pillm` を使用する。USBデータ端子から接続後、次のコマンドで確認できる。

```sh
build/pillm usb --ping
build/pillm usb --replay
build/pillm usb '雨の降る夜'
```

FP32の4巡回推論。入力は1〜80トークン。未登録文字はUTF-8バイトに分ける。出力はUSB端末で文字が崩れないよう辞書の文字だけを候補にする。既定では温度0.8で上位20候補から抽選する。途中で別の要求を受けない限り112ステップを使い切る。入力がNトークンなら最初のN−1ステップで入力を読み進め、残りの113−N文字を生成する。句点では停止しない。Mac版でバイト候補が最大になった場合は結果が異なる。

温度・上位候補数・反復ペナルティ・乱数seedはビルド時に指定できる。入力ごとにseedをリセットするため、同じ入力を繰り返すと同じ出力になる。温度0は貪欲、上位候補数0は全候補、1〜64は指定個数。ペナルティは1で無効、1より大きい場合は直近16生成字に含まれる候補を抑える。[長文対策](experiments/2026-12-20-collapse.md)の既定設定を示す。

```sh
make test-pixel-a PIXEL_A_MODEL=build/wiki/repetition/8k2-A-42-4096 \
  PIXEL_TEMP=0.8 PIXEL_K=20 PIXEL_PENALTY=1 PIXEL_SEED=42 PIXEL_LOCAL=1 PIXEL_SUFFIX=1
```

上記の例にはローカルで学習した重みと同名JSONが必要。手元の重みに合わせて `PIXEL_A_MODEL` を指定する。`PIXEL_LOCAL=1` は16位置ごとに直近8トークンを再処理する。長い入力でも直近の文脈だけを保持し、計時には生成中の再処理も含む。`PIXEL_SUFFIX=1` は既出列の延長を抑え、1〜4字の同じ並びが4回連続する候補を除外する。意図的な連打にも作用する。[以前の抽選実験](experiments/2026-12-20-pixel-decoding.md)を再現するには両方を0にする。従来の貪欲生成はさらに `PIXEL_TEMP=0 PIXEL_PENALTY=1` を指定する。

### Pixel Aで長く生成する

[追加学習とQEMUの記録](experiments/2026-12-20-long-generation.md)に対応する設定。長い窓を使うには、その長さで学習した重みが必要。元の16位置用の重みで窓だけを広げると予測精度が落ちる。

```sh
PIXEL_EXTENDED=edge make test-pixel-sequence \
  PIXEL_A_MODEL=build/long-ja/final/model \
  PIXEL_WINDOW=256 PIXEL_OVERLAP=64 PIXEL_GUARD=1 \
  PIXEL_TEMP=1 PIXEL_MIN_P=0.05 PIXEL_K=20 PIXEL_SEED=42
```

上のテストはMac上でQEMUを使う。SDやUSBに触れない。重みと同名のJSONはローカル生成物。窓を使い切るたびに直近64トークンを再計算し、次の192トークンを処理する。過去のKVを全文分保持するわけではない。反復判定用の文字履歴は別に最大1,024字分を持つ。`PIXEL_GUARD=1` では入力も含めて「」の開閉を覚え、同種の入れ子と余分な閉じ括弧を抑える。指定字数で切れるため、閉じる前に終わることはある。`2` はさらに2〜8文字の3連続を抑える実験用。

`PIXEL_MIN_P=0.05` のときは温度適用後の一番高い確率の5%に満たない文字を候補から外す。既定値0ならこの制限はない。長文版では上位20文字の中で適用する。

対応イメージをPiに入れ、Macに同じ辞書を置いた場合の操作例。

```sh
./build/pillm usb --length 512 '雨の降る夜'
```

`--length` は入力を除いた生成文字数（1〜1,024）。起動応答に `len1024` のあるPixel A専用。省略時は従来どおり合計112ステップ。旧イメージでの長さ指定はMac側で拒否する。

### Pi Zero Wでの動作記録（2026-12-20）

[長期学習](experiments/2026-12-20-pixel-long.md)のA-42（4,096更新、996,612パラメータ）を使用。起動文はQEMUと一致し、USBから送った4件は3回ともMacの生成文と一致した。各セルは16文字の生成にかかったPi側の時間（µs）。起動文の再生、プロンプトの前処理、Mac側の待ち時間は集計から除いた。

| 入力 | 1回目 | 2回目 | 3回目 |
|---|---:|---:|---:|
| ある日、黒猫は | 886696 | 886842 | 1224893 |
| 昔々、あるところに、宇宙飛行士がいました。ある日、 | 908302 | 908389 | 1255177 |
| ある日、小さなロボットは新しいコンピューターを組み立てました。 | 915604 | 915675 | 1265393 |
| 北海道に住むプログラマーは | 893907 | 1234903 | 1234939 |
| 生成速度（文字/秒） | 17.76 | 16.22 | 12.85 |

合計192文字、12.530720秒で平均15.32文字/秒。2回目の最後から遅くなった。温度とクロックは計測しておらず、原因は未確認。再測定するときは `build/pillm usb` で既定の起動文を生成し直してから `--check` を実行する。

### Pi Zero WでのPixel AのGPU実行とUSB重み交換

```sh
make test-pixel-a PIXEL_QPU=1 PIXEL_A_MODEL=build/long-ja/final/model PIXEL_WINDOW=256 PIXEL_OVERLAP=64 PIXEL_GUARD=1 PIXEL_TEMP=1 PIXEL_MIN_P=0.05 PIXEL_K=20 PIXEL_SUFFIX=1 PIXEL_SEED=42
./build/pillm usb --ping
./build/pillm usb --qpu
./build/pillm usb --cpu --length 64 '雨の降る夜'
./build/pillm usb --length 64 '雨の降る夜'
./build/pillm usb --load-model build/long-ja/wide256/12288
./build/pillm usb --load-model build/long-ja/final/model
```

初回はbuild/pixel-a/kernel.imgをSDに配置する。起動応答のqpu-v1とram1を確認する。maskの下位ビットは出力層、次のビットはgate/upを示す。--cpuはそのリクエストだけCPU固定にする。起動検査のcpu_usとqpu_usは成功時に各5回分の合計。生成直後のcallsとusはその生成中に成功したGPU呼び出しの回数と合計時間。

--load-modelには同じ構造・文字表のPixel Aの接頭辞を指定する。信頼できるMacで使う。CRC32は転送ミスの検出用。RAMの重みだけを交換し、再起動するとSD版に戻る。文字表やプログラムの変更には起動イメージを更新する。

通常は同梱のgemv.incを使う。シェーダー変更時のみvc4asm（80ab48de）のルートをvに指定して再生成する。

```sh
"$v/vc4asm" -V -C qpu/gemv.inc "$v/share/vc4inc/vc4.qinc" qpu/gemv.qasm
```

### Pi Zero WでNew-42を動かす

[移植と照合の記録](experiments/2026-12-22-new42-pi.md)。Macに学習済みの `build/more-prose/New-42.{json,safetensors}` と、対応する `build/recall-weight/New-42-weights.json` が必要。これらの学習出力はリポジトリには含めていない。

```sh
make test-pixel-w2
# 最大入力と1,024文字生成の検査も加える場合
PIXEL_W2_FULL=1 make test-pixel-w2
```

生成先は1周版と共通の `build/pixel-a/kernel.img`。起動用のSDにこのファイルを置き、`config.txt` の起動先が `kernel=kernel.img` であることを確認する。別のモデルをビルドすると生成先とMac側の文字表が更新される。Pi Zero Wの「USB」端子から接続して次を実行する。

```sh
./build/pillm usb --ping
./build/pillm usb --length 64 '雨の降る夜'
./build/pillm usb --qpu
./build/pillm usb --cpu --length 64 '雨の降る夜'
./build/pillm usb --length 64 '小さな駅で二人は別れた。その翌朝、'
```

起動応答は `pixel-w2`。入力は80トークンまで。辞書外の文字はUTF-8の各バイトが1トークンになる。出力は1〜1,024文字。入力の末尾31トークンから作った記憶と本体の予測を混ぜ、最大確率の文字を選ぶ。以前の温度やTop-kの設定は使わない。Macで同じ続きを生成するコマンドは次のとおり。

```sh
./build/pillm pixel --chars 64 --recall-weights build/recall-weight/New-42-weights.json \
  build/more-prose/New-42 '雨の降る夜'
```

USBで重みを再転送する場合はW2、2周目だけのQ/V LoRA、FFN幅320、同じ文字表のモデルに対応する係数ファイルも指定する。Macでメタデータと重みのハッシュを照合し、Piで文字表と転送内容のCRC32を照合する。電源を入れ直すとSD版に戻る。

```sh
./build/pillm usb --load-model build/more-prose/New-42 \
  --recall-weights build/recall-weight/New-42-weights.json
```

#### New-42の推論時だけ定格上限を使う

Pi Zero Wで[起動約1分後に遅くなる理由](experiments/2026-12-22-usb-reload.md)と[推論中だけ高速にする実験](experiments/2026-12-22-inference-clocks.md)。標準のビルドは周波数を指定しない。次のオプションで切り替えと計測を有効にできる。

```sh
make test-pixel-w2 PIXEL_BOOST=1
```

作成される `build/pixel-a/kernel.img` と `build/pixel-a/config.txt` が対になる。後者はこのプロジェクトの起動設定に `initial_turbo=0` を追加する。すでに独自の設定があるカードでは該当行だけを反映する。起動ファイル自体の反映にはSDの更新が必要。モデルの変更は従来どおりUSBで行える。

```sh
./build/pillm usb --length 64 '雨の降る夜'
./build/pillm usb --qpu
```

`clocks` 行の `run_arm` と `end_arm` は直前の推論の開始時と終了時、`arm` は診断時の実測周波数（Hz）。`core` と `v3d` も同じ読み方。目安は推論時にそれぞれ1,000、400、300 MHz、待機時に700、250、250 MHz。`up_us` と `down_us` には切り替え前後の計測時間も入る。生成時間の `stats` からは除外している。診断コマンドを推論中に送ると生成が中断される。

- `boost_error=0` は制御と読み取りが成功したことを示す。実際の周波数は上記の実測欄で確認する。設定や保護動作により要求と異なることがある。
- エラーのビット値は1が対象範囲外または照会失敗、2が上限要求失敗、4が下限復帰の確認失敗、8が実測失敗。4のときは次の昇速を停止するので、電源を入れ直して待機時の値を確認する。
- 計測だけを行う場合は `make test-pixel-w2 PIXEL_CLOCKS=1` を使う。周波数切り替えの指定を外したビルドでは `initial_turbo=0` も外す。
