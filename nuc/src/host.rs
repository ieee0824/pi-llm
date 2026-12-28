//! Opt-in CPU checks at full model size, including SSE2/SSSE3 on x86-64.
//! Rosetta timings are not NUC timings.
use crate::model::{Format, Kernel, Options};
use crate::{panel, Engine};
use std::fmt::Write;
use std::time::Instant;

mod multistep;
mod replay3;

fn run(
    engine: &mut Engine,
    file: &[u8],
    options: Options,
    text: &str,
    count: usize,
) -> Vec<String> {
    let mut cmd = format!(":{count} ");
    for b in text.bytes() {
        write!(cmd, "{b:02x}").unwrap()
    }
    let mut rows = Vec::new();
    let start = Instant::now();
    engine
        .answer(file, &cmd, options, |s| {
            if !s.starts_with("PROGRESS ") {
                println!("{:.6} {s}", start.elapsed().as_secs_f64());
            }
            rows.push(s.to_owned());
            Ok(())
        })
        .unwrap();
    assert!(rows.last().unwrap().starts_with("DONE "));
    println!("COUNTS {} {}", engine.stats.proposed, engine.stats.accepted);
    rows
}

#[test]
#[ignore = "requires QW41 and NUC_QW4B full model files"]
fn full_panels() {
    let prompts = include_str!("../../experiments/2026-12-25-qwen-5tps/holdout.txt");
    let mut e = Engine::new().unwrap();
    for (fmt, path) in [
        (Format::QW41, "../build/qwen/boot/model.sfm".to_owned()),
        (Format::QW4B, std::env::var("NUC_QW4B").unwrap()),
    ] {
        let mut src = std::fs::read(path).unwrap();
        fmt.validate(&src).unwrap();
        let mut target = vec![0; fmt.size()];
        let start = Instant::now();
        panel::prepare(fmt, &src, &mut target).unwrap();
        println!(
            "PREPARED {} {:.6}",
            fmt.name(),
            start.elapsed().as_secs_f64()
        );
        // Malformed reserved bytes and non-finite data are rejected offline too.
        src[63] = 1;
        assert_eq!(fmt.validate(&src), Err("header"));
        src[63] = 0;
        let end = src.len();
        src[end - 2..].copy_from_slice(&0x7f80u16.to_le_bytes());
        assert_eq!(fmt.validate(&src), Err("numeric"));
        drop(src);
        let mut proposed = 0;
        let mut accepted = 0;
        for (i, prompt) in std::iter::once("1+1は？ 数字だけで答えて。")
            .chain(prompts.lines())
            .enumerate()
        {
            let mut baseline = None;
            for kernel in [Kernel::Pi, Kernel::PiTwin] {
                println!("CASE {} {} {}", fmt.name(), kernel.name(), i);
                let output = run(
                    &mut e,
                    &target,
                    Options {
                        format: fmt,
                        kernel,
                    },
                    prompt,
                    if i == 0 { 6 } else { 48 },
                );
                if i == 0 {
                    assert!(output.iter().any(|s| s.starts_with("TOKEN 17 ")));
                    assert_eq!(output.last().unwrap(), "DONE eos");
                }
                if let Some(reference) = &baseline {
                    assert_eq!(reference, &output);
                } else {
                    baseline = Some(output);
                }
                proposed += e.stats.proposed;
                accepted += e.stats.accepted;
            }
        }
        assert!(
            accepted > 0 && proposed > accepted,
            "expected both acceptance and rejection"
        );
    }
}

#[test]
#[ignore = "full development prompts, single-thread host comparison"]
fn development() {
    let source = std::fs::read("../build/qwen/boot/model.sfm").unwrap();
    let mut prepared = vec![0; source.len()];
    panel::prepare(Format::QW41, &source, &mut prepared).unwrap();
    let mut e = Engine::new().unwrap();
    let kernels = [Kernel::Fast, Kernel::Pi, Kernel::PiTwin];
    for (i, prompt) in include_str!("../../experiments/2026-12-25-qwen-5tps/holdout.txt")
        .lines()
        .enumerate()
    {
        let mut reference = None;
        for j in 0..3 {
            let kernel = kernels[(i + j) % 3];
            let file = if kernel.uses_panels() {
                &prepared
            } else {
                &source
            };
            println!("CASE QW41 {} {}", kernel.name(), i + 1);
            let output = run(
                &mut e,
                file,
                Options {
                    format: Format::QW41,
                    kernel,
                },
                prompt,
                48,
            );
            if kernel.uses_panels() {
                if let Some(ref other) = reference {
                    assert_eq!(other, &output);
                } else {
                    reference = Some(output);
                }
            }
        }
    }
}

