"""Instrument a fresh build directory. Never patch the live EFI or worktree."""
from pathlib import Path
import shutil
import sys

root = Path(sys.argv[1])
copy = root/"nuc"
shutil.copytree("nuc",copy,ignore=shutil.ignore_patterns("target"))
for name in ("ja","experiments"):
    (root/name).symlink_to(Path(name).resolve(),target_is_directory=True)
src = copy/"src/qwen4"

def patch(path, old, new):
    s = path.read_text()
    assert s.count(old)==1,old
    path.write_text(s.replace(old,new))

p=src/"quant.rs"
s=p.read_text()
start=s.index("    let p = d as f64 * x as f64;")
p.write_text(s[:start]+"    d.mul_add(x,acc)"+s[s.index("\n}",start):])
patch(src/"store.rs","    if kind == Kind::F32 || kind == Kind::Bf16 {",'''    if matches!(kind, Kind::Q4 | Kind::Q8) {
        extern "C" {
            fn project_diag(k:i32,n:i32,x:*const f32,b:*const u8,rows:i32,stride:i32,out:*mut f32);
        }
        assert_eq!(b.len(),dst.len()*stride);
        unsafe { project_diag((kind==Kind::Q4) as i32,x.len() as i32,x.as_ptr(),
                 b.as_ptr(),dst.len() as i32,stride as i32,dst.as_mut_ptr()); }
        return Ok(false);
    }
    if kind == Kind::F32 || kind == Kind::Bf16 {''')
p=src/"attention/index.rs"
patch(p,"        let slot = &mut self.pooled",'''        w.trace(layer,"indexer_k_raw",&key);
        let slot = &mut self.pooled''')
patch(p,"            math::rope(slot, pos + 1 - GROUP);",'''            math::rope(slot, pos + 1 - GROUP);
            w.trace(layer,"indexer_pool_k_new",slot);''')
patch(p,"        self.rank((pos + 1) / GROUP, &query)",'''        w.trace(layer,"indexer_q",&query);
        self.rank((pos + 1) / GROUP, &query)''')
p=copy/"examples/qwen4-host.rs"
patch(p,"        if self.routes_only &&",'''        if env::var_os("DIAG").is_some() {
            if n=="l_last" || n.starts_with("indexer_") {
                let hash=v.iter().fold(0u64, |h,x| (h^x.to_bits() as u64).wrapping_mul(1099511628211));
                writeln!(self.trace.borrow_mut().as_mut().unwrap(),"{} {}-{} {}",self.pos.get(),n,l,hash).unwrap();
            }
            return;
        }
        if self.routes_only &&''')
