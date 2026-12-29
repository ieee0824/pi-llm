# 3Bの4入力に限った出力層のGPU利用

[全面GPUの実験記録](../2026-12-29-nuc-igpu-generate.md)と[CPU分担と確認用8問の記録](../2026-12-29-nuc-igpu-generate-split.md)。起動中のNUC11PAHi3で、先読みが3候補を同時に検証する場合の4位置だけを対象にする。通常の1〜3位置と36層の計算はCPU。1人分の回答の中で、先読みの採用状況に応じて計算先が変わる。

## すでに準備した実機で対話する

リポジトリ直下で次を実行する。一般の質問なら末尾の `--code` は省略できる。今回のMacでは `build/nuc/igpu-generate/pillm` に専用クライアントを置いた。

```sh
./nuc/NUC-3B-Fast.command --gpu4 --code
```

- `--gpu4` は640組（81,920行）をGPUに、70,016行を補助CPU 3本に渡す。毎回答で実行回数と完了番号を照合する。0回ならその回答はCPUのみ。指定を省けばCPU版。
- 接続ごとに生成器と接頭辞の再利用状態は新しくなる。1行に1問。終了は `/detach`。GPUモードでは `/quit` も一時切断になり、機体とRAM上のモデルは待機を続ける。GPU対応版は常駐中のモデルや計算設定の変更を受け付けない。
- 電源オフかリセットで重みと検査状態は消える。GPUの完了識別子は再利用せず、最初の確認が1、上限は2,047。回数を超えると処理を中断する。常駐状態・分担・検査が確認できない場合は停止する。
- 同じTCPポートを使用するクライアントは一度に一つ。公開LANには接続しない。署名検証はEFIと再起動命令が対象で、モデル・対話の通信は平文。実機のUSB・電源設定・電力制限・内蔵SSDに書き込みは行わない。

## 実機なしで検証する

Python 3.11以降、標準ライブラリとリポジトリ中の旧比較記録を使う。モデル、秘密鍵、NUCはいずれも不要。再集計は既存記録を読むだけ。

```sh
x=experiments/2026-12-29-nuc-igpu-generate
python3 -I -B "$x/replay.py" | diff -u "$x/results.txt" -
python3 -I -B "$x/test_replay.py"
python3 -I -B "$x/test_four_launcher.py"
python3 -B experiments/2026-12-28-nuc-3b-code/test_launcher.py
go test -buildvcs=false -p 1 -parallel=1 -count=1 ./cmd/pillm
```

[生成記録](runs/)の `observations.jsonl` は各回答の入力ID、接頭辞、出力IDと上位2得点のビット列、出力バイト列、停止理由、CPU/GPUカウンタ、Macの経過時間を含む。回答文は実行しない。差の小さい計時では同じ生成を比較するため、1件でも不一致なら集計を中断する。[transcript.py](transcript.py) が課題、実行計画、CPUクロックの5計測値から、進捗と再接続、CPUへの復帰、切断を含む各セッションの全行を再構成する。採取時に別保存のLANログとバイト単位で照合し、重複部分はアーカイブせずSHA-256を `control.json` に保存した。開発時にMacが1問で止めた `check23` だけは切断コマンドの前まで。

[replay.py](replay.py) は版ごとに実機・VMのSHA、全モデルの受信と初期照合、接続をまたぐ提出番号、分担比の選択、各問題の同一性を検査する。旧8問と12問は前の3B実験の入力IDと全応答にも照合する。幅別回数はCPUに残ったパネル数に、GPUが担当した出力行だけを足して復元し、実際の幅4呼び出し回数と照合する。

- `tok_s` は最初の予測とEOSを除いた継続出力数を、Macで最初の予測から最後の予測までに要した合計秒で割った値。EOSを予測する時間は含む。`pred_s` はEOSも1予測とする従来指標。`board_tok_s` はNUC側のTSCによる同区間。`all_tok_s` は入力処理を含む全応答の出力速度。
- `cpu_ms` と `combined_ms` は幅4処理1回の実効時間。GPU内の `render_ms` と提出からアイドルまでの `queue_ms` は重なる。`other_ms` は初期化、キュー、合流待ち、読戻しを引いた残余で、特定の関数に帰属させていない。GPU時刻は起動時3標本のGPU/TSC比の中央値で変換する。
- `projected_pct` は他の時間が一定と仮定し幅4の実測差だけを当てはめた概算。`ideal_zero_cost_pct` はその部分を仮に0秒にした上限で、実測の生成速度差とは別。先読みの候補数、採否、精度は同じ。

## ビルドとVM

[3B](../2026-12-28-nuc-3b-code.md)のQW41 C、guideと複数段ヘッド、[実機用ペアリング](../../nuc/lanboot/README.md)を準備する。[tile.py](../2026-12-28-nuc-igpu-uefi/tile.py) に置き場所とSHA-256、[vocab.py](../2026-12-28-nuc-igpu-uefi/vocab.py) に初回確認用の4入力の出所を記載。重み、鍵、EFIバイナリはここには含めない。以下はMacのビルド例。

```sh
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_GUIDE3="$PWD/build/nuc/coder3b/train/guide.bin"
export NUC_STEP_HEADS="/Volumes/Cache/AI-Models/Qwen2.5-Coder-3B-Instruct/pi-llm/train/multistep-20261228"
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
export NUC_DEV_FEATURES="$PWD/build/nuc/code-draft/host/hidden.bin"
cargo +nightly-2026-02-12 test --locked --offline --release -j1 --lib \
    --manifest-path nuc/Cargo.toml --features native-generate -- --test-threads=1
cargo +nightly-2026-02-12 test --locked --offline --release -j1 --lib \
    --manifest-path nuc/Cargo.toml --features native-generate full_cpu_reference -- --ignored
make -j1 nuc-gpu-generate
go build -buildvcs=false -p 1 -o build/nuc/igpu-generate/pillm ./cmd/pillm
```

