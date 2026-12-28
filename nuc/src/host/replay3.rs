//! Offline policy development. Causal batches are allowed only after
//! checking every target prediction against the saved physical NUC run.
use crate::{
    accel::{floats, Matrix},
    lookahead,
    model::{Format, Kernel, Options},
    net::{Prediction, VOCAB},
    panel::{self, Port, Trial, Workers},
    text::PIECES,
    trio::{Guide, Policy},
    Engine, BATCH,
};

#[test]
#[ignore = "requires NUC_CODER3, NUC_GUIDE3 and NUC_DEV_TRACE"]
fn decisions() {
    let format = Format::QW41Coder3;
    let kernel = Kernel::PiBlockGuideAvx2Mp;
    let options = Options { format, kernel };
    let file = {
        let src = std::fs::read(std::env::var("NUC_CODER3").unwrap()).unwrap();
        format.validate(&src).unwrap();
        assert_eq!(crate::model::crc32(0, &src), 0x1ef377ed);
        let mut packed = vec![0; src.len()];
        panel::prepare_layout(format, &src, &mut packed, 16).unwrap();
        packed
    };
    let mut workers = Workers::new(kernel).unwrap();
    workers.trial = Some(Trial::new(Port::Zword, false));
    let width = format.width();
    let mut body = &file[64..];
    let embed = Matrix::read_as(&mut body, VOCAB, width, options).with_workers(&workers);
    let norm = floats(&body[..4 * width]);
    let trace = std::fs::read_to_string(std::env::var("NUC_DEV_TRACE").unwrap()).unwrap();
    let mut net = Engine::new().unwrap();
    let mut guide = Guide::new(format).unwrap();
    let mut scores = vec![0.; BATCH * VOCAB];
    let mut inputs = Vec::<usize>::new();
    let mut expected = Vec::new();
    // Optional training-free policy development cache. Write only rows from
    // the anchored development trace, never a request's KV or expected logits.
    let mut hidden = std::env::var_os("NUC_DEV_FEATURES")
        .map(|path| std::io::BufWriter::new(std::fs::File::create_new(path).unwrap()));
    let mut task = 0;
    let mut total = 0;
    println!("REPLAY BEGIN");
    for raw in trace.lines() {
        let mut words = raw.trim_start_matches("> ").split_ascii_whitespace();
        match words.next() {
            Some("INPUT") => {
                assert!(expected.is_empty() && inputs.is_empty());
                inputs.extend(words.map(|s| s.parse::<usize>().unwrap()));
                task += 1;
            }
            Some("TOKEN") => {
                let ids = words
                    .by_ref()
                    .take(2)
                    .map(|s| s.parse::<usize>().unwrap())
                    .collect::<Vec<_>>();
                let bits = words
                    .take(2)
                    .map(|s| u32::from_str_radix(s, 16).unwrap())
                    .collect::<Vec<_>>();
                expected.push((ids[0], ids[1], bits[0], bits[1]));
            }
            Some("DONE") => {
                let n = inputs.len();
                let mut target = net.networks.select(format).unwrap();
                assert!(n > 0 && !expected.is_empty() && n + expected.len() <= crate::CTX);
                inputs.extend(expected.iter().map(|p| p.0));
                let end = inputs.len() - 1;
                let mut checked = 0;
                for past in (0..end).step_by(BATCH) {
                    let ids = &inputs[past..(past + BATCH).min(end)];
                    target.advance_with(
                        &file,
                        past,
                        ids,
                        false,
                        |_| {},
                        |src, r, c| Matrix::read_as(src, r, c, options).with_workers(&workers),
                    );
                    if past + ids.len() < n {
                        continue;
                    }
                    let batch = &mut scores[..ids.len() * VOCAB];
                    target.score_rows(embed, norm, batch);
                    for (row, s) in batch.chunks_exact(VOCAB).enumerate() {
                        if past + row + 1 < n {
                            continue;
                        }
                        let j = past + row + 1 - n;
                        let p = Prediction::reference(&s[..PIECES]);
                        assert_eq!(
                            (p.best, p.second, p.score.to_bits(), p.runner.to_bits()),
                            expected[j],
                            "task={task} token={j}"
                        );
                        if let Some(out) = hidden.as_mut() {
                            use std::io::Write;
                            out.write_all(&(task as u32).to_le_bytes()).unwrap();
                            out.write_all(&(j as u32).to_le_bytes()).unwrap();
                            for value in target.head_row(row) {
                                assert!(value.is_finite());
                                out.write_all(&value.to_le_bytes()).unwrap();
                            }
                        }
                        checked += 1;
                        let prefix = &inputs[..=n + j];
                        let mut copy = [0];
                        let used = lookahead::copy(prefix, &mut copy);
                        let copied = if used == 1 { copy[0] } else { usize::MAX };
                        let mut outputs = String::new();
                        for policy in [Policy::Head, Policy::Blend] {
                            // One token can cross several thresholds but
                            // the identity of the proposal cannot change.
                            let mut proposal_id = usize::MAX;
                            let mut high = 0;
                            for threshold in [10, 20, 30, 35, 40, 50, 60, 70, 80, 90] {
                                let Some((id, _)) = guide.candidate(
                                    target.head_row(row),
                                    embed,
                                    prefix,
                                    threshold as f32 / 100.,
                                    policy,
                                ) else {
                                    break;
                                };
                                assert!(proposal_id == usize::MAX || id == proposal_id);
                                proposal_id = id;
                                high = threshold;
                            }
                            outputs.push_str(&format!(" {proposal_id} {high}"));
                        }
                        println!("CHOICE {task} {j} {} {copied}{outputs}", p.best);
                    }
                }
                assert_eq!(checked, expected.len());
                println!("EXACT {task} {checked}");
                total += checked;
                inputs.clear();
                expected.clear();
            }
            _ => {}
        }
    }
    assert!(expected.is_empty() && inputs.is_empty() && task > 0);
    if let Some(out) = hidden.as_mut() {
        use std::io::Write;
        out.flush().unwrap();
    }
    println!("REPLAY END {task} {total}");
}
