# PILLMを挿したままEFIをLAN起動する

NUC11PAHi3とMacを専用のLANケーブルで直結する。USBに置くのは固定の起動用EFIと従来の `nuc.cfg`。推論・検査用のEFIとモデルはMacからRAMへ転送する。内蔵SSD、ファームウェアの起動順序や鍵は変更しない。

## このMacで3Bを使う

1. USBは挿したままにする。USB優先なら電源ボタンだけで起動する。手動で選ぶ場合はF10でPILLMを選ぶ。ランチャーは最初のLAN待機ログの前にテキストと画面全体の背景を黒く消去する。
2. 外付けSSDのCacheを接続し、Macで [NUC-LAN.command](../NUC-LAN.command) を開く。Macを先に待ち受けさせることもできる。初回はモデルを確認してLANで送る。
3. ターミナルで質問する。入力は1行ずつ独立。コード用の指示で起動するなら `./nuc/NUC-LAN.command --code`。Mac側の鍵・実行ファイル・モデルだけの検査は `./nuc/NUC-LAN.command --check`。

|操作|次の動き|
|---|---|
|`/detach`|モデルと推論用EFIをRAMに保持したまま接続を切る。再び同じファイルを開くと再接続する。推論アプリは未接続で約30分後に待機を終える。|
|`/quit`|通常の推論アプリを終了してモデルを解放し、次の署名付きEFIの受信待ちに戻る。次回はモデルを再送する。|
|GPU常駐版で測定が完了し `DETACHED`|[NUC-GPU.command](../NUC-GPU.command) で再接続する。GPUの条件を切り替える際に電源の入れ直しや重みの再送は不要。|
|[4入力の生成用EFI](../../experiments/2026-12-29-nuc-igpu-generate/README.md) で3Bと分担の照合が完了|Macで `./nuc/NUC-3B-Fast.command --gpu4 --code` を実行する。4位置を同時検証する出力層だけをGPUとCPUで分担する。接続を切るときは `/detach` を使う。|
|再起動対応のGPU常駐版が待機中|[Macからの再起動](../../experiments/2026-12-29-nuc-igpu-restart/README.md)で次のEFIを起動できる。先に `--finish` は使わない。|
|単発GPU診断の終了、常駐版の `--finish`、GPUの異常停止|GPU用メモリを電源断まで保持する。終了を確認して電源を切る。次回もUSBを挿したまま起動する。|
|起動待ちでMacを切断|起動用EFIは受信を再試行する。Mac側がタイムアウトしたら再びファイルを開く。|

[再接続の実機測定](../../experiments/2026-12-28-nuc-lan-reconnect.md)では、同じモデル・同じカーネルのときに重みの並べ替えを省き、設定時間が中央値で約9.45秒短くなった。Mac側は起動済みの推論アプリから現在の状態を取得し、対話を始める接続でも形式、サイズ、CRC32とカーネルを再照合する。新しいクライアントがない場合は `make cli` で更新できる。

推論は[3BのCPU設定](../NUC-3B-Fast.command)を使う。Macに保管した[実測済みのCPU専用EFI](../../experiments/2026-12-28-nuc-swiglu.md)のSHA-256を起動時に照合する。保存場所は `~/Library/Application Support/pi-llm/firmware/<SHA-256>.efi`。存在しないときは同じハッシュの `build/nuc/swiglu/guest/EFI/BOOT/BOOTX64.EFI` が必要。既に動いているアプリを差し替えるには先に `/quit` を使う。接続中の別のクライアントがあると同じMacのポートを開けない。

## GPU出力層の測定を続ける

専用の[GPU常駐版](../../experiments/2026-12-29-nuc-igpu-session/README.md)は初回のみ `./nuc/NUC-GPU.command --boot` で待ち受ける。再接続時は `./nuc/NUC-GPU.command 336` などで上限を指定する。引数なしなら状態だけを確認する。CPU対話アプリとは同時に使えない。従来版で別のEFIを起動する場合は `--finish` で終了して電源を切る。

[再起動対応版](../../experiments/2026-12-29-nuc-igpu-restart/README.md)を使う場合は、PILLMがF10を使わずに自動起動することを先に確認する。`./nuc/NUC-GPU.command --restart-status` は照会のみ。待機中に完了した測定番号を指定し、署名付きの再起動を1回要求できる。起動項目の先頭と今回の項目が異なる場合は、自動起動を確認した組を明示する。`--next-efi` と `--sha256` を指定すると次のアプリの応答まで確認できる。

