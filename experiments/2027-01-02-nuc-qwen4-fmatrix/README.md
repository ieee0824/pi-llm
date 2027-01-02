# Q8の複数内積の実機比較

[研究記録](../2027-01-02-nuc-qwen4-fmatrix.md) ・ [通常利用](../../nuc/QWEN4.md) ・ [切り替え前の版](../2027-01-02-nuc-qwen4-index-reuse/README.md)

## 保存した測定を検査する

リポジトリ直下で実行する。Go 1.25以降で初回にMac用の実行ファイル `build/nuc/nuc-q4` を作る。保存済みの結果の集計と単体テストには、NUC、重み、署名鍵、Mac用の語彙処理は不要。

```bash
./nuc/q4 dot report
go test -p 1 ./cmd/nuc-q4 ./internal/nucq4/...
```

[実験当時のPython版](https://github.com/ieee0824/pi-llm/tree/9c761fdff82bebd7aa87f1f5bc4a3bbbb7a496c7/experiments/2027-01-02-nuc-qwen4-fmatrix)で採取したデータを使う。現在の[測定と集計](../../internal/nucq4/dot)と[起動・転送検査](../../internal/nucq4/boot)はGo版。保存した結果から入力別の集計を再現し、再出力したJSONを元のファイルとバイト単位で照合する。再集計は実機での再測定に含めない。

- [実機の記録](board.json)は合成試験と実モデルの測定値。条件ごとに入力、最初の全語彙と上位2件の列のハッシュ、監査時には全得点と専門家経路のハッシュも収録する。入力そのもの、応答本文、所有者を示すIDは保存しない。合成試験の入力はEFI内で構成する。
- 集計の3値は中央値、最小、最大。時間の変化率が負なら短縮、速度の変化率が正なら向上。開発では対象2群の中央値が最短の候補を選ぶ。確認では各ABまたはBAを一組として B/A − 1 を計算する。監査試行を速度の集計に含めない。
- `short` は選抜候補と対照、`packed_short` は桁詰めと対照のGo・Rust計8組。4Kの `routes` はそれぞれ `fresh` と `packed` に分けた。両方の実行時期が異なるため、各系列の直近の対照を使う。追加の桁詰め試験は選抜と判定に使わない。
- `estimated_vnni_per_step` は実際の分岐数と下記の逆アセンブルから、継続1予測で重みに使うVNNI命令数を推定する。対照は8行×32要素に4命令。方式1は範囲外ならバイト積和4命令、それ以外はワード積和8命令。補正や浮動小数点演算は含まない。ハードウェアカウンタは使用していない。
- `target_ms` は先頭予測を除いた語彙出力とQKV・ゲートの合計、`q8_ms` は全Q8投影、`model_ms` は計時したモデル内の処理。いずれも継続1予測あたり。`tps` はMacで最初から最後の予測を受け取るまでの秒数で、先頭と終端記号を除く表示トークン数を割った値。先頭時間 `first_s` はプレフィックス再利用を無効にした単発質問による。重み転送と準備、OpenCodeの描画・ツール処理は含まない。
- 各試行の初回語彙出力はバイトでも直接比較し、基準のバイナリだけを作業領域に残す。ハードウェア検証では比較中に得点、経路、終了、CPU状態に相違があれば中断する。ログからの検査は保存されたハッシュと計数を使う。

## 命令列を調べる場合

[命令列の検査](../../internal/nucq4/dot/inspect.go)は測定したEFIのダイジェストと命令アドレスに固定した任意の分析。LLVM 23.1.4を使用。別ビルドにはそのまま適用できない。下の手順で用意した `$img` に対して次を実行する。

```bash
./nuc/q4 dot inspect "$img" /opt/homebrew/opt/llvm/bin
```

## ファームウェアの制御

`Q4 DOT` で照会し、`Q4 DOT n` で選択する。まず `Q4 OPT 2 770000` を設定しておく。OPTを明示設定すると、同じ値でもDOTは0に戻る。DOTの値を変えると通常のOPT変更と同じく個別の会話と公開説明の保存点・直前の計時が消える。

|n|対象行の計算方法|
|---:|---|
|0|従来のTwin。既定値|
|1|2行の積を32ビットに詰める。4つの部分和すべての上限を確認し、8項一括、4項ずつ、補正つきバイト演算を使い分ける|
|2|ブロックごとの補正を事前計算し、従来の16行の積和で共有|
|3|2と同じ補正と、16行分の倍率の同時変換・乗算|
|4|16行の倍率を同時変換・乗算し、補正をその場で計算|

対象はVNNIのTwinかつOPTの方式7の2048列の単一位置投影。2〜4の末尾に残る8行のタイルは従来のバイト演算を使う。通常設定では語彙248,320行と30層のQKV・ゲート各12,288行。先読みの複数位置、入力をまとめる既存の演算、Q8_K、BF16には適用しない。`Q4 DOT LAST` は継続時の「行×32要素ブロック」単位で、8項一括、4項ずつ、バイト演算の順に計数を返す。0では計数も無効。合成試験のときだけ `Q4 OPT 2 7` を使い、2048列の検査用行列にも同じ計算を適用する。

## 準備

[前の検査環境](../2027-01-02-nuc-qwen4-index-reuse/README.md)と[モデルの準備](../../nuc/QWEN4.md#モデルと検査環境)を使う。実機の切り替えは索引対応版（SHA-256 `710723c33dfd38dd74d8d6b80e3eb9393d373c4ef94668df5de3af60bc1a90d0`）から今回の版に進むときだけ行う。すでに `Q4 DOT` に対応しているNUCは、旧版の終了条件を満たさないので切り替えを拒否する。Macの専用鍵、対のUSBローダー、外付けのCache、LAN直結、モデルと語彙処理、既存の公開説明が必要。署名鍵はリポジトリに置かない。全手順を順番に実行し、実機は同時に1クライアントで使う。OpenCode等を停止し、個人の会話が残っていないことを確認しておく。新しい測定ごとに空の作業ディレクトリを指定する。

```bash
set -euo pipefail
w=build/nuc/qwen-moe
old="$w/smp/index-reuse1"
work="$w/smp/dot-replay"
stage=build/nuc/igpu-restart/loader21
keys="$HOME/Library/Application Support/pi-llm/lanboot"
export Q4_CACHE=/Volumes/Cache/AI-Models/Qwen4-35B-A3B/ggml-org-Q4_K_M-3491e7cd
export SARA_ASSETS="$PWD/build/qwen/assets"
export NUC_Q4_LIBM="$PWD/$w/rounding/math.bin"
mkdir -m 700 "$work"
cargo +nightly-2026-02-12 test --offline --locked --release -j1 --lib --target-dir "$work/host" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
# Macのx86_64テスト。Apple SiliconではRosettaとnightlyのrust-srcを使用
CARGO_PROFILE_RELEASE_PANIC=unwind cargo +nightly-2026-02-12 test -Zbuild-std --target x86_64-apple-darwin --offline --locked --release -j1 --lib --target-dir "$work/x86" --manifest-path nuc/Cargo.toml --features qwen4 -- --test-threads=1
go test -p 1 ./cmd/nuc-q4 ./internal/nucq4/...
./nuc/q4 dot cases
make -j1 nuc-qwen4 NUC_RESTART_ESP="$work/esp"
img="$work/esp/EFI/BOOT/BOOTX64.EFI"
sha=$(shasum -a 256 "$img" | cut -d' ' -f1)
./nuc/q4 boot catalogue
./nuc/q4 boot chunks "$Q4_CACHE" nuc/src/qwen4/pages.sha256 > "$work/chunks.log"
./nuc/q4 boot check "$img" "$sha" --image-only
./nuc/q4 boot vm "$img" "$sha" "$work/vm" --old "$old/esp/EFI/BOOT/BOOTX64.EFI" > "$work/vm.log"
./nuc/q4 boot check "$img" "$sha"
./nuc/q4 boot verify "$stage" "$keys" "$img" "$sha" "$work/boot.console" "$work/boot.log"
grep -Fx "Q4_DOT_VM_OK both $sha" "$work/vm.log"
grep -Fx "Q4_VM_OK $sha" "$work/boot.log"
```

**実機に接続しない検査**　`boot vm` は一時鍵とループバック上のQEMUで署名付き切り替えと再接続を確認し、Bochsの仮想シリアルでTiger LakeとSkylake-Xを順番に調べる。鍵のうち一時公開鍵だけをファイルに出力する。QEMU用の旧EFIは上記のハッシュに固定。`--only qemu` または `--only bochs` で単独実行もできるが、実機切り替えには両方の合格が必要。

実機用の鍵を使わずに破損・中断・再送も検査する場合は、上の `boot vm` に `--resume` を加える。Cacheの先頭64 MiBを使い、結果は `$work/vm/resume.log` に記録する。実機用の鍵とローダーでも検査するときは上記の `boot verify` を使う。両方とも仮想機の中で転送し、実機には送信しない。

## 署名付き切り替え、単層の測定、全モデルの測定

以下は旧版での待機時のみ。切り替えるとRAMのモデルを再度転送する必要がある。元の3ファイルを照合し、直結LANを通じて平文で約32.9 GBをRAMに送る。内蔵SSD・BIOS・USBの変更はない。ハードウェア起動をやり直す場合も、モデル常駐状態と空の検査状態を混ぜない。

```bash
./nuc/q4 boot switch "$img" "$sha" "$work/board.log"
caffeinate -i ./nuc/q4 dot micro "$work/micro.json"
caffeinate -i ./nuc/q4 boot transfer "$work/transfer.log"
./nuc/q4 boot receipt "$work/transfer.log"
caffeinate -i ./nuc/q4 boot resident
caffeinate -i ./nuc/q4 dot merge "$work/merge"
for name in go rust routes; do
  caffeinate -i ./nuc/q4 dot "$name" "$work/$name" --control "$work/merge"
done
# 開発で1以外が選ばれた場合に限り、主比較をすべて終えてから追加で実行
winner=$(./nuc/q4 dot choose "$work/merge")
if test "$winner" != 1; then
  for name in go rust routes; do
    caffeinate -i ./nuc/q4 dot "$name" "$work/packed/$name" --control "$work/merge" --digits
  done
fi
caffeinate -i ./nuc/q4 dot restore
./nuc/q4 dot report --from-runs "$work" --output "$work/board.json"
```

測定中は各ケースの `run.partial` に完了した要求を記録し、全件の照合と設定の復元後に `samples.json` に改名する。失敗した質問の自動再送は行わない。`dot restore` は[固定の公開ツール説明](guide.txt)のSHA-256と先頭272トークンを確認し、従来の方式と公開説明だけがある状態を確認する。`dot report --from-runs` は記録の混在を防ぐため、この実験のEFIと原本のページ表のダイジェストを照合する。異なる鍵や別ビルドを使った試行は別の結果として扱う。
