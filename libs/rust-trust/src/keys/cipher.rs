//! AES-256-GCM of the approved library, with a random nonce that stands before the encrypted data
//! (guideline 7.5).

use aws_lc_rs::aead::{AES_256_GCM, Aad, NONCE_LEN, Nonce, RandomizedNonceKey};
use aws_lc_rs::error::Unspecified;
use zeroize::Zeroizing;

use super::SealError;

/// Encrypts data and binds it to a text that is not secret.
pub(crate) fn seal(key: &[u8], data: &[u8], bound: &str) -> Result<Vec<u8>, Unspecified> {
    let cipher = RandomizedNonceKey::new(&AES_256_GCM, key)?;
    // The room for everything is there from the start, so that no copy of the data stays behind.
    let mut sealed = Vec::with_capacity(NONCE_LEN + data.len() + AES_256_GCM.tag_len());
    sealed.extend_from_slice(&[0; NONCE_LEN]);
    sealed.extend_from_slice(data);
    let bound = Aad::from(bound.as_bytes());
    let (nonce, tag) = cipher.seal_in_place_separate_tag(bound, &mut sealed[NONCE_LEN..])?;
    let nonce: &[u8; NONCE_LEN] = nonce.as_ref();
    sealed[..NONCE_LEN].copy_from_slice(nonce);
    sealed.extend_from_slice(tag.as_ref());
    Ok(sealed)
}

/// Decrypts what [`seal`] returned for the same key and text.
pub(crate) fn open(
    key: &[u8],
    sealed: &[u8],
    bound: &str,
) -> Result<Zeroizing<Vec<u8>>, SealError> {
    let cipher = RandomizedNonceKey::new(&AES_256_GCM, key)?;
    let parts = sealed.split_first_chunk::<NONCE_LEN>();
    let (nonce, sealed) = parts.ok_or(SealError::Changed)?;
    let mut data = Zeroizing::new(sealed.to_vec());
    let bound = Aad::from(bound.as_bytes());
    let opened = cipher.open_in_place(Nonce::from(nonce), bound, &mut data);
    let length = opened.map_err(|_| SealError::Changed)?.len();
    data.truncate(length);
    Ok(data)
}
