# 先頭の索引が含まれていなかった検査表の記録

このディレクトリの manifest.csv と freeze.sha256 は最初の確認前の記録。確認用の候補名、選抜方法は変更していない。ここにある manifest.csv の容量とSHA-256は索引の直後から末尾までを表す。ファイル全体の検査には [修正済みの一覧](../manifest.csv) を使う。

初回の検査表の生成ではモデルを開いた直後のファイル位置から重みを読んだ。BF16の先頭25,152バイトと、圧縮版の先頭25,153バイトが抜けた。評価プログラムはファイルの長さを stat で取得するため、この影響を受けなかった。

- [再計算結果](verification.csv)は22ファイルそれぞれについて、初回の対象範囲の再計算と全長を記録したもの。
- [変換時に記録していた全体のSHA-256](expected-full.txt)は元モデルの検査表、幅ごとの変換表、混在モデルを作ったときに出したハッシュから抽出した。[独立した再照合](independent-check.log)で22件が全て一致した。
- 修正後は読み込み位置に依存しない範囲読み取りに変更し、確認前に全ファイルの容量とSHA-256が一致することも検査する。

初回の記録の確認は、このディレクトリで次のように行う。

```bash
sed 's,build/sarashina/mixed/,,g' freeze.sha256 | shasum -a 256 -c -
```

実際の重みの確認は、リポジトリのルートで実行する。

```bash
shasum -a 256 -c experiments/2026-12-22-sarashina-mixed/results/initial/expected-full.txt
build/sarashina/mixed/mix verify-manifest
```