`make` の出力先はMac側の `build/nuc/igpu-generate/esp/EFI/BOOT/BOOTX64.EFI`。今回の測定時は `NUC_RESTART_ESP=build/nuc/igpu-weight-stream/esp24` で分離した。実機で使う前に同じファイルを[署名付き仮想機検証](../2026-12-29-nuc-igpu-restart/README.md)に通し、SHA-256を照合する。仮想機のGPU非対応時の拒否、鍵違い・過去の再起動署名の拒否、2回の再起動、4スレッドでの `/poolcheck` 前後の `/vstate` を確認した。VMで実GPUの速度は測らない。

## 直結NUCでの再現

電源を入れ直した場合だけ、PILLMの起動用EFIが待つ状態から、検証したRAM版を1回だけ配信する。[再起動用手順](../2026-12-29-nuc-igpu-restart/README.md)で既に `--next-efi` を送った場合は次の `serve` を省略する。実行中のモデルに対して再配信しない。

```sh
efi=build/nuc/igpu-weight-stream/esp24/EFI/BOOT/BOOTX64.EFI
sha=b5c14182de67989d8f109d5050b27f201efc07feedaf4a9bdc9d0d5480221e4d
python3 -I -B nuc/lanboot/serve.py serve "$efi" --sha256 "$sha"
```

これは実際に使ったMacのファイルとSHA-256。再ビルド時は新しい仮想機検証を行い、そのときのパスとハッシュを使う。以降は両機を専用LANで直結した状態で、RAM上の3BとGPU領域を準備する。GPUの実行中だけ定格範囲の要求を使い、元の要求値に戻す。画面下端のマッピングが一時的に変わる。起動直後の固定入力では全画素、継続実行時には各ページの両端で表示を検査する。全ページ表とコマンドの検査は継続する。

```sh
x=experiments/2026-12-29-nuc-igpu-generate
work=$(mktemp -d)
python3 -I -B "$x/four_board.py" --live "$work/setup.log"
python3 -I -B "$x/four_run.py" --live --check --smoke --groups 640 coding "$work/smoke"
./nuc/NUC-3B-Fast.command --gpu4 --code
```

`four_board.py` はMacの `10.0.2.100:24041` で `10.0.2.15` からの接続を待つ。SHA-256照合済みのモデル1,929,527,360 Bと初回の入力32 KiBだけを送る。出力重みはモデルの先頭64 Bの直後から取得する。GPUに別のモデルを転送しない。固定入力の確認が済んでも、分担ごとに `FOUR CHECK` で1回以上の全得点ビット一致が必要。短い動作確認では旧コードの先頭3問を使う。

### 測定の再実行

上の初期準備後、対話を切断してから使用。既存ログの上書きを拒否する。採否の検査を含む回と速度比較を区別する。ここでは実機版24で、全面GPUと分担を選択できる。

```sh
set -e
python3 -I -B "$x/divide.py" --live "$work/grid24"
for stage in coding history held; do
    python3 -I -B "$x/four_run.py" --live --groups 640 "$stage" "$work/${stage}24"
    python3 -I -B "$x/four_report.py" "$work/setup.log" \
        "$work/${stage}24/observations.jsonl" "$stage"
done
for stage in coding history held; do
    python3 -I -B "$x/four_run.py" --live --check --groups 640 "$stage" "$work/${stage}Check24"
done
python3 -I -B "$x/four_run.py" --live --groups 640 warm "$work/warm24"
```

- `divide.py` は旧コード問4で6条件を順・逆に1巡ずつ実行する。モデルはそのままで、各モード切替時に接頭辞を破棄し、出力層を照合する。開発の全面GPU比較を再現するには `--groups 1187` で旧コード8問と旧12問を実行する。版23と24のバイナリ自体は異なる。
- `coding` と `history` は従来課題。選定後初回に限り `held` が未使用課題。その後は同じデータの再測定となる。`warm` は[連続稼働の追加探索](../2026-12-29-nuc-igpu-generate-warm.md)。冒頭の2対を事前実行として残し、後半4対だけ集計する。
- 通信断・復元不一致・意図しない代替処理・得点不一致を成功に数えない。再起動命令は自動再送しない。GPUの未完了や復元不能時は電源断まで割り当てを保持して停止する。

### 対話クライアントと記録の確認

[テスト概要](runs/verification.log)と[署名・切替ログ](runs/cli24.log)も参照。専用のRAM版が起動済みで、上記の640組の検査が済んでいるときだけ、旧コード問1・問4で通常の対話経路を確認できる。Macから送るのは同じ2問と統計・切断の命令だけ。出力コードは実行しない。

```sh
x=experiments/2026-12-29-nuc-igpu-generate
work=$(mktemp -d)
python3 -I -B "$x/chat_check.py" sample >"$work/input"
./nuc/NUC-3B-Fast.command --gpu4 --code <"$work/input" >"$work/gpu.out" 2>"$work/gpu.status"
python3 -I -B "$x/chat_check.py" gpu "$work"
./nuc/NUC-3B-Fast.command --code <"$work/input" >"$work/cpu.out" 2>"$work/cpu.status"
python3 -I -B "$x/chat_check.py" cpu "$work"
```

[測定時の生成用EFI](runs/switch24.log)はRAM専用。確認した実機条件を離れる場合、特に別のGPUや画面モードでは同じ命令やメモリ配置を仮定しない。待機の確認は他のクライアントを閉じて `./nuc/NUC-GPU.command --restart-status`。実行中の計算に割り込まない。実機の画面用の確保数に対応するセッション番号1と、1回ごとのGPU完了番号は別に数える。