#[test]
#[ignore = "requires QW41 and NUC_QW4B full model files"]
fn short_answers() {
    let cases = include_str!("../../experiments/2026-12-27-nuc-short-answers/cases.tsv");
    let mut engine = Engine::new().unwrap();
    for (format, path) in [
        (Format::QW41, "../build/qwen/boot/model.sfm".to_owned()),
        (Format::QW4B, std::env::var("NUC_QW4B").unwrap()),
    ] {
        let source = std::fs::read(path).unwrap();
        format.validate(&source).unwrap();
        let mut panels = vec![0; source.len()];
        panel::prepare(format, &source, &mut panels).unwrap();
        for (i, line) in cases.lines().enumerate() {
            // Only the question field reaches the tokenizer.
            let text = line.split_once('\t').unwrap().1.split_once('\t').unwrap().1;
            for kernel in [Kernel::Fast, Kernel::Pi] {
                if kernel == Kernel::Fast && format == Format::QW4B {
                    continue;
                }
                let file = if kernel.uses_panels() {
                    &panels
                } else {
                    &source
                };
                println!("CASE {} {} {}", format.name(), kernel.name(), i + 1);
                run(&mut engine, file, Options { format, kernel }, text, 8);
            }
        }
    }
}

#[test]
#[ignore = "requires a QW41 file"]
fn reuse() {
    let questions: Vec<_> = include_str!("../../experiments/2026-12-25-qwen-end-to-end/suffix.txt")
        .lines()
        .collect();
    let source = std::fs::read("../build/qwen/boot/model.sfm").unwrap();
    let mut prepared = vec![0; source.len()];
    panel::prepare(Format::QW41, &source, &mut prepared).unwrap();
    drop(source);
    let mut engine = Engine::new().unwrap();
    let mut last = None;
    let mut refs = Vec::new();
    for (step, (session, i)) in [(0, 0), (0, 1), (1, 0), (1, 1), (1, 1), (2, 1), (2, 1)]
        .into_iter()
        .enumerate()
    {
        if step == 6 {
            engine.forget();
        }
        let tag = if session == 0 {
            String::new()
        } else {
            format!("@{session:016x}")
        };
        let mut frame = format!(":{tag}3 ");
        for b in questions[i].bytes() {
            write!(frame, "{b:02x}").unwrap();
        }
        let mut reused = None;
        let mut ids = 0;
        let mut tokens = Vec::new();
        let start = Instant::now();
        let mut first = 0.;
        engine
            .answer(
                &prepared,
                &frame,
                Options {
                    kernel: Kernel::Pi,
                    format: Format::QW41,
                },
                |s| {
                    if s.starts_with("INPUT ") {
                        ids = s.split_whitespace().count() - 1;
                    }
                    if let Some(v) = s.strip_prefix("PREFIX ") {
                        reused = Some(v.parse::<usize>().unwrap());
                    }
                    if s.starts_with("TOKEN ") || s.starts_with("DONE ") {
                        if tokens.is_empty() {
                            first = start.elapsed().as_secs_f64();
                        }
                        tokens.push(s.to_owned());
                    }
                    Ok(())
                },
            )
            .unwrap();
        println!(
            "PREFIX step={step} q={i} input={ids} reused={reused:?} first={first:.6} {tokens:?}"
        );
        assert!(tokens.last().unwrap().starts_with("DONE "));
        match step {
            0 | 1 => {
                assert_eq!(reused, None);
                refs.push(tokens.clone());
            }
            3 => assert!(reused.is_some_and(|n| n > 24 && n < ids - 1)),
            4 => assert_eq!(reused, Some(ids - 1)),
            _ => assert_eq!(reused, Some(0)),
        }
        assert_eq!(&tokens, &refs[i]);
        if step == 1 {
            assert_ne!(last.as_ref(), Some(&tokens));
        }
        last = Some(tokens);
    }
}

