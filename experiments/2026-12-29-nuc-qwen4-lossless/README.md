# Qwen4の可逆圧縮を検査・復元する

対象は[固定した3ファイル](../2026-12-29-nuc-qwen-moe/layout.py)。配布元のファイル名・サイズ・SHA-256を使う。保管したアーカイブからGGUFを復元できる。GPU、推論環境、元の重み、モデルのダウンロードは検査と復元には不要。実機に転送するのは復元したGGUF。

## Macでの手順

リポジトリのルートで実行する。Python 3.11以降、C++17、libzstdが必要。標準の検索先はApple SiliconのHomebrew。ほかの場所ならビルド前に `ZSTD_PREFIX` を設定する。

```bash
p=experiments/2026-12-29-nuc-qwen4-lossless
root=/Volumes/Cache/AI-Models/Qwen4-35B-A3B
archive="$root/pi-llm-lossless-3491e7cd/Qwen4-35B-A3B-Q4_K_M-3491e7cd.pq4"
bash "$p/build.sh"
python3 -I -B "$p/test_codec.py"
python3 -I -B -u "$p/archive.py" verify "$archive"
```

今回作成した保存物とファイル自体が一致するかの検査は次の通り。Zstandardの版などに依存するため、作り直したファイルでは復元したGGUFの照合を優先する。

```bash
checksum="$PWD/$p/archive.sha256"
(cd "$(dirname "$archive")" && shasum -a 256 -c "$checksum")
```

`verify` は順に展開してハッシュを計算し、ディスクに復元物を作らない。3本の `restored SHA256` と最後の集計行が揃い、終了コードが0なら全て一致した。実際に3本のGGUFが必要なときは、空きが原本全量＋2 GiB以上の場所にある**まだ存在しない**ディレクトリを指定する。

```bash
python3 -I -B -u "$p/archive.py" extract "$archive" "$root/restored-3491e7cd"
```

圧縮されたデータからパスは受け取らない。3本の復元と検査が済むまで一時名のまま。既存のディレクトリやファイルを上書きしない。最終名の作成にはハードリンクを使うため、保存先はAPFSなど対応したファイルシステムにする。

## 比較を再現する

既存の重みが必要。`bench` は配布物から取り出した標本での圧縮と復元だけを実行する。`pack` は新しい出力先を使い、書き終えたアーカイブを先頭から読み戻す。原本も3分割ごとにハッシュ照合する。復元に失敗した場合は一時ファイルを残し、最終名を作らない。

```bash
src="$root/ggml-org-Q4_K_M-3491e7cd"
python3 -I -B "$p/archive.py" bench development --folder "$src"
python3 -I -B "$p/archive.py" bench confirmation --folder "$src"
python3 -I -B -u "$p/archive.py" pack "$root/check-copy.pq4" --folder "$src"
```

## 保存形式

先頭35 Bはバージョンを含む識別子15 Bと固定リビジョン20 B。その後はファイル順の独立したフレームで、元サイズからファイル境界を復元できる。1フレームは先頭の11 Bに分割番号、格納型、方式（各1 B）、展開後サイズ、格納サイズ（各4 B、リトルエンディアン）を持つ。その後ろにこの11 Bと圧縮データのSHA-256を32 B、続いて圧縮データを置く。末尾の追加データを認めない。

1フレームは最大4,718,592 Bで、テンソルや分割をまたがない。Q4_Kで8専門家分。専門家ではグループごとにゼロに近い符号と尺度で度数表を選ぶ。これは分布の選択にしか使わず、全係数とニブルは元のまま戻る。詳細な比較条件と結果は[実験記録](../2026-12-29-nuc-qwen4-lossless.md)と[コーデック](codec.cpp)を参照。
