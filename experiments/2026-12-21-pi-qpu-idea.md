# Pi Zero WのGPUに次の文字のスコアを計算させる案

2026-12-21 00:07 JST。着想のみ。未実装・未測定。今夜の長文生成実験とは別件。

## 仮説

初代Pi Zero WのVideoCore IVにあるQPUで、[infer.c](../infer.c) の `sample()` にある独立した内積を並列に処理すれば、ARM1176のVFPだけで処理するより生成が速くなるかもしれない。

Pixel Aではバイト用の先頭256行を飛ばし、4,096個の候補と96要素のベクトルとの内積を取る。1文字につき393,216積和、FP32の重みだけで1,572,864バイト（1.5 MiB）。行列×ベクトルなので重みの再利用が少ない。メモリ帯域、起動待ち、キャッシュ同期の方が効くなら、QPUに移しても速くならない。

## 手掛かり

- [IdeinのQMKL](https://github.com/Idein/qmkl) と [SGEMM例](https://github.com/Idein/py-videocore/blob/master/examples/sgemm.py) はVideoCore IVで行列積を実行した先例。Linux向けで、今回のベアメタル・単一ベクトルの速度を示すものではない。
- [Raspberry Pi firmwareの議論](https://github.com/raspberrypi/firmware/issues/719) にMailboxのEnable QPU、Execute QPUとhello_fftへの言及がある。いまの起動用ファームウェアで使えるかは未確認。

## 試すなら

重みは共有RAMに置いたまま、行を分担してスコアだけ返す。サンプリングとUSB処理はARMに残す。アドレス変換、キャッシュの整合、待ち時間中のUSB応答、失敗時のCPUへの復帰が要確認。

同じ重みと入力で全スコアの誤差と上位候補の一致を確認後、実機でCPU版と比較する。内積だけの時間、同期を含む時間、生成全体の文字毎秒を分ける。QEMUの経過時間からQPUの性能は推定しない。出力の精度とUSB応答を保って全体が速くなることを採用条件とする。
