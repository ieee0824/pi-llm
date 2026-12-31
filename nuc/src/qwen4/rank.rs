//! Match the pinned Apple libc++ CPU backend's permutation of equal scores.
//! GGML compares scores only. Equal probabilities affect both expert order
//! and cutoff membership. No allocations or model-specific ID overrides.
type Scores = [f32; 256];

pub(super) fn experts(p: &Scores) -> [usize; 8] {
    let mut ids: [u8; 256] = core::array::from_fn(|i| i as u8);
    prefix(&mut ids, p, None, 16);
    core::array::from_fn(|i| ids[i] as usize)
}

// Sort small ranges stably. On an already partitioned range libc++ tries
// eight insertions beyond the first three before returning to quicksort.
fn insertion(ids: &mut [u8], p: &Scores, mut budget: usize) -> bool {
    for i in 1..ids.len() {
        let mut j = i;
        while j > 0 && p[ids[j] as usize] > p[ids[j - 1] as usize] {
            ids.swap(j, j - 1);
            j -= 1;
        }
        if j != i && i >= 3 {
            budget -= 1;
            if budget == 0 {
                return i + 1 == ids.len();
            }
        }
    }
    true
}

fn pivot(ids: &mut [u8], p: &Scores) {
    let n = ids.len();
    let m = n / 2;
    let mut triple = |a: usize, b: usize, c: usize| {
        for (i, j) in [(a, b), (b, c), (a, b)] {
            if p[ids[i] as usize] < p[ids[j] as usize] {
                ids.swap(i, j);
            }
        }
    };
    if n > 128 {
        triple(0, m, n - 1);
        triple(1, m - 1, n - 2);
        triple(2, m + 1, n - 3);
        triple(m - 1, m, m + 1);
        ids.swap(0, m);
    } else {
        triple(m, 0, n - 1);
    }
}

fn prefix(ids: &mut [u8], p: &Scores, prev: Option<f32>, depth: u8) {
    if ids.len() < 24 {
        insertion(ids, p, 256);
        return;
    }
    if depth == 0 {
        heap_sort(ids, p);
        return;
    }
    pivot(ids, p);
    let score = p[ids[0] as usize];
    // A repeated pivot at the start of a right partition consumes its
    // entire equal run. Otherwise equal values go to the right.
    let equal = prev == Some(score);
    let left = |id: u8| p[id as usize] > score || (equal && p[id as usize] == score);
    let (mut i, mut j) = (1, ids.len());
    let mut clean = true;
    loop {
        while i < j && left(ids[i]) {
            i += 1;
        }
        while i < j && !left(ids[j - 1]) {
            j -= 1;
        }
        if i >= j {
            break;
        }
        ids.swap(i, j - 1);
        clean = false;
        i += 1;
        j -= 1;
    }
    ids.swap(0, i - 1);
    let (lo, hi) = ids.split_at_mut(i);
    let mut next = Some(score);
    if !equal {
        let lo = &mut lo[..i - 1];
        if clean && insertion(lo, p, 8) {
            next = prev.map(|_| score);
        } else {
            prefix(lo, p, prev, depth - 1);
        }
    }
    if i < 8 && (equal || !clean || !insertion(hi, p, 8)) {
        prefix(hi, p, next, depth - 1);
    }
}

fn heap_sort(ids: &mut [u8], p: &Scores) {
    for root in (0..ids.len() / 2).rev() {
        sift(ids, root, |id| p[id as usize]);
    }
    for last in (1..ids.len()).rev() {
        // Floyd removal: descend to a leaf, then insert the last element.
        let mut i = 0;
        while 2 * i + 1 <= last {
            let mut child = 2 * i + 1;
            if child < last && p[ids[child + 1] as usize] < p[ids[child] as usize] {
                child += 1;
            }
            ids.swap(i, child);
            i = child;
        }
        ids.swap(i, last);
        while i != last && i > 0 && p[ids[i] as usize] < p[ids[(i - 1) / 2] as usize] {
            ids.swap(i, (i - 1) / 2);
            i = (i - 1) / 2;
        }
    }
}

fn sift<T: Copy>(heap: &mut [T], mut i: usize, score: impl Fn(T) -> f32) {
    while 2 * i + 1 < heap.len() {
        let mut child = 2 * i + 1;
        if child + 1 < heap.len() && score(heap[child + 1]) < score(heap[child]) {
            child += 1;
        }
        if score(heap[i]) < score(heap[child]) {
            break;
        }
        heap.swap(i, child);
        i = child;
    }
}

/// CPU partial_sort selects a min-heap. Its final sort cannot affect the
/// chronological attention mask, so stop once membership is known.
pub(super) fn blocks(rows: &mut [(f32, usize)], k: usize) {
    let (heap, rest) = rows.split_at_mut(k);
    for root in (0..k / 2).rev() {
        sift(heap, root, |x| x.0);
    }
    for row in rest {
        if row.0 > heap[0].0 {
            core::mem::swap(&mut heap[0], row);
            sift(heap, 0, |x| x.0);
        }
    }
}