#[test]
#[ignore = "first 19 tokens of the same development prompt as TestNucTrioVM"]
fn draft_boundaries() {
    let prompt = include_str!("../../experiments/2026-12-25-qwen-5tps/holdout.txt")
        .lines()
        .next()
        .unwrap();
    let format = Format::QW41;
    let source = std::fs::read("../build/qwen/boot/model.sfm").unwrap();
    let mut file = vec![0; source.len()];
    panel::prepare(format, &source, &mut file).unwrap();
    drop(source);
    let mut e = Engine::new().unwrap();
    let mut check = |kernel: Kernel| {
        println!("CASE {} {}", format.name(), kernel.name());
        let output = run(&mut e, &file, Options { format, kernel }, prompt, 19);
        let counts = (e.stats.proposed, e.stats.accepted);
        assert_eq!(counts, if kernel.routed() { (7, 6) } else { (0, 0) });
        output
    };
    let reference = check(Kernel::Pi);
    for k in [Kernel::PiByteFfn, Kernel::PiTrioWide, Kernel::PiTrioFfn] {
        assert_eq!(reference, check(k));
    }
}

#[test]
#[ignore = "full model on x86-64; NUC_TRIO_RUN selects dev, bytes, confirm or packed"]
fn trio_comparison() {
    let name = std::env::var("NUC_TRIO_RUN").unwrap_or_else(|_| "dev".into());
    let dev = include_str!("../../experiments/2026-12-25-qwen-5tps/holdout.txt");
    let confirm = include_str!("../../experiments/2026-12-27-nuc-trio/holdout.txt");
    let selected = || {
        let k = Kernel::parse(&std::env::var("NUC_TRIO_KERNEL").unwrap()).unwrap();
        assert!(k.uses_panels() && !k.parallel() && !matches!(k, Kernel::Pi | Kernel::PiTwin));
        k
    };
    let (prompts, kernels, limit, rounds): (Vec<_>, Vec<_>, _, _) = match name.as_str() {
        "bytes" => {
            assert!(panel::byte_supported(), "requires SSSE3 on x86-64");
            (
                dev.lines().collect(),
                vec![
                    Kernel::PiWide,
                    Kernel::PiByte,
                    Kernel::PiWideFfn,
                    Kernel::PiByteFfn,
                ],
                64,
                2,
            )
        }
        "dev" => (
            dev.lines().collect(),
            vec![
                Kernel::Pi,
                Kernel::PiTwin,
                Kernel::PiRoute,
                Kernel::PiTrio,
                Kernel::PiWide,
                Kernel::PiTrioWide,
            ],
            64,
            1,
        ),
        "confirm" => (
            confirm.lines().collect(),
            vec![Kernel::Pi, Kernel::PiTwin, selected()],
            96,
            2,
        ),
        "packed" => (
            std::iter::once("1+1は？ 数字だけで答えて。")
                .chain(dev.lines())
                .collect(),
            vec![Kernel::Pi, selected()],
            48,
            1,
        ),
        _ => panic!("unknown trial"),
    };
    let (format, path) = if name == "packed" {
        (Format::QW4B, std::env::var("NUC_QW4B").unwrap())
    } else {
        (Format::QW41, "../build/qwen/boot/model.sfm".into())
    };
    let source = std::fs::read(path).unwrap();
    format.validate(&source).unwrap();
    let mut prepared = vec![0; source.len()];
    let start = Instant::now();
    panel::prepare(format, &source, &mut prepared).unwrap();
    println!(
        "PREPARED {} {:.6}",
        format.name(),
        start.elapsed().as_secs_f64()
    );
    drop(source);
    let mut engine = Engine::new().unwrap();
    let mut references = vec![None; prompts.len()];
    let mut proposed = 0;
    let mut accepted = 0;
    for rep in 0..rounds {
        for (i, prompt) in prompts.iter().enumerate() {
            for j in 0..kernels.len() {
                let kernel = kernels[(i + j + rep) % kernels.len()];
                println!(
                    "TRIAL {} {} {} {}",
                    rep + 1,
                    i + 1,
                    format.name(),
                    kernel.name()
                );
                let output = run(
                    &mut engine,
                    &prepared,
                    Options { format, kernel },
                    prompt,
                    limit,
                );
                if let Some(reference) = &references[i] {
                    assert_eq!(
                        reference,
                        &output,
                        "changed output {kernel:?} case {} round {}",
                        i + 1,
                        rep + 1
                    );
                } else {
                    references[i] = Some(output);
                }
                if kernel.routed() {
                    proposed += engine.stats.proposed;
                    accepted += engine.stats.accepted;
                }
            }
        }
    }
    if kernels.iter().any(|k| k.routed()) {
        assert!(
            accepted > 0 && proposed > accepted,
            "did not exercise both speculative paths"
        );
    }
}

