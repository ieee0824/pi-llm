# pi-llm

初代 Raspberry Pi Zero W (BCM2835 / ARM1176JZF-S) 用のベアメタル物語生成デモ。
[Pi の起動ファームウェア](https://www.raspberrypi.com/documentation/computers/config_txt.html#kernel)
が kernel.img を 0x8000 にロードし、start.S がスタック、VFP、BSS を初期化する。
infer.c は日本語の通常版と WhiteMatter 版、英語の [stories260K](https://huggingface.co/karpathy/tinyllamas/tree/main/stories260K) に対応。Linux、libc、ネット接続は起動時に不要。

## 実験の進め方

[研究方針](AGENTS.md)に沿って、仮説、先行研究の調査、実験、まとめの順に[実験記録](experiments/TEMPLATE.md)を作成する。

## 日本語 WhiteMatter 45M 版

[チャネル統合版の使い方、精度と速度の比較](ja/merged/README.md)。`make test-merged` で `build/merged/kernel.img` を作成し、起動後は `python3 mac.py --ping` で `ja-wm45 stats-v1` を確認できる。

## 日本語 WhiteMatter 100M 版

[青空文庫版の使い方、教材と再学習手順](ja/hundred/README.md)。`make test-hundred` で `build/hundred/kernel.img` を作成して検証する。起動後は `python3 mac.py --ping` で `ja-wm100 stats-v1` を確認し、`python3 mac.py "吾輩は猫である。"` で続きを生成できる。

## 日本語 WhiteMatter 10M 版

```sh
python3 mac.py --ping
python3 mac.py "北海道に住むプログラマーは"
python3 mac.py "ある日、黒猫は"
python3 mac.py --replay
```

応答末尾が `ja-wm10 stats-v1` なら約1,000万パラメータの版。使える文字は791種類で、書き出しは最大80トークン。
[学習・計測・使い方](ja/ten/README.md)を参照。起動ファイルは `build/ten/kernel.img`。

## 従来の日本語版を使う

日本語版の SD で起動し、Pi Zero W の USB データ端子を Mac に接続する。
このディレクトリで実行する。

```sh
python3 mac.py --ping
python3 mac.py "ある日、小さなロボットは"
python3 mac.py "むかしむかし、あるところに、"
python3 mac.py --replay
```

`--ping` の末尾で起動中のモデルを確認できる。

| 応答末尾 | 使える文字 | KVキャッシュ | イメージ |
|---|---:|---:|---|
| `ja-wm` | [565文字](ja/wm/vocab.txt) | 112 KiB | `build/wm/kernel.img` |
| `ja-1M` | [244文字](ja/vocab.txt) | 280 KiB | `build/ja/kernel.img` |

WhiteMatter 版では、例えば次の書き出しが使える。

```sh
python3 mac.py "ある日、黒猫は"
python3 mac.py "宇宙飛行士は"
python3 mac.py "東京に住む猫は"
```

書き出しは最大80文字。
引数なしで昔話を生成する。プロンプトを含めて最大112ステップ。会話履歴は持たない。
同じ文章を再表示するには --replay を使う。Mac では文字から ID への変換のみを行う。

`make test-wm` で [WhiteMatter 版](ja/wm/README.md)、`make test-ja` で従来の日本語版を再ビルドし、起動、入力、生成をテストする。
英語版は `build/boot/kernel.img`。共通の起動ファイルは同じ。
空のカードを用意する場合は下記の英語版の手順で準備し、カード上の kernel.img を日本語版で置き換える。
[学習・実機結果・WhiteMatter の比較](ja/README.md)も参照。

## 英語版を実機で試す

1. 空の FAT32 (MBR) microSD のルートに build/boot/ の**中身**をすべてコピーする。
   既存の起動カードは上書きしない。kernel.img はディスク全体のイメージではない。
2. Pi にカードを挿し、基板の USB 端子（PWR IN の隣）と Mac をデータ通信対応のケーブルで接続する。
3. macOS に Pi-LLM (USB CDC ACM) が現れたら、このディレクトリで以下を実行する。

```sh
python3 mac.py --ping
python3 mac.py "A little robot lived in Tokyo"
python3 mac.py --replay
python3 mac.py
```

英語の書き出しを引用符で囲むと、Pi がその続きを生成する。書き出しを変えるたびに再ビルドする必要はない。
入力は表示可能な ASCII 文字で最大 127 トークン。ハイフンで始まる場合は `python3 mac.py -- "- Hello!"` とする。
Mac 側で build/tok512.bin を使って入力をトークンに変換する。推論はすべて Pi 側で行う。
各リクエストは独立しており、会話履歴は引き継がない。

--ping は通信確認用でプロンプト対応版は Pi-LLM ready prompt-v1 が返る。--replay は直近の生成結果を再表示し、引数なしでは新しい生成を開始する。
自動検出できなければ `ls /dev/cu.usbmodem*` で接続前後の差分を調べ、
`python3 mac.py --port /dev/cu.usbmodemXXXX` と指定する。
シリアル端末からは半角の ? で再表示、r で再生成。改行は不要。
試作用の VID/PID (CAFE/4011) と固定シリアル番号 PILLM1 を使用する。複数台の同時接続は想定していない。
従来版は初代 Zero W の実機で SD 起動と Mac からの USB 通信を確認済み。
--ping で Pi-LLM ready が返り、--replay と再生成の両方で [done] まで受信した。
再生成は実測例で約27秒（Mac 側の起動・通信時間を含む）。USB の応答がなければ以下の UART でも確認できる。

### GPIO での確認

1. 電源を切った状態で Pi の物理ピン8 (GPIO14/TXD) を 3.3 V USB-UART の RX に、
   物理ピン6を GND につなぐ。変換器の電源線と TX は接続しない。
2. PC 側で 115200 bps、8N1、フロー制御なしで端末を開き、カードを挿した Pi に USB 給電する。
   pi-llm / stories260K に続いて英文が流れ、[done] で停止ループに入る。

電源投入時は固定シードで、再生成のたびに乱数列を進める。電源投入時と引数なしの場合の書き出しはビルド時に指定する。
英語の物語向けで、対話入力には未対応。終了トークンまたはプロンプト込み512ステップで止まる。
QEMU の raspi0 ではファームウェアを省略して直接起動する。GPIO UART の配線と通信速度は実機未検証。

## 再ビルドとテスト

GNU Make、Python 3、curl、shasum、ARM 対応の LLVM clang、ld.lld、llvm-objcopy を使う。
テストには qemu-system-arm も必要。macOS では Homebrew の LLVM を PATH の先頭に置く。
ld.lld が PATH にない場合は make LD_LLD=/path/to/ld.lld で指定できる。

```sh
make test
make test-prompt
make run PROMPT="One day a little dog"
make
```

make test は既定の書き出しで生成した最初の一文と終了マーカーを確認する。
make test-prompt は擬似端末で Mac 側の送受信を、QEMU で入力解析と続きを生成する処理を確認する。
make run は Ctrl+C で終了。make は既定のイメージを作り直す。
初回はモデル、語彙、[公式起動ファイル](https://github.com/raspberrypi/firmware/tree/master/boot)
を取得して SHA256SUMS と照合する。配布元の更新で不一致が起きたらファイルの版を確認する。

## Macでの4Kモデルの関係学習

[3〜6人の複数回交換実験](ja/multi/README.md) ・ [正解率と全件検査](ja/multi/summary.md) ・ [モデルの重み](ja/multi/weights.zip)。クローン後に `ja/multi/index.html` をブラウザで開くと、交換の追加と質問相手の変更ができる。

[2人の箱交換](ja/relations/README.md)と[人物の同一性](ja/identity/README.md)を通常のTransformerとWhiteMatterで比較した。[集計表](ja/identity/summary.md)と[選抜した重み](ja/identity/selected.zip)を同梱。比較画面はクローン後に `ja/identity/index.html` をブラウザで開く。
