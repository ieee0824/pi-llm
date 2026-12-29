# NUCの内蔵GPUで再起動せず出力層を測る

NUC11PAHi3を専用LANでMacに直結し、ペアリング済みのPILLMをNUCに挿したまま使う。[実験の経緯と結果](../2026-12-29-nuc-igpu-session.md)。対象はQwen2.5-Coder-3B-InstructのQW41 C出力層と4入力。通常の3Bで質問する場合は[CPU用の手順](../../nuc/lanboot/README.md)を参照。

## 既に常駐版を起動している場合

Macのターミナルでリポジトリのルートから実行する。**状態だけを調べるなら最初の1行だけ**。次の行は4回分の測定を行う。数字はGPUのVFEで設定する同時実行スレッド数の上限。CPUのコア数、GPUで実際に同時実行した本数、入力数とは異なる。

```sh
./nuc/NUC-GPU.command
./nuc/NUC-GPU.command 64 112 224 336
```

各回とも同じ4入力で単独4本と一括2・3・4位置を順逆で計4周実行する。GPUの前後で時刻を採り、最初の周を除く3周の中央値をmsで返す。1位置の欄は先頭入力。4位置の欄は4位置の合計時間。GPU側の入力変換、通信、検証は時間に含めない。実機では各回52組の151,936行、7,900,672得点についてCPU参照とのビット一致を検査する。CPUの時間と参照は初回に測ったものを保持する。

接続を切るときは通常 `DETACHED` が返る。Mac側の操作はこれで終了。NUCはRAMのデータを保持し、次の接続を待つ。再接続は署名鍵、外付けSSDの重み、起動用ポートを使わない。途中でMac側を閉じた場合は引数なしで完了回数を確認する。途中のログがあっても、最後の依頼を自動で再送しない。

## 保存した結果をもう一度見る

NUCの電源を入れず、Macだけで確認できる。ファイルを省くと、長時間切断後の11回目を含む収録済みの実測値を表示する。自分で測った回を見るときは、測定時に表示されたログを同じ起動の古い順に指定する。これらの操作で測定枠は消費しない。

```sh
./nuc/NUC-GPU.command --report
./nuc/NUC-GPU.command --report experiments/2026-12-29-nuc-igpu-session/board-13b.log
```

各ログの送受信手順、完了済みの番号、得点照合などを検査してから各回の値を表示する。CPUは初回の値を一度だけ表示する。GPUの倍率は各回の予熱後3周で、同じ周の単独4本の合計時間を一括4位置の時間で割った比の中央値。全モデルの生成速度は測っていない。正式な4条件の比較にはID 3〜10だけを使った[順逆の集計](compare.log)を参照。

## 最初の起動と終了

1. [専用LANと固定の起動プログラム](../../nuc/lanboot/README.md)、[モデルと4入力の用意](../2026-12-28-nuc-igpu-uefi/README.md)を確認する。初回はCacheを接続する。CPU対話用の待ち受けは終了しておく。
2. `./nuc/NUC-GPU.command --check` はMac上でファイルを照合する。ソケットと秘密鍵は開かない。
3. `./nuc/NUC-GPU.command --boot` を実行し、NUCの電源を入れてF10でPILLMを選ぶ。Macで確認したEFIを署名付きでNUCのRAMへ送り、検査アプリの接続後に194,510,848 Bを直結LANで平文転送する。最初の測定は336。例えば `--boot 64` ならその後に64も測る。起動用EFIに戻った場合は、検査用アプリへの接続前に限り同じイメージをもう一度だけ提示できる。
4. これ以降は上の再接続手順を使う。USB、内蔵SSD、BIOSの設定に書き込まない。画面下端は一時的に乱れることがある。測定中は電源を切らない。
5. 常駐版を終了する場合だけ `./nuc/NUC-GPU.command --finish` を使う。`BYE` の後はGPUから参照されたメモリを保持したまま停止する。ここから次の起動には電源の入れ直しが必要。別のEFI・モデルへ移る場合や24回に達したときも同様。GPUの異常で停止した場合は再投入しない。

初回を含めて最大24回。1回の更新につき新たに保持する制御領域は384 KiB。最初の表示確認3回を含めても最大10.125 MiB。別途GPUデータに250,118,144 BとCPU参照などが必要になる。GPUを待機状態から起こした時に、前回の完了履歴、キュー、障害、表示のマッピング、データの一致を確認する。失敗時に動作中か不明なメモリを解放したり、次のアプリに渡したりしない。

## 収録した結果の検証

Python 3.11以降を使用。次の検査に実機、モデル、鍵は不要。初版は1回目だけ成立して2回目の投入前に停止したため、専用の検証を行う。

