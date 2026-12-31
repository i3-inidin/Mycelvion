//! The receipt of K11 (K11 LLD 4): that K11 has given it for this token and this request, and that
//! the request is what K11 has decided about (K20 LLD 2, steps 3 and 4).

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::{HeaderMap, HeaderName};
use mycelvion_contract::{Contract, Unusable};
use mycelvion_jose_pq::{KeySet, SignatureSet};
use mycelvion_wire::{Hash, Id, read};
use serde::Deserialize;

use super::block::{Block, Reason};
use super::rest::Asked;
use super::token::{Token, of_signature, only};

/// The header with the receipt.
pub const HEADER: HeaderName = HeaderName::from_static("mycelvion-receipt");

/// The purpose of the keys with which K11 signs receipts.
pub const PURPOSE: &str = "k11.receipt";

/// The generated contract of the payload.
const PAYLOAD: &[u8] = include_bytes!("generated/k11.receipt.v1.json");

/// Reads receipts.
pub struct Receipts {
    payload: Contract,
}

/// A receipt with both signatures of K11, as far as the guardian needs it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Receipt {
    /// The ID of the action token.
    pub token: Id,
    /// The action type.
    pub action: String,
    /// The target.
    pub target: String,
    /// The hash of everything that leaves.
    pub content_hash: Hash,
    /// The hash of the parameters.
    pub params: Option<Hash>,
}

impl Receipts {
    /// Loads the contract of the payload.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when it cannot be read.
    pub fn new() -> Result<Self, Unusable> {
        let payload = Contract::load(PAYLOAD)?;
        Ok(Self { payload })
    }

    /// Returns the receipt of a request. Its signatures are valid, and nothing else is checked yet.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] for a request without one receipt of K11.
    pub fn read(&self, headers: &HeaderMap, keys: &KeySet) -> Result<Receipt, Block> {
        let invalid = |check| Block::new(Reason::ReceiptInvalid, check);
        let malformed = |error: String| invalid("malformed").because(&error);
        let text = only(headers, &HEADER).map_err(invalid)?;
        let text = URL_SAFE_NO_PAD.decode(text);
        let text = text.map_err(|error| malformed(error.to_string()))?;
        let payload = SignatureSet::parse(&text).and_then(|set| {
            set.verify(None, |header| {
                keys.find_for(PURPOSE, header.key_id.as_deref()?).cloned()
            })
        });
        let refused = |refusal| of_signature(Reason::ReceiptInvalid, &refusal, keys, PURPOSE);
        let payload = payload.map_err(refused)?;
        let checked = self.payload.check_document(&payload);
        checked.map_err(|fault| malformed(fault.to_string()))?;
        read(&payload).map_err(|error| malformed(error.to_string()))
    }
}

impl Receipt {
    /// Checks that K11 has given the receipt for this token and for what the request asks for.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] with the first thing that does not fit.
    pub fn check(&self, asked: &Asked, token: &Token) -> Result<(), Block> {
        for (fits, check) in [
            (self.token == token.claims.id, "token"),
            (self.action == asked.action.name, "action"),
            (self.target == asked.target.name, "target"),
        ] {
            if !fits {
                return Err(Block::new(Reason::ReceiptInvalid, check));
            }
        }
        Ok(())
    }

    /// Checks that the request has the parameters and contents that K11 has decided about.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] when token or receipt name other ones.
    pub fn check_contents(&self, asked: &Asked, token: &Token) -> Result<(), Block> {
        let mismatch = |check| Block::new(Reason::ContentMismatch, check);
        let params = asked.parameters.hash();
        let is_other = |hash: &Hash| *hash != params;
        if token.claims.params.as_ref().is_none_or(is_other)
            || self.params.as_ref().is_some_and(is_other)
        {
            return Err(mismatch("params"));
        }
        let content = asked.parameters.content_hash(&asked.bodies);
        let content = content.map_err(|error| mismatch("content").because(&error))?;
        if self.content_hash != content {
            return Err(mismatch("content"));
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests;
