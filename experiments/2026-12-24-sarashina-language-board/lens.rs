// Append only to a temporary copy of the Pi tokenizer.
#[test]
fn matched_prompt_lengths() {
    let mut tok: Tokenizer = unsafe { core::mem::zeroed() };
    let mut ids = [0; CTX];
    let data = std::fs::read_to_string(std::env::var("LANG_INPUT").unwrap()).unwrap();
    for line in data.lines() {
        let prompt = line.split('\t').nth(2).unwrap();
        let n = tok.encode(prompt, &mut ids).unwrap();
        let mut bytes = Vec::new();
        emit(&ids[1..n - 2], |b| bytes.push(b));
        assert_eq!(bytes, prompt.as_bytes());
        println!("ENC\t{n}\t{line}");
    }
}
