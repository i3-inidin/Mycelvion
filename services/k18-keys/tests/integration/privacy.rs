//! Plays K17 as far as K18 asks it: for the legal holds on a person.

use std::future::ready;
use std::sync::{Arc, Mutex};

use http::StatusCode;
use k18_keys::adapters::holds::CONTRACT;
use mycelvion_service::local_installation::Installation;
use mycelvion_service::{Answer, Provided, Request, Server};
use mycelvion_trust::local_kernel::parts;
use mycelvion_wire::{Id, Timestamp};
use serde_json::json;

/// Everybody's holds.
pub struct Privacy {
    /// The address of K17.
    pub address: String,
    holders: Arc<Mutex<Vec<String>>>,
}

impl Privacy {
    /// Starts without any hold.
    pub async fn start(installation: &Installation) -> Self {
        let holders: Arc<Mutex<Vec<String>>> = Arc::default();
        let holds = |holders: Arc<Mutex<Vec<String>>>, _: Request| ready(Ok(answer(&holders)));
        let provided = Provided::new(CONTRACT).unwrap();
        let provided = provided.handle("checkLegalHolds", &holders, holds);
        let server = Server::new(parts("k17", provided).unwrap()).unwrap();
        let address = installation.serve("k17", server).await.unwrap();
        Self { address, holders }
    }

    /// Keeps what these components have about everybody.
    pub fn holds(&self, holders: &[&str]) {
        *self.holders.lock().unwrap() = holders.iter().map(|&name| name.to_owned()).collect();
    }
}

fn answer(holders: &Mutex<Vec<String>>) -> Answer {
    let holders = holders.lock().unwrap();
    let hold = json!({"id": Id::generate(), "holders": *holders, "since": Timestamp::now()});
    let holds = if holders.is_empty() {
        json!([])
    } else {
        json!([hold])
    };
    Answer::json(StatusCode::OK, &holds)
}
