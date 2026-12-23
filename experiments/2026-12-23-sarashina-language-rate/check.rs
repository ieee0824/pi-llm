// Append to an isolated copy of src/text.rs, so the production tokenizer is unchanged.
#[test]
fn bilingual_token_ids() {
    let raw = std::fs::read_to_string(std::env::var("RATE_TSV").unwrap()).unwrap();
    let mut tok: Tokenizer = unsafe { core::mem::zeroed() };
    let mut ids = [0; CTX];
    assert_eq!(raw.lines().count(), 17);
    for line in raw.lines().skip(1) {
        let cols: Vec<_> = line.split('\t').collect();
        let n = tok.encode(cols[2], &mut ids).unwrap();
        let expected: Vec<usize> = cols[7].split(',').map(|s| s.parse().unwrap()).collect();
        assert_eq!(&ids[1..n - 2], &expected, "{}", cols[2]);
        let mut out = Vec::new();
        emit(&ids[1..n - 2], |byte| out.push(byte));
        assert_eq!(out, cols[2].as_bytes());
    }
}
