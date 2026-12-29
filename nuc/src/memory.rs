//! Never map a guessed address. Keep exclusive ownership of the pages until
//! all readers have finished. No writes to any physical disk.
use crate::Check;
use core::{ptr::NonNull, slice};
use uefi::boot::{self, AllocateType, MemoryType};

pub struct Pages {
    ptr: NonNull<u8>,
    len: usize,
}

impl Pages {
    pub fn new(how: AllocateType, len: usize) -> Check<Self> {
        let ptr = boot::allocate_pages(how, MemoryType::LOADER_DATA, len.div_ceil(4096))
            .map_err(|_| "allocate pages")?;
        // SAFETY: this is freshly allocated, writable LoaderData. Initialize
        // every byte that will be exposed as a Rust slice.
        unsafe { ptr.as_ptr().write_bytes(0, len) };
        Ok(Self { ptr, len })
    }

    #[cfg(feature = "qwen4")]
    pub fn read_only(&self) -> &[u8] {
        // SAFETY: new initialized every byte, and &self excludes writes
        // through bytes() for the lifetime of this slice.
        unsafe { slice::from_raw_parts(self.ptr.as_ptr(), self.len) }
    }

    pub fn bytes(&mut self) -> &mut [u8] {
        // SAFETY: only self owns these page-aligned initialized bytes.
        unsafe { slice::from_raw_parts_mut(self.ptr.as_ptr(), self.len) }
    }
}

impl Drop for Pages {
    fn drop(&mut self) {
        // SAFETY: the last borrow has ended, Boot Services are still active.
        unsafe {
            let _ = boot::free_pages(self.ptr, self.len.div_ceil(4096));
        }
    }
}
