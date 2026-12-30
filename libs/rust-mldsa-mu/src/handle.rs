//! Owners of the three AWS-LC objects this crate uses. Each frees its object exactly once.

use std::ptr::{self, NonNull};

use aws_lc_sys as aws;

use crate::{Refused, SEED_BYTES, SUCCESS};

/// An ML-DSA-65 private key.
pub(crate) struct Key(NonNull<aws::EVP_PKEY>);

impl Key {
    /// Expands a private key from its seed.
    pub(crate) fn from_seed(seed: &[u8; SEED_BYTES]) -> Result<Self, Refused> {
        // SAFETY: the seed has `len` readable bytes; AWS-LC copies them.
        let key = unsafe {
            aws::EVP_PKEY_pqdsa_new_raw_private_key(aws::NID_MLDSA65, seed.as_ptr(), seed.len())
        };
        NonNull::new(key)
            .map(Self)
            .ok_or(Refused("read the private key"))
    }
}

impl Drop for Key {
    fn drop(&mut self) {
        // SAFETY: the pointer came from AWS-LC and is freed only here.
        unsafe { aws::EVP_PKEY_free(self.0.as_ptr()) }
    }
}

/// A context prepared for signing with one key. AWS-LC keeps its own reference to the key.
pub(crate) struct KeyContext(NonNull<aws::EVP_PKEY_CTX>);

impl KeyContext {
    /// Prepares signing with a key.
    pub(crate) fn new(key: &Key) -> Result<Self, Refused> {
        // SAFETY: the key is valid; no engine.
        let context = unsafe { aws::EVP_PKEY_CTX_new(key.0.as_ptr(), ptr::null_mut()) };
        let context = NonNull::new(context)
            .map(Self)
            .ok_or(Refused("use the private key"))?;
        // SAFETY: the context is valid and has a key.
        if unsafe { aws::EVP_PKEY_sign_init(context.as_ptr()) } != SUCCESS {
            return Err(Refused("prepare the signature"));
        }
        Ok(context)
    }

    /// Returns the pointer for a call that ends before this owner does.
    pub(crate) fn as_ptr(&self) -> *mut aws::EVP_PKEY_CTX {
        self.0.as_ptr()
    }
}

impl Drop for KeyContext {
    fn drop(&mut self) {
        // SAFETY: the pointer came from AWS-LC and is freed only here.
        unsafe { aws::EVP_PKEY_CTX_free(self.0.as_ptr()) }
    }
}

/// A hash in progress.
pub(crate) struct Digest(NonNull<aws::EVP_MD_CTX>);

impl Digest {
    /// Creates an empty hash context.
    pub(crate) fn new() -> Result<Self, Refused> {
        // SAFETY: the function takes no input and returns null when memory is short.
        let context = unsafe { aws::EVP_MD_CTX_new() };
        NonNull::new(context)
            .map(Self)
            .ok_or(Refused("start a hash"))
    }

    /// Returns the pointer for a call that ends before this owner does.
    pub(crate) fn as_ptr(&self) -> *mut aws::EVP_MD_CTX {
        self.0.as_ptr()
    }
}

impl Drop for Digest {
    fn drop(&mut self) {
        // SAFETY: the pointer came from AWS-LC and is freed only here.
        unsafe { aws::EVP_MD_CTX_free(self.0.as_ptr()) }
    }
}