## 研究用EFIを切り替える

実行したいpi-llmのRAM版EFIを選び、検査済み成果物のSHA-256を指定する。ホスト側は1回の転送後に終了する。以下は[全語彙の検査版](../../experiments/2026-12-28-nuc-igpu-uefi-head.md)を保持している場合の例。入力データやGPUの計算要求は別手順。

```sh
python3 -I -B nuc/lanboot/serve.py serve build/nuc/igpu-uefi/esp7/EFI/BOOT/BOOTX64.EFI \
  --sha256 3b2b5623f3006f5680b205cbf1fbf19e0252f54a314a481483cd50f69634d089
./build/pillm nuc listen --ram --addr 10.0.2.100:24041 --peer 10.0.2.15 --ping
```

`Verified in NUC RAM` は署名と受信内容の照合が通った時点。子の実行成功は別途 `READY pillm-nuc/1` と `PONG` で確認する。上の `--ping` はアプリを残して一時切断する。通常の推論は既存の `nuc listen --ram` をそのまま使える。アプリが起動済みのとき、研究用の `serve` は次の起動待ちを待つ。日常用の `--resume` だけが起動済みアプリにも応答する。

## 初回のみの準備と復旧

- 必要なものはPython 3.10以降と `cryptography>=40`、Rust nightly-2026-02-12 とrust-src、Make、Macのクライアント（`make cli`）。このMacではHomebrewのPythonを使った。環境ごとに鍵が異なるため別のMacにUSBの内容だけをコピーしても署名できない。
- 下記は新規作成時の例。既存の鍵を上書きしない。鍵が作成済みの場合は `pair` を省く。秘密鍵をGit、USB、公開ログに入れない。署名用の秘密鍵の紛失・漏えいや固定起動用EFI自体の更新時には、USBをMacに移して再設定する。

```sh
python3 -I -B nuc/lanboot/serve.py pair
make -j1 nuc-lanboot
```

鍵の既定位置はMacの `~/Library/Application Support/pi-llm/lanboot`。ビルドに使うのは32バイトの `public` だけ。`private` は所有者専用、ディレクトリは0700。別のテスト用公開鍵を使うときは `NUC_LANBOOT_PUBLIC` に絶対パスを指定する。専用起動用EFIのステージング先は `build/nuc/lanboot/stage/`。MakefileはMac側だけにファイルを作る。

[仮想機の検査](../../experiments/2026-12-28-nuc-efi-lan.md)を済ませ、FAT32のPILLMの旧 `EFI/BOOT/BOOTX64.EFI` を退避してから、同じ相対位置に起動用EFIを置く。既存の `nuc.cfg` が `ram tcp 10.0.2.15 10.0.2.100 24041` ならそのまま使う。旧方式に戻す場合は退避したEFIを同じ場所へ戻す。今回の退避先は `build/nuc/lanboot/backup-3b2b5623f3006f5680b205cbf1fbf19e0252f54a314a481483cd50f69634d089.efi`。

## 接続と保護の範囲

NUCからMacへ接続する。ファームウェアのSNPとsmoltcpを使い、DHCP・PXEやOSは使わない。

- `10.0.2.100:24042` は起動専用。Macは直結の `10.0.2.15` に対してだけ、利用者が指定してハッシュ照合した1本を送る。NUCは毎回32バイトの乱数を作る。Macがプロトコル識別子・乱数・長さ・SHA-256にEd25519で署名し、NUCは固定公開鍵で検証してから64 KiB〜32 MiBの受信領域を確保する。受信後は内容のSHA-256、x64のUEFIアプリ形式とpi-llm用の目印を検査する。
- ファームウェアの `LoadImage` と `StartImage` を使う。ファームウェアの実行ポリシーはそのまま。署名はMacが選んだバイト列を保証する。形式の検査は実行内容の安全性を証明しない。信頼できるローカルビルドだけを選ぶ。
- `10.0.2.100:24041` は推論・検査用。EFIの受信機能はない。再起動対応のRAM検査版はこのポートで、起動用とは独立した用途識別子、乱数、測定番号、起動項目2個を含む再起動の署名を検証する。通信の暗号化やMac側での接続元の暗号学的な本人確認、モデル用コマンドの認証は行っていない。共有ネットワークに公開しない。

[運用検査と実機のログ](../../experiments/2026-12-28-nuc-efi-lan.md)
