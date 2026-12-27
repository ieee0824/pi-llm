#!/bin/bash
# Exercise the generated closure routing for each bank and each width
# with a modeled GPU completion. No serial device or model is opened.
set -euo pipefail
cd "$(dirname "$0")/../.."
b=build/qwen-goal
a=$b/handoff-test
mkdir -p "$a"
for v in concur serial;do
    src=$b/$v/test-tree/ja/sarashina/src/qwen/accel.rs
    f=$a/$v.rs
    cat >"$f" <<'EOF'
use std::cell::Cell;
struct Matrix {rows:usize}
struct Jobs { bank:u32 }
impl Matrix {
    fn capture(&self, jobs:Jobs, y:&mut [u32], during:impl FnOnce(&mut [u32]), phase:&Cell<u32>, err:u32) -> Option<usize> {
EOF
    sed -n '/let panel=match (jobs.bank,self.rows)/,/let after=if /p' "$src" >>"$f"
    echo 'phase.set(2);' >>"$f"
    sed -n '/if err==0 {if let Some(callback)=after/p' "$src" >>"$f"
    cat >>"$f" <<'EOF'
        panel
    }
}
#[test]
fn timing(){
    for n in [1,2]{
        for err in [0,1]{
            for (bank,rows,wanted) in [(1,1536,Some(0)),(2,3072,Some(1)),(1,3072,Some(2)),(2,1536,Some(3)),(0,1536,None),(0,896,None),(0,1152,None),(0,768,None)]{
                let phase=Cell::new(1u32);
                let mut out=vec![0;n*rows];
                let got=Matrix{rows}.capture(Jobs{bank},&mut out,|s|{
                    assert!(s.iter().all(|x| *x==0));
                    s.fill(phase.get());
                },&phase,err);
                assert_eq!(got,wanted);
                let value=if cfg!(delayed)&&wanted.is_some() {if err==0{2}else{0}} else {1};
                assert!(out.iter().all(|x|*x==value));
            }
        }
    }
}
EOF
    cfg=()
    if [[ $v == serial ]];then cfg+=(--cfg delayed);fi
    rustc +nightly-2026-02-12 --edition 2021 -D warnings --test ${cfg[@]+"${cfg[@]}"} "$f" -o "$a/$v"
    "$a/$v" >"$a/$v.log"
    echo "PASS $v 2 widths, 4 banked and 4 ordinary jobs, success and failure"
done
cmp "$b"/{concur,serial}/features.txt
cmp "$b"/{concur,serial}/test-tree/ja/sarashina/src/usb.rs
cmp "$b"/{concur,serial}/test-tree/ja/sarashina/qpu.h
sed 's/let after=if false/let after=if true/' "$b/concur/test-tree/ja/sarashina/src/qwen/accel.rs" |
    cmp - "$b/serial/test-tree/ja/sarashina/src/qwen/accel.rs"
