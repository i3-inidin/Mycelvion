//! Plays K02 as far as every component asks it on its own account: the list of revocations.

use std::future::ready;
use std::sync::{Arc, Mutex, PoisonError};

use http::StatusCode;
use mycelvion_contract::Cause;
use mycelvion_service::local_installation::Installation;
use mycelvion_service::{Answer, Provided, Request, Server};
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};

use super::parts;
use crate::revocations::CONTRACT;

/// A list of revocations without people and agents behind it.
pub struct Revoked {
    address: String,
    entries: Arc<Mutex<Vec<Value>>>,
}

impl Revoked {
    /// Starts with an empty list.
    ///
    /// # Errors
    ///
    /// Returns why it cannot start.
    pub async fn start(installation: &Installation) -> Result<Self, Cause> {
        let entries = Arc::default();
        let list = |entries: Arc<Mutex<Vec<Value>>>, _: Request| ready(Ok(list(&entries)));
        let provided = Provided::new(CONTRACT)?.handle("listRevocations", &entries, list);
        let server = Server::new(parts("k02", provided)?)?;
        let address = installation.serve("k02", server).await?;
        Ok(Self { address, entries })
    }

    /// Returns where K02 listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Makes everything invalid that names this and was issued before now, e.g. the kind
    /// `principal` with a pseudonym.
    pub fn revoke(&self, kind: &str, id: &str) {
        let entry = json!({"kind": kind, "id": id, "revoked_before": Timestamp::now()});
        let mut entries = self.entries.lock().unwrap_or_else(PoisonError::into_inner);
        entries.push(entry);
    }
}

/// Answers with the whole list, whatever the caller already knows.
fn list(entries: &Mutex<Vec<Value>>) -> Answer {
    let entries = entries.lock().unwrap_or_else(PoisonError::into_inner);
    let answer = json!({"until": Timestamp::now(), "entries": *entries});
    Answer::json(StatusCode::OK, &answer)
}
