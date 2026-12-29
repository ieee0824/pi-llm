# PILLMを挿したままMacからNUCを再起動する

[実験記録](../2026-12-29-nuc-igpu-restart.md)と[実機ログの再集計](replay.log)。NUC11PAHi3とMacの直結LANで、GPU検査用の `native-restart` を使う。CPU対話版で別のEFIへ切り替える場合は従来の `/quit` を使う。

## 待機状態からの操作

USB優先で**電源ボタンだけでPILLMが起動する**ことを、使う機体と接続状態で先に確認する。PILLMとLANは挿したままにする。以下はリポジトリ直下での操作。状態照会には鍵もモデルも使わず、再起動しない。

```sh
./nuc/NUC-GPU.command --restart-status
```

この機体の[最後の応答](status22-ready.log)は `RESTART id=12 idle=1 current=0005 first=0004 next=none`。残り12回。起動ごとに値を読み直す。

- `id` はこの起動で完了したGPU測定の数。空なら0、最大24。24でも待機中なら再起動できる。測定を続けるだけなら再起動不要。
- `idle=1` と `next=none` が必要。起動情報を読めない、復元未確認、異常停止、CPUのモデルを保持中などの場合は再起動しない。先に `--finish` を実行するとリモート操作できなくなる。
- `current` は今回の起動項目、`first` はBootOrderの先頭。等しければ `--restart 完了番号` だけで指示できる。異なる場合は、実際にメニューなしで対象USBが起動したことを確認したときだけ、同じ順序の2値を `--observed-boot` に指定する。項目番号はUSBの識別子ではない。F10で選んだ場合や機器構成が変わったときはそのまま流用しない。
- 下のコマンドは**実際に1回再起動する**。直前の状態が上記の例と同じときに限る。RAMの内容は失われる。次の署名付きEFIを送るまでPILLMが待機する。

```sh
./nuc/NUC-GPU.command --restart 12 --observed-boot 0005/0004
```

次のEFIを合わせて送る場合は、上と**どちらか一方**を実行する。以下は今回のMacに残した検証済みのRAM版を使う場合。再ビルドしたら検証したファイルとそのSHA-256に置き換える。

```sh
efi=build/nuc/igpu-weight-stream/esp22/EFI/BOOT/BOOTX64.EFI
sha=6889fb2a27ef279f679bd11b54c3a3e6852fab50f5098e9db04d8287d9fa3fbe
./nuc/NUC-GPU.command --restart 12 --observed-boot 0005/0004 \
    --next-efi "$efi" --sha256 "$sha"
```

`--next-efi` はアプリの `READY`、`PING`、RAMの状態、切断応答を確認する。重みの転送やGPUの実行は行わない。アプリ接続前にランチャーが戻った場合だけ同じEFIを1回提示し直す。再起動指示は自動再送しない。応答が途切れた場合は再起動済みの可能性があるため、指示を繰り返す前に画面と接続先を確認する。電源断、LAN未接続、固まったUEFI、GPUの異常停止後には利用できない。

## 出力層も続けて照合する場合

上の単独コマンドの代わりに、測定ツールから同じ再起動を行う。以下は実機の試験時点で完了番号が1だった場合の例。現時点の番号とは異なる。先に [入力共有版の検査](../2026-12-29-nuc-igpu-panel-share/README.md)を済ませる。自動起動が確認でき、`--restart-status` の番号と合う場合だけ実行する。ログは新しい名前を使う。

```sh
p=experiments/2026-12-29-nuc-igpu-panel-share
b=build/nuc/igpu-restart
python3 -I -B "$p/board_share.py" --check --efi "$efi" --sha256 "$sha"
python3 -I -B -u "$p/board_share.py" --restart-from 1 --observed-boot 0005/0004 \
    --boot "$b/new-session.log" --timeout 240 --efi "$efi" --sha256 "$sha"
```

すでにUSBランチャーが待機している場合は `--restart-from` と `--observed-boot` を両方省く。初回はQW41 Cの出力層と4入力、計194,510,848 Bを平文で直結NUCのRAMに送る。計算中は画面下部が一時的に乱れることがある。範囲外の表示モードやデバイスではマッピングしない。

## 検証と再現

実機・鍵・モデルを使わない整合性の検査。Python 3.11以降。署名のテストには `cryptography>=40` を使う。

```sh
x=experiments/2026-12-29-nuc-igpu-restart
python3 -I -B "$x/replay.py" | diff -u "$x/replay.log" -
python3 -I -B "$x/test_reset.py"
python3 -I -B experiments/2026-12-29-nuc-igpu-session/test_session.py
python3 -I -B experiments/2026-12-28-nuc-efi-lan/test_serve.py
```

Mac上で[既存のペアリング](../../nuc/lanboot/README.md)とビルド用アセットを使用する。秘密鍵をEFIに入れない。ビルドはMacにだけ出力する。USBに置くのは `nuc-lanboot` の成果物だけ。GPU側の更新はLANで行う。

```sh
make -j1 nuc-lanboot
make -j1 nuc-gpu-restart
export SARA_ASSETS="$PWD/build/qwen/assets"
cargo +nightly-2026-02-12 test --locked --offline --release -j1 --lib \
    --manifest-path nuc/Cargo.toml --features native-restart -- --test-threads=1
```

[起動の仮想機検査](../2026-12-28-nuc-efi-lan.md)と同じQEMU・OVMFを使用する。画面ありの検査はローカルQMPで待機画面を取得する。再起動の検査は仮想機内だけで2回リセットし、別の検査済みRAM用EFIへの切り替えを確認する。下記は今回の2本を保持している場合。空のUSB候補を先に試す条件を解除するには `--skipped-first` を外す。

```sh
x=experiments/2026-12-29-nuc-igpu-restart
stage=build/nuc/lanboot/stage
keys="$HOME/Library/Application Support/pi-llm/lanboot"
work=$(mktemp -d)
other=build/nuc/igpu-weight-stream/esp17/EFI/BOOT/BOOTX64.EFI
other_sha=6f30dec0d95f113cba15fc12dbfa571074d2e3d2dc3a3033aaabc52f3dfbe707
python3 -I -B "$x/check_screen.py" "$stage" "$keys" "$work/screen.console"
python3 -I -B "$x/check_reset.py" "$stage" "$keys" "$work/reset.console" \
    --cli --skipped-first --restart "$efi" "$sha" --after "$other" "$other_sha"
```

USBの旧ランチャーはこのMacの `build/nuc/igpu-restart/backup-53ddfde1.efi` に退避した。起動順は利用者が手動で変更した。アプリはBootOrder、BootNext、内蔵SSDに書き込まない。署名の対象はEFIとコールドリセット。共有ネットワークに公開しない。