```sh
set -e -o pipefail
l=experiments/2026-12-29-nuc-igpu-session
b=build/nuc/igpu-session
python3 -I -B "$l/test_session.py"
python3 -I -B "$l/first_stop.py" | diff -u "$l/first-stop.log" -
python3 -I -B "$l/session.py" "$l/board-13a.log" "$l/board-13b.log" | diff -u "$l/time13.log" -
python3 -I -B "$l/compare.py" | diff -u "$l/compare.log" -
python3 -I -B "$l/standby.py" | diff -u "$l/standby.log" -
python3 -I -B "$l/check_resume.py" --after "$l/board-13a.log" --after "$l/board-13b.log" "$l/resume-13.log"
python3 -I -B "$l/session.py" "$l/board-13a.log" "$l/board-13b.log" "$l/board-13c.log" "$l/status-13.log"
```

測定ツールの詳細ログは `build/nuc/igpu-session/runs` に毎回別名で残る。開始時の検査、保持ページ数、完了履歴、計測区間、全行の照合数、CRCと上位2行を再検査できる。ログには重み、入力データ、署名鍵を含めない。同じ起動のログを順に並べると、接続間の通し番号と保持したCPU参照も検査する。

[長時間切断の集計](standby.log)には、Macで直接記録したファイルの[作成と最終書込みの時刻](standby-times.tsv)を使う。リポジトリにコピーした後の時刻は使わない。10回目の切断から再び待受を開くまで約31分38秒。[重複拒否](resume-13.log)を確認後、あえてDETACHを送らずに接続を閉じた。その後の[11回目](board-13c.log)と[状態確認](status-13.log)でも再起動・再送は発生しなかった。切断中はケーブルを接続したまま。ケーブルの抜き差しや停電からの復帰は検査していない。

## 同じ手順を明示的に実行する

実機試験はMacの `cryptography` が必要。下記は最初から再現する場合の例。既に起動しているNUCには `--attach` のみを使う。`--after` は前のログの続き番号を要求する。複数ある場合は古い順に指定する。ログの上書きはしない。

```sh
mkdir -p "$b"
python3 -I -B -u "$l/session.py" --boot "$b/new-a.log" --runs low --timeout 600
python3 -I -B -u "$l/session.py" --attach "$b/new-b.log" --after "$b/new-a.log" \
  --runs base,low,one,two,two,one,low,base
python3 -I -B "$l/session.py" "$b/new-a.log" "$b/new-b.log"
```

長時間切断も再現する場合は、上の2本目の実機測定から31分以上、Macの待受を開かずに置く。次の1行目は完了済みの番号を指定して拒否を確かめるテスト専用の操作。通常の再接続では省略する。続く2行は11回目と状態確認で、必要なログのパスを画面に表示する。

```sh
python3 -I -B -u "$l/check_resume.py" --after "$b/new-a.log" --after "$b/new-b.log" --attach "$b/duplicate.log"
./nuc/NUC-GPU.command --after "$b/new-a.log" --after "$b/new-b.log" 336
./nuc/NUC-GPU.command
```

|上限|指定名|
|---:|---|
|64|low|
|112|one|
|224|two|
|336|base|

## EFIを再ビルドする場合

[一括計算版の前提とIntel IGAの再現手順](../2026-12-28-nuc-igpu-reuse/README.md)に従う。[既存の4種類のGPU命令列](../../nuc/src/igpu/ring/eu/head/)を使う。再ビルドするとリンク時刻などでイメージのハッシュが変わる。検査したバイナリを指定して `session.py` の `--check` と `--boot` に `--efi PATH --sha256 HEX` を付ける。Macの簡易コマンドでの新規起動は[固定の実験版](preflight13.log)がある場合に限る。起動後の再接続にはイメージ不要。

```sh
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
cargo +nightly-2026-02-12 test --locked --release -j1 --lib --manifest-path nuc/Cargo.toml \
  --target-dir build/nuc/igpu-speed/target --features native-session -- --test-threads=1
make nuc-efi NUC_EFI_FEATURES='--features native-session' NUC_ESP="$b/rebuilt"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/rebuilt/nuc.cfg"
python3 -I -B "$l/vm.py" "$b/rebuilt" "$b/cold-vm.log"
python3 -I -B experiments/2026-12-28-nuc-igpu-uefi/probe.py vm "$b/new-vm.log" \
  --head --stage "$b/rebuilt"
shasum -a 256 "$b/rebuilt/EFI/BOOT/BOOTX64.EFI"
```

[ホストの11構成](host13.log)、[起動直後の制限](vm13-session.log)、[対象外機種での拒否](vm13.log)、[仮想機での署名付き起動](sign13.log)。署名試験には[仮想機専用鍵での切り替え](../2026-12-28-nuc-igpu-stripe/README.md)を使う。QEMUには今回のGPUがないため、実際の繰り返し実行の証拠は[接続1](board-13a.log)と[接続2](board-13b.log)を参照。
