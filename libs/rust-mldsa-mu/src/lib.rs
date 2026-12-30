//! ML-DSA-65 signatures over an external μ, the message representative of FIPS 204 (K18 LLD 4.2
//! and 4.11).
//!
//! K18 receives μ instead of the message, so that no content reaches the key service. AWS-LC signs
//! μ through `EVP_PKEY_sign`, but `aws-lc-rs` offers only signatures over whole messages. This crate
//! is the one place that calls AWS-LC directly, and therefore the only crate with `unsafe` code
//! (ADR-0041). It holds no cryptography of its own, and it goes away once `aws-lc-rs` signs μ.

use std::ptr;

use aws_lc_sys as aws;

mod handle;

use handle::{Digest, Key, KeyContext};

/// Length of μ in bytes.
pub const MU_BYTES: usize = 64;

/// Length of the seed an ML-DSA private key is made from.
pub const SEED_BYTES: usize = 32;

/// Length of an ML-DSA-65 signature.
pub const SIGNATURE_BYTES: usize = 3309;

/// What AWS-LC returns when an operation succeeded.
const SUCCESS: i32 = 1;

/// AWS-LC refused an operation. It gives no reason that a caller could act on.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("AWS-LC could not {0}")]
pub struct Refused(&'static str);

/// Signs μ with the ML-DSA-65 key made from a seed.
///
/// The expanded private key exists only during the call; AWS-LC clears its memory when it frees the
/// key. The signature is randomised, as FIPS 204 recommends.
///
/// # Errors
///
/// Returns [`Refused`] when AWS-LC rejects the key or cannot sign.
pub fn sign(seed: &[u8; SEED_BYTES], mu: &[u8; MU_BYTES]) -> Result<Vec<u8>, Refused> {
    let key = Key::from_seed(seed)?;
    let context = KeyContext::new(&key)?;
    let mut signature = vec![0_u8; SIGNATURE_BYTES];
    let mut length = signature.len();
    // SAFETY: the context is valid and prepared for signing; the signature buffer has `length`
    // writable bytes and μ has `MU_BYTES` readable ones. AWS-LC writes at most `length` bytes and
    // stores how many it wrote in `length`.
    let result = unsafe {
        aws::EVP_PKEY_sign(
            context.as_ptr(),
            signature.as_mut_ptr(),
            &raw mut length,
            mu.as_ptr(),
            mu.len(),
        )
    };
    if result != SUCCESS || length != SIGNATURE_BYTES {
        return Err(Refused("sign the message representative"));
    }
    Ok(signature)
}

/// Computes μ of a message for pure ML-DSA with an empty context:
/// `SHAKE256(SHAKE256(public key, 64) || 0x00 || 0x00 || message, 64)`.
///
/// # Errors
///
/// Returns [`Refused`] when AWS-LC cannot hash.
pub fn representative(public_key: &[u8], message: &[u8]) -> Result<[u8; MU_BYTES], Refused> {
    let key_hash = shake256(&[public_key])?;
    // The two zero bytes say: the message is not hashed before, and the context is empty.
    shake256(&[&key_hash, &[0, 0], message])
}

/// Hashes the parts one after the other with SHAKE256 to 64 bytes.
fn shake256(parts: &[&[u8]]) -> Result<[u8; MU_BYTES], Refused> {
    let digest = Digest::new()?;
    // SAFETY: the digest context is valid; `EVP_shake256` returns a static description; no engine.
    let mut result =
        unsafe { aws::EVP_DigestInit_ex(digest.as_ptr(), aws::EVP_shake256(), ptr::null_mut()) };
    for part in parts {
        if result == SUCCESS {
            // SAFETY: the digest context is prepared, and the part has `len` readable bytes.
            result =
                unsafe { aws::EVP_DigestUpdate(digest.as_ptr(), part.as_ptr().cast(), part.len()) };
        }
    }
    let mut output = [0_u8; MU_BYTES];
    if result == SUCCESS {
        // SAFETY: the digest context is prepared, and the output has `len` writable bytes.
        result =
            unsafe { aws::EVP_DigestFinalXOF(digest.as_ptr(), output.as_mut_ptr(), output.len()) };
    }
    if result == SUCCESS {
        Ok(output)
    } else {
        Err(Refused("hash with SHAKE256"))
    }
}
