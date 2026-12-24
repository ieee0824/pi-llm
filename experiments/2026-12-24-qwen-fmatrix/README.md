# Qwen2.5-Coder 0.5B InstructをMacで圧縮する

[仮説・先行研究・全実験の記録](../2026-12-24-qwen-fmatrix.md) ／ [全条件の比較](comparison.md) ／ [ファイルのハッシュ](checksums.txt)

入力はPi Zero Wで照合したQW41のC、309,012,032 B。QFC1は今回の比較用に作ったファイル形式で、FMatrixの符号器と、同じ整数列を見つける処理を呼び出す。Piの既存ローダーはQW41を読む。実機への書き込みや転送はこの実験では行わない。

| 作るファイル | 圧縮後 | QW41へ戻したとき |
|---|---:|---|
| `literal-compact.qfc` | 276,739,223 B | 入力と全バイト一致 |
| `literal-s7.qfc` | 245,920,816 B | 32係数ごとの倍率のみBF16へ丸めた比較用モデルと一致。入力とは違う |

どちらも展開後は309,012,032 B。元ファイル、辞書、校正用テキストがなくても復元できる。推論時のメモリや速度は変えていない。

## すでに圧縮ファイルがあるとき

リポジトリのルートで実行する。`study`はMacで動かす実験用コマンド。入力にはここで作ったQFC1を指定する。`verify`は全体をメモリに展開して検査する。`restore`は既存の出力先を上書きしない。

```bash
o=build/qwen-fmatrix
"$o/study" verify "$o/literal-compact.qfc"
"$o/study" verify "$o/literal-s7.qfc"
"$o/study" restore "$o/literal-compact.qfc" "$o/check-original.sfm"
cmp "$o/check-original.sfm" build/qwen/boot/model.sfm
"$o/study" restore "$o/literal-s7.qfc" "$o/check-s7.sfm"
```

Mac参照実装で質問を送る場合はトークナイザも必要。2つのファイルを比べる例を示す。

```bash
make build/qwenpack
for name in check-original check-s7
do
  ./build/qwenpack -variant ref -model "$o/$name.sfm" -length 40 \
    "x86 asmで'Hello World!'を出力するプログラムを書いて"
done
```

## ビルドと再圧縮

