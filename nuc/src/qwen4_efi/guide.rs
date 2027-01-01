//! One published OpenCode built-in guide, never a caller-selected prefix.
//! Hash all 272 known IDs even though the earlier boundary is sufficient.
//! The digest is SHA256 over little-endian u32s from probe_header.py, with
//! the pinned Qwen4 tokenizer. It contains no query, worktree or tool output.
use super::{
    Audit, Check, Checkpoint, Digest, Point, Question, Resident, Runtime, SessionKey, Sha256,
};
use alloc::format;

pub(super) const POS: usize = 256;
const CHECK: usize = 272;
const PIN: &str = "10419a952046aef34c9cf88948bfa0b9b8de1dd2af8f40a8decccb14d868fc36";

pub(super) fn matches(tokens: &[u32], body_end: usize) -> bool {
    if body_end <= CHECK || tokens.len() <= CHECK {
        return false;
    }
    let mut hash = Sha256::new();
    for id in &tokens[..CHECK] {
        hash.update(id.to_le_bytes());
    }
    format!("{:x}", hash.finalize()) == PIN
}

pub(super) struct Guide {
    // A public record has no conversation identifier or history.
    key: SessionKey,
    point: Point,
}

impl Guide {
    fn public(key: &SessionKey) -> SessionKey {
        SessionKey {
            scope: [0; 32],
            ..key.clone()
        }
    }

    pub(super) fn compatible(&self, key: &SessionKey) -> bool {
        self.key == Self::public(key)
    }

    pub(super) fn capture(
        key: &SessionKey,
        rt: &mut Runtime,
        q: &Question,
        source: &Resident<'_>,
    ) -> Check<Option<Self>> {
        // Ordinary session checkpoints have priority over this extra slot.
        let Ok(mut state) = Checkpoint::new() else {
            return Ok(None);
        };
        let audit = source.1.as_ref().map(|a| a.borrow().clone());
        if key.verify != audit.is_some()
            || audit
                .as_ref()
                .is_some_and(|a| a.route_count != 80 * POS || a.score_count != 0)
        {
            return Err("Q4 guide capture audit");
        }
        state.capture(rt, &q.tokens, POS, key.indexed)?;
        Ok(Some(Self {
            key: Self::public(key),
            point: Point { state, audit },
        }))
    }

    pub(super) fn restore(&mut self, rt: &mut Runtime, q: &Question) -> Check<Option<Audit>> {
        if self.point.state.position() != POS || self.key.verify != self.point.audit.is_some() {
            return Err("Q4 guide state");
        }
        // Checks chronological ownership of K/V, the index and the last two
        // PLE IDs. The model and layout cannot change during a request.
        self.point.state.restore(rt, &q.tokens, self.key.indexed)?;
        Ok(self.point.audit.clone())
    }
}
