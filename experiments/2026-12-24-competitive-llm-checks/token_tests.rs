// Included in a temporary copy of text.rs so the original state is observable.
use crate::Rng;
use std::collections::BTreeSet;

fn prepared() -> [u32; 1024] {
    assert_eq!(MAX_PIECE, 24);
    let mut masks = [0u32; 1024];
    let mut pieces = 0;
    let mut rows = 0;
    for offset in (0..HASHES.len()).step_by(4) {
        let id = u32at(HASHES, offset) as usize;
        if id == 0 {
            continue;
        }
        let bytes = name(id);
        assert!((1..=MAX_PIECE).contains(&bytes.len()));
        let initial = std::str::from_utf8(bytes).unwrap().chars().next().unwrap() as usize;
        masks[initial & 1023] |= 1 << (bytes.len() - 1);
        pieces += 1;
        assert_eq!(find(bytes), Some(id));
    }
    for &v in &masks {
        rows += usize::from(v != 0);
    }
    println!(
        "A vocabulary={pieces} nonempty_buckets={rows}/1024 bytes={}",
        size_of_val(&masks)
    );
    masks
}

pub fn test() {
    let masks = prepared();
    let dev: Vec<String> = include_str!("dev.txt").lines().map(String::from).collect();
    let edge = vec![
        "".into(),
        "a▁b".into(),
        " ".into(),
        "  東京 A\u{10ffff}  ".into(),
        "🍣\t。".into(),
        "\n\0".into(),
        "日本語でテスト".into(),
        "\u{10ffff}".repeat(513),
        "猫。".repeat(1023),
        "a".repeat(INPUT + 1),
        " ".repeat(INPUT),
        "a".repeat(INPUT),
    ];
    let mut known: BTreeSet<_> = dev.iter().chain(&edge).cloned().collect();
    assert_eq!(known.len(), dev.len() + edge.len());
    let mut rng = Rng(2026122401);
    let mut new = Vec::new();
    let words = [
        "石段",
        "栗",
        "の",
        "いくつ",
        "小川は",
        "を数えた。",
        "では",
        "算数",
        "架け橋",
        "って何？",
        "べき",
        " ",
        "   ",
        "\n",
        "\t",
        "🍵",
        "🧭",
        "𠮷",
        "→",
        "e\u{301}",
        "A",
        "Tokyo",
        "abc",
        "-1.25",
        "X=2",
        "007",
        "{3,5}",
        "𝟜",
        "💻",
        "\u{10ffff}",
    ];
    for i in 0..64 {
        let mut s = format!("調査{i} ");
        for _ in 0..(4 + rng.next() % 128) {
            s.push_str(words[rng.next() as usize % words.len()]);
        }
        assert!(known.insert(s.clone()));
        new.push(s);
    }
    // Tokenizer only contains integer and floating-point arrays. Zero is valid for each.
    let mut base = unsafe { Box::<Tokenizer>::new_zeroed().assume_init() };
    let mut candidate = unsafe { Box::<Tokenizer>::new_zeroed().assume_init() };
    for (group, prompts) in [("dev", &dev), ("edge", &edge), ("new", &new)] {
        let mut total = [Counts::default(); 4];
        let mut lo = [usize::MAX; 4];
        let mut hi = [0; 4];
        let mut savings_min = [100.0_f64; 4];
        let mut savings_max = [0.0_f64; 4];
        let (mut ok, mut prompt_err, mut context_err, mut raw_count) = (0, 0, 0, 0);
        for (case, s) in prompts.iter().enumerate() {
            let mut ref_ids = [0; CTX];
            let reference = base.encode(s, &mut ref_ids);
            match reference {
                Ok(_) => ok += 1,
                Err("prompt") => prompt_err += 1,
                Err("context") => context_err += 1,
                x => panic!("{x:?}"),
            }
            let n = if reference == Err("prompt") {
                0
            } else {
                s.replace(' ', SPACE).len()
            };
            raw_count += n;
            let mut orig = 0;
            for mode in 0..4 {
                let mut count = Counts::default();
                let mut ids = [0; CTX];
                let result = candidate.counted(mode as u8, &masks, &mut count, s, &mut ids);
                assert_eq!(reference, result, "A{mode} {group} {case}");
                if let Ok(k) = reference {
                    assert_eq!(&ref_ids[..k], &ids[..k], "A{mode} {group} {case}");
                }
                for j in 1..=n {
                    assert_eq!(base.best[j].to_bits(), candidate.best[j].to_bits());
                    if base.best[j] != f32::NEG_INFINITY {
                        assert_eq!(
                            (base.prev[j], base.edge[j]),
                            (candidate.prev[j], candidate.edge[j])
                        );
                    }
                }
                if mode == 0 {
                    orig = count.slots;
                }
                if orig > 0 {
                    let drop = 100.0 * (orig - count.slots) as f64 / orig as f64;
                    savings_min[mode] = savings_min[mode].min(drop);
                    savings_max[mode] = savings_max[mode].max(drop);
                }
                total[mode].bytes += count.bytes;
                total[mode].queries += count.queries;
                total[mode].slots += count.slots;
                lo[mode] = lo[mode].min(count.slots);
                hi[mode] = hi[mode].max(count.slots);
            }
        }
        println!("A {group} ok={ok} prompt={prompt_err} context={context_err} normalized_bytes={raw_count}");
        for m in 0..4 {
            println!(" A{m} hash={} lookups={} slots={} slots_range={}..{} slot_drop_nonempty_pct={:.3}..{:.3}",
                total[m].bytes, total[m].queries, total[m].slots, lo[m], hi[m], savings_min[m], savings_max[m]);
        }
        if group == "new" {
            assert_eq!(ok, 64);
            assert!(total[1].bytes < total[0].bytes);
            for m in [0, 2] {
                assert!(total[3].queries < total[m].queries && total[3].slots < total[m].slots);
            }
        }
    }
}
