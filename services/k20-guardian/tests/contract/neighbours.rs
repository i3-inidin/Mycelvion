//! Stand-ins for K11 and K19. Each says the same to everybody until a test changes it.

use std::future::ready;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use http::StatusCode;
use k20_guardian::adapters::{ledger, rulebook};
use k20_guardian::domain::rulebook::PURPOSE;
use mycelvion_contract::{Catalogue, Cause};
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};
use mycelvion_trust::local_kernel::{LocalKeys, parts};
use mycelvion_wire::{Hash, Timestamp, canonical};
use serde_json::{Value, json};

/// A component with one operation.
pub struct Neighbour {
    /// Where it is.
    pub address: String,
    kept: Arc<Kept>,
}

struct Kept {
    catalogue: Arc<Catalogue>,
    says: Mutex<Result<Value, &'static str>>,
}

impl Neighbour {
    /// Plays K19, where K11 has consumed every token.
    pub async fn ledger(installation: &Installation) -> Result<Self, Cause> {
        let kept = Kept::new("k19", json!({"state": "consumed"}))?;
        let tell = |kept: Arc<Kept>, request: Request| ready(kept.state(&request));
        let provided = Provided::new(ledger::CONTRACT)?.handle("getTokenState", &kept, tell);
        Self::start(installation, "k19", kept, provided).await
    }

    /// Plays K11, where these rule documents are in force.
    pub async fn rulebook(installation: &Installation, documents: Value) -> Result<Self, Cause> {
        let kept = Kept::new("k11", documents)?;
        let tell = |kept: Arc<Kept>, _: Request| ready(kept.answer());
        let provided = Provided::new(rulebook::CONTRACT)?;
        let provided = provided.handle("listRuleDocuments", &kept, tell);
        Self::start(installation, "k11", kept, provided).await
    }

    async fn start(
        installation: &Installation,
        name: &str,
        kept: Arc<Kept>,
        provided: Provided,
    ) -> Result<Self, Cause> {
        let server = Server::new(parts(name, provided)?)?;
        let address = installation.serve(name, server).await?;
        Ok(Self { address, kept })
    }

    /// Changes what it says: an answer, or an error such as `halted.evidence`.
    pub fn says(&self, says: Result<Value, &'static str>) {
        *self.kept.says.lock().unwrap() = says;
    }
}

impl Kept {
    fn new(component: &str, says: Value) -> Result<Arc<Self>, Cause> {
        Ok(Arc::new(Self {
            catalogue: catalogue(component)?,
            says: Mutex::new(Ok(says)),
        }))
    }

    fn answer(&self) -> Outcome {
        let says = self.says.lock().unwrap().clone();
        let says = says.map_err(|reason| self.catalogue.problem(reason))?;
        Ok(Answer::json(StatusCode::OK, &says))
    }

    /// Completes what it says for the token that somebody asks for.
    fn state(&self, request: &Request) -> Outcome {
        let says = self.says.lock().unwrap().clone();
        let mut state = says.map_err(|reason| self.catalogue.problem(reason))?;
        state["jti"] = json!(request.path("jti"));
        state["epoch"] = json!(1);
        state["expires"] = json!(Timestamp::now().after(Duration::from_mins(1)));
        Ok(Answer::json(StatusCode::OK, &state))
    }
}

/// Returns a prohibition of the product for every action, as K11 gives it out when it is in force.
pub fn prohibition(keys: &LocalKeys, id: &str, rule: &str) -> Value {
    let content = json!({
        "id": id, "tier": "baseline", "type": "prohibition", "title": "A rule of a test",
        "reason_code": "test", "owner": "test", "action_types": ["*"],
        "rego": format!("package rule\n{rule}\n"),
    });
    let hash = Hash::sha256(&canonical(&content).unwrap());
    let signed = json!({"area": "", "hash": hash, "id": id, "version": 1});
    let signature = keys.sign(PURPOSE, &canonical(&signed).unwrap());
    json!({
        "content": content, "version": 1, "state": "active", "hash": hash,
        "signature": signature.unwrap().detach(),
    })
}