Mac arm64、Go 1.27.5、Command Line Tools、ローカルに[指定版のFMatrix](https://github.com/ieee0824/fmatrix/tree/204f13197674bab4e382cbfb241d44036344907d)を含むGitの作業コピーが必要。既定のパスは `../fmatrix`。別のパスにある場合は環境変数 `FMATRIX` をそのリポジトリのディレクトリに設定する。

[run.sh](run.sh)は両リポジトリの固定コミットから一時ディレクトリにソースを展開し、[FMatrixへの読み出し用コード](adapter/)とこの実験のGoファイルを追加してコンパイルする。Goモジュールと参照実装の変更は一時ディレクトリ内だけに閉じる。モデルやGoの依存モジュールを未取得なら、その取得にネットワークが要る。

- pi-llm は `5612de581b372482b19626b2ba95f7c140ef33a3`
- FMatrix は `204f13197674bab4e382cbfb241d44036344907d`
- 元QW41のSHA-256は `a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf`

入力が手元にないときは [Qwenの手順](../2026-12-24-qwen-coder-zero.md)に従い `make qwen-fetch` のあと `./build/qwenpack -variant C` で生成する。既に比較対象があるならこの生成は不要。圧縮時には入力のハッシュを必ず確認する。ビルドと単体テストだけなら `build` を指定する。

```bash
s=experiments/2026-12-24-qwen-fmatrix
o=build/qwen-fmatrix
bash "$s/run.sh" outputs
shasum -a 256 -c "$s/outputs.sha256"
```

## 全比較を再現する

`outputs` と同じ出力先を使う。全候補を一緒に保存するので一時的に約20 GBを使った。大きなモデル・途中の重みは `build/qwen-fmatrix/` にだけ出力する。ここにあるログや結果は上書きされない。下のコマンドはリポジトリ直下で上から順に実行する。

```bash
s=experiments/2026-12-24-qwen-fmatrix
o=build/qwen-fmatrix
bash "$s/run.sh" build
export GOMEMLIMIT=5GiB
"$o/study" census
"$o/study" dictionary
"$o/study" pack raw fm mask mix tile csr
"$o/study" pack compact raw fm pair ans split ctx ctxsplit
"$o/study" pack raw ctx ctxsplit
"$o/study" edges
"$o/study" pack compact peak both zero
"$o/study" scales
"$o/study" pack compact conditional smart
"$o/study" dev
"$o/study" sweep peak
"$o/study" lock
"$o/study" test
"$o/study" precision
"$o/study" precision-size
"$o/study" precision-test
"$o/study" corpus
"$o/study" literal
"$o/study" pack compact literal
"$o/study" control
"$o/study" control-test
shasum -a 256 -c "$s/outputs.sha256"
```

### 条件名の対応

| ログの名前 | 何を保存したか |
|---|---|
| `csr`・`tile` | FMatrixのCSRBytesと128行のTileBytes。係数は4bitの2の補数を1 Bへ載せ、位置はそれぞれ2 Bと1 B |
| `mask`・`mix` | 32個を32 bitマスクと4bitの非ゼロ値に分離。mixは9個以上ゼロの組だけ分離 |
| `fm` | FMatrixのPackLeftとCompressを使い、行和・逆引き表・状態をそのまま保持 |
| `raw`・`pair` | 元の係数列をそのまま格納、またはFMatrixの行の組でrANSを使い表を頻度で保存 |
| `ans`・`split` | 係数1個ずつをrANSに入れる方式と、ゼロの位置と非ゼロ値を分けてからrANSに入れる方式 |
| `ctx`・`ctxsplit` | ansとsplitで倍率の大きさを行内平均との比較で8区分し、頻度を分ける |
| `zero`・`peak`・`both` | 0のみ、−8のみ、−8と+7の位置を組合せの順位で格納。個数と残りの整数はrANS |
| `conditional` | peakを使い、−8の個数別に残りの整数の頻度も分ける |
| `smart` | ctx、peak、conditional、pairの短いものをブロックごとに選択。倍率も元のバイト面と差分2方式から選択 |
| `literal` | smartに埋め込みの同じ32係数への後方参照を追加。参照費用を含めて短いブロックでのみ使用 |
| `-compact` | 倍率とベクトルを可逆圧縮。`pack raw` の場合、倍率とベクトルは元のまま |
| `act-0100`・`mag-0100` | FFNの非ゼロの1%を削った例。数字の単位は0.01%。actは入力の列ノルムも使用、magは重みの絶対値だけ |
| `s4-p01` | 倍率の仮数小数部を4 bit残し、影響の大きい上位1%を7 bitに戻す。`s7-p00` は全て7 bitで補正なし |

### 形式とチェック

[archive.go](archive.go) のQFC1ヘッダはマジック4 B、係数と倍率の形式各1 B、行数上限2 B、復元先のSHA-256と元のQW41ヘッダ。行列の形と並びはQW41の固定仕様を使う。1回に最大2,048行で、339個のブロックごとに倍率と係数の長さを各4 B持つ。可変長の表、タグ、位置の列は各ペイロードの中に含める。末尾は先行バイト列のSHA-256。圧縮時には実ファイルから復元し、入力と1 Bずつ比べてからファイル名を確定する。

[開発用](dev.json)のNLLとKLは既存のMac参照実装の全151,936ロジットから計算する。チャットの設問では模範解答の続きと終端が対象。別の[コード・実験記録](corpus.json)では終端を付けず、前96トークンを読んだ後の128個が対象。各入力は独立で、KVはMac参照版のBF16。最尤一致率と正答率の意味は[比較表](comparison.md)に記した。
