# Tiger Lakeの内蔵GPUをUEFIから検査する

NUC11PAHi3の1台で試した手順。GPUの実行にはOSも外部ドライバも使わない。通常の推論ビルドはこの実験を含まない。導入時はUSBに診断用の実行コードを置いた。[署名付きLAN起動](../../nuc/lanboot/README.md)の導入後は、USBを挿したまま検証済みEFIを切り替えられる。モデルの切り出しはLANで送る。

|段階|対象|記録|
|---|---|---|
|電源|GT・Renderの起動と解除を3回|[実機](board-2-wake.log)・[考察](../2026-12-28-nuc-igpu-uefi.md)|
|アドレス空間|5候補すべてに既存のマップがあり停止|[実機](board-3-map.log)・[考察](../2026-12-28-nuc-igpu-uefi-ring.md)|
|コマンド実行|一時的に画面下端のアドレスを使い、MI_MATHで符号付き内積3件|[実機](board-4-screen.log)・[考察](../2026-12-28-nuc-igpu-uefi-surface.md)|
|最初のEU実行|SIMD8で16行中8行が不一致|[実機](board-5-simd.log)・[考察](../2026-12-28-nuc-igpu-uefi-eu.md)|
|補正と実データ|合成16/16、QW41 Cの内積1,024/1,024、項1,024/1,024、得点16/16がCPU一致|[実機](board-6-project.log)・[計画と判定](../2026-12-28-nuc-igpu-uefi-mask.md)・[ホスト](mask-host.log)・[仮想機](vm6.log)|
|全語彙|151,936行×4入力×2方式の得点が全てCPUと一致。最短のGPUでもCPU 4本の5.68倍の時間|[実機](board-7-head.log)・[実測](head-time.log)・[判定](../2026-12-28-nuc-igpu-uefi-head.md)・[仮想機](vm7.log)|

## 何を測るか

[CPUの変換と参照計算](../../nuc/src/panel/eu_tile.rs)は既存の16行パネル・符号付き16ビット入力・f32倍率を使う。送信する重みは4ビットのまま。最初のシェーダは合成入力でレーン、2本の入力、重み、内積を記録する。2本目は64群それぞれで16個の内積と、入力倍率・重み倍率を順に掛けた結果を書き戻す。3本目はその64項を順番に加算する。CPUの参照値はGPUに渡さない。Macは元のニブル列から独立した実装で計算し、二つのCRC32と16得点すべてを検査する。CRC32は誤り検出用。NUC側では全要素を直接比較する。

この小区画の検査では他の語彙行やTransformerの層は実行しない。全151,936行の順位、生成トークン、計算速度の証拠には使えない。

## 再現の準備

リポジトリのルートから実行する。Python 3.10以降、Rust nightly-2026-02-12とrust-src、UEFI用QEMUとOVMFを使用した。モデルと中間ファイルはGitに含めない。[モデル作成記録](../2026-12-27-nuc-coder-3b.md)の3B QW41 Cと[活性の保存手順](../2026-12-28-nuc-code-draft/replay.sh)を使う。既にある場合は生成し直す必要はない。活性を再作成するときは元の4ヘッドのディレクトリを絶対パスで `NUC_STEP_HEADS` に設定する。入力2ファイルと切り出しのSHA-256を [tile.py](tile.py) が確認する。

```sh
d=experiments/2026-12-28-nuc-igpu-uefi
b=build/nuc/igpu-uefi
mkdir -p "$b"
python3 -B "$d/tile.py" "$b/tile.bin"
python3 -B "$d/test_probe.py" -v
export SARA_ASSETS="$PWD/build/qwen/assets" CARGO_BUILD_JOBS=1
export NUC_PROJECT_SAMPLE="$PWD/$b/tile.bin"
cargo +nightly-2026-02-12 test --locked --release --lib --manifest-path nuc/Cargo.toml \
    --features native-eu --target-dir build/nuc/target -- --test-threads=1
cargo +nightly-2026-02-12 test --locked --release --lib --manifest-path nuc/Cargo.toml \
    --features native-eu --target-dir build/nuc/target -- --ignored --exact \
    igpu::ring::eu::tests::real_projection_raw_cpu_and_readback --nocapture
```