#[test]
#[ignore = "requires both 1.5B images, see nuc/README.md"]
fn coder15() {
    let mut engine = Engine::new().unwrap();
    for (format, var) in [
        (Format::QW41Large, "NUC_CODER15"),
        (Format::QW4BLarge, "NUC_COMPACT15"),
    ] {
        let mut file = std::fs::read(std::env::var(var).unwrap()).unwrap();
        format.validate(&file).unwrap();
        println!(
            "IMAGE {format:?} {} {:08x}",
            file.len(),
            crate::model::crc32(0, &file)
        );
        let mut panels = vec![0; format.size()];
        panel::prepare(format, &file, &mut panels).unwrap();
        for offset in [16, 28, 32, 63] {
            file[offset] ^= 1;
            assert_eq!(format.validate(&file), Err("header"));
            file[offset] ^= 1;
        }
        // Reject non-finite vector and scale values even at the end.
        let first_norm = 64 + 151936 * 1536 / 32 * (16 + format.scale_size());
        for high in [file.len() - 2, first_norm + 2] {
            let mut keep = [0; 2];
            keep.copy_from_slice(&file[high..high + 2]);
            file[high..high + 2].copy_from_slice(&0x7f80u16.to_le_bytes());
            assert_eq!(format.validate(&file), Err("numeric"));
            file[high..high + 2].copy_from_slice(&keep);
        }
        let prompt = "1+1は？ 数字だけで答えて。";
        let mut reference = None;
        for kernel in [Kernel::Fast, Kernel::Pi, Kernel::PiAvx2Mp] {
            println!("CASE {format:?} {}", kernel.name());
            let image = if kernel.uses_panels() { &panels } else { &file };
            let lines = run(&mut engine, image, Options { format, kernel }, prompt, 2);
            assert_eq!(
                lines.iter().filter(|r| r.starts_with("PROGRESS ")).count(),
                16
            );
            assert!(lines.iter().any(|r| r.starts_with("TOKEN 17 ")));
            assert_eq!(lines.last().unwrap(), "DONE eos");
            assert_eq!((engine.stats.proposed, engine.stats.accepted), (0, 0));
            if kernel == Kernel::Pi {
                reference = Some(lines);
            } else if kernel == Kernel::PiAvx2Mp {
                assert_eq!(Some(lines), reference);
                let v = engine.stats.avx;
                println!(
                    "VECTORS {} {} {} {}",
                    v.entered, v.restored, v.skipped, v.rows
                );
                assert_eq!(v.entered, v.restored);
                if v.entered > 0 {
                    assert_eq!(
                        v.rows,
                        4 * 28 * (2048 + 1536 + 2 * 8960 + 1536) + 2 * 151936
                    );
                }
            }
        }
    }
}

// Feed the same checked wire frames to the firmware engine without a VM.
// Keep the two best scores and token bytes for independent offline auditing.
#[test]
#[ignore = "requires NUC_REPLAY_MODEL and NUC_REPLAY_FRAMES"]
fn replay_frames() {
    let file = std::fs::read(std::env::var("NUC_REPLAY_MODEL").unwrap()).unwrap();
    let format = Format::from_size(file.len()).expect("unknown model size");
    let frames = std::fs::read_to_string(std::env::var("NUC_REPLAY_FRAMES").unwrap()).unwrap();
    assert!(!frames.is_empty());
    println!(
        "REPLAY {} {} {:08x}",
        format.name(),
        file.len(),
        crate::model::crc32(0, &file)
    );
    let mut panels = vec![0; file.len()];
    panel::prepare(format, &file, &mut panels).unwrap();
    drop(file);
    let mut engine = Engine::new().unwrap();
    let options = Options {
        format,
        kernel: Kernel::Pi,
    };
    for (i, frame) in frames.lines().enumerate() {
        println!("CASE {}", i + 1);
        let mut done = false;
        engine
            .answer(&panels, frame, options, |s| {
                assert!(!done && !s.starts_with("ERROR "), "{s}");
                if !s.starts_with("PROGRESS ") {
                    println!("{s}");
                }
                done = s.starts_with("DONE ");
                Ok(())
            })
            .unwrap();
        assert!(done);
    }
}

