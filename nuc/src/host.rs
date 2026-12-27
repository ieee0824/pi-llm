//! Opt-in CPU checks at full model size, including SSE2/SSSE3 on x86-64.
//! Rosetta timings are not NUC timings.
use crate::model::{Format, Kernel, Options};
use crate::{panel, Engine};
use std::fmt::Write;
use std::time::Instant;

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
