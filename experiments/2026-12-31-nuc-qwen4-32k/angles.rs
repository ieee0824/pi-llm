// Prepend the production angle function from math.rs before compiling.
fn main(){
    for p in 0..32768 {
        let mut x=p as f32;
        for i in 0..32 {
            let (s,c)=angle(x);
            let (a,b)=x.sin_cos();
            if (s,c)!=(a,b) {
                println!("{p} {i} {:08x} {:08x} {:08x} {:08x} {:08x}",x.to_bits(),s.to_bits(),a.to_bits(),c.to_bits(),b.to_bits());
            }
            x*=0.6042964;
        }
    }
}