// Compare both layouts and rounding paths against the same canonical panels.
// TestNucExactVM also checks a second prompt with input KV reuse.
#[test]
#[ignore = "requires NUC_CODER15"]
fn exact15() {
    let file = std::fs::read(std::env::var("NUC_CODER15").unwrap()).unwrap();
    let format = Format::QW41Large;
    assert_eq!(crate::model::crc32(0, &file), 0x100689bc);
    let mut panels = vec![0u8; format.size()];
    let mut engine = Engine::new().unwrap();
    let prompt = "Python 3: implement def offsetpulse_287(x, y) returning x - y. Code only.";
    let mut reference = None;
    for (k, kernel) in [
        Kernel::PiAvx2Mp,
        Kernel::PiGuideAvx2Mp,
        Kernel::PiBlockGuideAvx2Mp,
    ]
    .into_iter()
    .enumerate()
    {
        if k != 1 {
            panel::prepare_for(format, &file, &mut panels, kernel.block()).unwrap();
        }
        assert!(engine.draft("7 35"));
        let lines = run(&mut engine, &panels, Options { format, kernel }, prompt, 24);
        let stats = engine.stats;
        println!(
            "CASE {} proposed={} accepted={} rows={}",
            kernel.name(),
            stats.proposed,
            stats.accepted,
            stats.avx.rows
        );
        if k == 0 {
            reference = Some(lines);
        } else {
            assert_eq!(reference.as_ref().unwrap(), &lines);
            assert!(stats.accepted > 0 && stats.accepted < stats.proposed);
        }
    }
}

// Check the larger shape on x86 independently of the emulated AVX2 path.
#[test]
#[ignore = "requires NUC_CODER3"]
fn coder3() {
    let format = Format::QW41Coder3;
    let mut file = std::fs::read(std::env::var("NUC_CODER3").unwrap()).unwrap();
    format.validate(&file).unwrap();
    println!(
        "IMAGE {format:?} {} {:08x}",
        file.len(),
        crate::model::crc32(0, &file)
    );
    for pos in [16, 28, 32, 63] {
        file[pos] ^= 1;
        assert_eq!(format.validate(&file), Err("header"));
        file[pos] ^= 1;
    }
    let last = file.len() - 2;
    let keep = [file[last], file[last + 1]];
    file[last..].copy_from_slice(&0x7f80u16.to_le_bytes());
    assert_eq!(format.validate(&file), Err("numeric"));
    file[last..].copy_from_slice(&keep);
    let mut panels = vec![0u8; format.size()];
    let mut engine = Engine::new().unwrap();
    let prompt = "Write Python function inc(x) that returns x+1. Code only.";
    let mut reference = None;
    for kernel in [
        Kernel::Pi,
        Kernel::PiBlockAvx2Mp,
        Kernel::PiBlockGuideAvx2Mp,
    ] {
        if kernel.for_format(format) != kernel {
            assert!(kernel.guided() && !crate::trio::HAS_GUIDE3);
            continue;
        }
        if !kernel.guided() {
            panel::prepare_for(format, &file, &mut panels, kernel.block()).unwrap();
        }
        assert!(engine.draft("1 35"));
        let options = Options { format, kernel };
        if kernel == Kernel::Pi {
            let rows = run(
                &mut engine,
                &panels,
                options,
                "1+1は？ 数字だけで答えて。",
                2,
            );
            assert!(rows.iter().any(|s| s.starts_with("TOKEN 17 ")));
            assert_eq!(rows.last().unwrap(), "DONE eos");
        }
        println!("KERNEL {}", kernel.name());
        let lines = run(&mut engine, &panels, options, prompt, 32);
        assert_eq!(lines.last().unwrap(), "DONE eos");
        let n = lines.iter().filter(|r| r.starts_with("TOKEN ")).count();
        let inputs = lines[0].split_ascii_whitespace().count() - 1;
        assert_eq!(
            lines.iter().filter(|s| s.starts_with("PROGRESS ")).count(),
            4 * (inputs.div_ceil(16) + n - 1)
        );
        if let Some(want) = &reference {
            assert_eq!(want, &lines);
        } else {
            reference = Some(lines);
        }
        let stats = engine.stats;
        if kernel.guided() {
            assert!(stats.proposed > 0 && stats.accepted > 0);
        } else {
            assert_eq!((stats.proposed, stats.accepted), (0, 0));
        }
    }
}