[逆アセンブル付きの固定バイナリ](../../nuc/src/igpu/ring/eu/words.rs)があるため通常のビルドにIGAは不要。再生成には [Intel IGA](https://github.com/intel/intel-graphics-compiler/tree/dc90fedc4c4380b6731eb5cf05d4e3f5f4d67ac2/visa/iga) を使った。対象は12p1、非圧縮、依存関係の自動挿入。[比較ログ](mask-iga.log)の各SHA-256で照合できる。Apple Siliconでは一時ビルドのみに以下の移植変更を加えた。

- `BuildSetup.cmake` の `-msse4.1` と `-fpermissive` を取り除く。`IGALibrary/api/igax.hpp` で `malloc.h` を `stdlib.h` にし、`IGAExe/CMakeLists.txt` の `-lrt` を外す。
- Apple Clang、CMake 3.31.6、Unix Makefiles、MinSizeRelのC/C++フラグ `-O0 -DNDEBUG`、リンカ `-Wl,-no_fixup_chains` で `IGA_EXE` を1ジョブでビルドした。
- `python3 -B "$d/assemble.py" "$IGA"` は再生成した全命令とコメントを既存ファイルと照合する。`--legacy` は旧版の失敗バイナリの再現だけを検査する。`--write` はソースを更新する場合に限る。

[オフラインの番地・演算検査](audit.py)には、上の個別テストで `NUC_PROJECT_IMAGE="$PWD/$b/eu-project.bin"` を環境変数として渡し、未使用のパスに作業用RAMのイメージを出力する。元の重みを含むのでイメージはGitに入れない。`python3 -B "$d/audit.py" "$IGA" "$b/eu-project.bin" "$b/tile.bin"` はIGAを呼び、実装に使用した命令との一致、各番地の読書き回数、算術結果を調べる。[検査記録](offline-eu.log)。旧版については既知の誤りが再現することを合格条件とした。実機のキャッシュや同期は対象外。

## 仮想機とNUC

```sh
make nuc-efi NUC_EFI_FEATURES='--features native-eu' NUC_ESP="$b/guest-eu"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/guest-eu/nuc.cfg"
python3 -B "$d/probe.py" vm "$b/next-vm.log" --eu --stage "$b/guest-eu"
```

QEMUはTCGを1スレッドで使い、物理ディスクを接続しない。対象外PCIデバイスで全操作が拒否されることとLANの応答を検査する。GPU計算の確認は実機で行う。検証時のEFIは既存のCPU用 `NUC_GUIDE3` と `NUC_STEP_HEADS` を指定してビルドした。CPUモデル実行用の追加ヘッドの有無、ツールチェーン等でEFI全体のハッシュは変わる。

1. MacとNUCをLANで直結し、Macの専用インターフェイスを10.0.2.100にする。ログは新規作成のみ。NUCをF10からコールドブートする。署名付きLAN起動ではMacで検証済みEFIを送ってから下記の `scan` を実行する。従来の直接起動では検証したEFIと同一のUSBを使う。BIOSや内蔵SSDの設定は変えない。
2. `scan` で実機構成、アイドル、画面の連続性を確認する。Macに接続し直した同じEFIに対して `project` を実行する。画面を一時利用してよい場合だけ進める。入力は `SEND tile 28672` の後に1回だけ渡す。GPUの命令、マッピング、アドレスは受信しない。
3. ネットワークの応答が返ってもログと終了判定を確認する。実行後は電源を切る。USBのEFIを書き換えずに再検査する場合もコールドブートする。

```sh
python3 -B "$d/probe.py" scan "$b/next-scan.log"
python3 -B "$d/probe.py" project "$b/next-project.log" --tile "$b/tile.bin"
```

### 画面利用と終了

[UEFI側](../../nuc/src/igpu/efi/dma/surface.rs)はこの個体の構成でのみ、1920×1080の画面下端のGPU仮想アドレス96ページを既存の表示用メモリから専用RAMへ一時的に付け替える。画面の一部が乱れることがある。元の表示用メモリには計算データを書かない。3回の事前検査後に1回だけコマンドを投入する。各回で前後の境界、ページ表、元の98,304ワードを読み戻して検査する。

計算の完了を確認できない場合は割当てを保持する。見切りでメモリの解放やGPUの強制リセットはしない。正常に復元した場合も、遅延した表示アクセスに備え、合計384ページを電源断まで保持する。この検査では `BYE` は通信の正常終了を表す。ファームウェアのブートメニューへ戻さず電源断待ちにする。

## 全語彙の比較を再現する

[全語彙の実験記録](../2026-12-28-nuc-igpu-uefi-head.md)は独立した `native-head` 機能で行う。通常のCPUビルドと16行版はそのまま使える。1,024個の中間値を出力した16行版に対し、全語彙版は32列ごとの項をEU内のレジスタで順に64回加算する。2通りの内積の最終得点をCPUと比較する。

|対象|実装|
|---|---|
|重み、活性、CPU記録の照合|[vocab.py](vocab.py)|
|CPUの1スレッドと4スレッド|[eu_head.rs](../../nuc/src/panel/eu_head.rs)|
|16ビットとDP4Aの命令列|[head_asm.py](head_asm.py)・[IGA出力](head-iga.log)|
|専用ページ表と命令の配置|[head.rs](../../nuc/src/igpu/ring/eu/head.rs)|
|UEFIのDMA領域と全件の比較|[projection.rs](../../nuc/src/igpu/efi/dma/projection.rs)|

```sh
export NUC_CODER3="$PWD/build/nuc/qwen-3b/boot/model.sfm"
export NUC_DEV_FEATURES="$PWD/build/nuc/code-draft/host/hidden.bin"
python3 -B "$d/vocab.py"
cargo +nightly-2026-02-12 test --locked --release --lib --manifest-path nuc/Cargo.toml \
    --features native-head --target-dir build/nuc/target -- --test-threads=1
NUC_HEAD_AUDIT="$PWD/$b/heldhead.dat" cargo +nightly-2026-02-12 test --locked --release --lib \
    --manifest-path nuc/Cargo.toml --features native-head --target-dir build/nuc/target -- \
    --ignored --exact panel::eu_head::tests::full_cpu_reference --nocapture
python3 -B "$d/head_asm.py" "$IGA"
python3 -B "$d/head_audit.py" "$IGA" "$b/heldhead.dat"
make nuc-efi NUC_EFI_FEATURES='--features native-head' NUC_ESP="$b/guest-head"
printf '%s\n' 'ram tcp 10.0.2.15 10.0.2.100 24041' > "$b/guest-head/nuc.cfg"
python3 -B "$d/probe.py" vm "$b/head-vm.log" --head --stage "$b/guest-head"
```

`heldhead.dat` は開発用の重みを含むローカルの一時ファイル。再実行は未使用のパスにする。IGAがない場合、既存のバイナリでビルドできるが、二つのIGA検査は省略される。追加の実機起動が必要な場合は、上記と同じ画面利用・電源断の注意に従い、比較用のEFIで次の2コマンドを使う。

```sh
python3 -B "$d/probe.py" scan "$b/head-scan.log"
python3 -B "$d/probe.py" head "$b/head-board.log"
python3 -B "$d/vocab.py" --log "$b/head-board.log"
```

`head` はモデルと活性をMacで照合し、検査対象の重みと4入力だけを読み込む。各条件は独立の書込み先を持つ。重みの転送、CPUの並べ替え、GPU用バッファの準備、読戻し検算を射影のGPU時間には含めない。TSCは20 msの待機3回、GPUのタイムスタンプは同じTSCとの対応3回から換算する。ワーカーの準備・終了はCPUの時間から外す。CPUとGPUの同時実行、先読み、1トークン全体の評価はこの検査の対象外。