#[test]
#[ignore = "requires NUC_COMPACT3"]
fn coder3_compact() {
    let format = Format::QW4BCoder3;
    let file = std::fs::read(std::env::var("NUC_COMPACT3").unwrap()).unwrap();
    format.validate(&file).unwrap();
    println!(
        "IMAGE {format:?} {} {:08x}",
        file.len(),
        crate::model::crc32(0, &file)
    );
    let mut engine = Engine::new().unwrap();
    let mut panels = vec![0u8; format.size()];
    let mut previous = None;
    for kernel in [Kernel::Pi, Kernel::PiBlockAvx2Mp] {
        panel::prepare_for(format, &file, &mut panels, kernel.block()).unwrap();
        let rows = run(
            &mut engine,
            &panels,
            Options { format, kernel },
            "1+1は？ 数字だけで答えて。",
            2,
        );
        assert!(rows.iter().any(|s| s.starts_with("TOKEN 17 ")));
        assert_eq!(rows.last().unwrap(), "DONE eos");
        if let Some(first) = &previous {
            assert_eq!(first, &rows);
        }
        previous = Some(rows);
    }
}

#[test]
fn bounded_guide_configuration() {
    let mut engine = Engine::new().unwrap();
    assert!(engine.draft("7 55"));
    for bad in [
        "0 1", "8 1", "2 101", "2 0", "1 02", "1 80 ", "-1 2", "+4 5", "1 999", "1", "1 2\n",
    ] {
        assert!(!engine.draft(bad));
        assert_eq!((engine.draft_limit, engine.draft_percent), (7, 55));
    }
    assert!(engine.draft("1 1"));
    assert!(engine.draft("4 100"));
    for bad in [
        "1 80 single",
        "2 35 head",
        "1 35 prefer ",
        "1 35 blend x",
        "1 1 what",
    ] {
        assert!(!engine.draft(bad));
        assert_eq!(engine.draft_policy, crate::trio::Policy::CopyFirst);
    }
    for ok in ["1 100 single", "1 35 head", "1 35 prefer", "1 35 blend"] {
        assert!(engine.draft(ok));
        assert_ne!(engine.draft_policy, crate::trio::Policy::CopyFirst);
    }
    assert!(engine.draft("1 80"));
    assert_eq!(engine.draft_policy, crate::trio::Policy::CopyFirst);
    let steps = "2 50 dep-0-50";
    assert!(!engine.draft_for(steps, Format::QW41Large));
    assert!(!engine.draft_for(steps, Format::QW4BCoder3));
    assert_eq!(
        engine.draft(steps),
        crate::trio::extend::Rule::parse("dep-0-50", 2)
            .unwrap()
            .available()
    );
    if engine.step_rule.enabled() {
        assert_eq!(engine.draft_policy, crate::trio::Policy::Prefer);
        assert!(!engine.draft("2 50 dep-0-0"));
        engine.port(Some(panel::Port::Zword3));
        assert!(engine.step_rule.enabled());
        engine.port(None);
        assert!(!engine.step_rule.enabled());
        assert_eq!(engine.draft_limit, 0);
        assert!(engine.draft(steps));
        assert!(engine.draft("1 80"));
        assert!(!engine.step_rule.enabled());
    }
    assert!(!engine.shadow(true));
    engine.port(Some(panel::Port::Zword));
    assert!(engine.shadow(true) && engine.check_vnni);
    engine.port(Some(panel::Port::Mix));
    assert!(!engine.check_vnni && !engine.shadow(true));
}
