//! Everybody around the guardian in one place, so that a test can let one of them fail.

use std::collections::HashSet;
use std::future::ready;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bytes::Bytes;
use http::{Response, StatusCode};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};
use mycelvion_jose_pq::KeySet;
use mycelvion_trust::halt::{Scope, Use};
use mycelvion_wire::{EvidenceRef, Hash, Id, Pseudonym, Timestamp};

use super::super::{Guard, Knowledge, Outcome, Ports};
use crate::api::ERRORS;
use crate::domain::block::{Block, Reason};
use crate::domain::limits::{Allowance, Count, Counts, Domains, Kind, Limits, Reached};
use crate::domain::ports::{
    Connection, Evidence, Halts, KeySource, Ledger, Memory, Prohibitions, Recipients, Record,
    State, Stop, Way,
};
use crate::domain::receipt::Receipts;
use crate::domain::rest::{Asked, Onward};
use crate::domain::sample::{Sample, TOKEN, translator};
use crate::domain::token::{Token, Tokens, Tool};

const PATIENCE: Duration = Duration::from_secs(30);

/// Returns something that is counted.
fn counts() -> Counts {
    let count = Count {
        kind: Kind::ExternalDomain,
        index: [7; 32],
        most: 2,
    };
    Counts {
        key: "the key".to_owned(),
        each: vec![count],
    }
}

/// Plays K13, K14, K18, K19, the rulebook, the database and the tool.
pub(super) struct World {
    sample: Sample,
    /// Signs the request in place of K19 and K11.
    pub(super) forger: Option<Sample>,
    /// The code of the error of whoever does not answer.
    pub(super) missing: &'static str,
    pub(super) halted: Option<(Scope, &'static str)>,
    pub(super) state: State,
    pub(super) is_prohibited: bool,
    /// Whether the agent has sent too much already.
    pub(super) is_full: bool,
    /// How much later it is when the database has answered, and the code of what K14 says then.
    pub(super) wait: Duration,
    pub(super) meanwhile: Option<&'static str>,
    used: Mutex<HashSet<String>>,
    /// What has happened beyond the checks, in this order.
    steps: Arc<Mutex<Vec<String>>>,
    records: Mutex<Vec<String>>,
}

fn catalogue() -> Arc<Catalogue> {
    Arc::new(Catalogue::load("k20", ERRORS).unwrap())
}

impl World {
    /// Returns a world in which everything is in order but for one change.
    pub(super) fn new(change: impl FnOnce(&mut Self)) -> Arc<Self> {
        let mut world = Self {
            sample: Sample::new(),
            forger: None,
            missing: "nothing",
            halted: None,
            state: State::Consumed { epoch: 1 },
            is_prohibited: false,
            is_full: false,
            wait: Duration::ZERO,
            meanwhile: None,
            used: Mutex::default(),
            steps: Arc::default(),
            records: Mutex::default(),
        };
        change(&mut world);
        Arc::new(world)
    }

    /// Fails when the code is that of whoever does not answer.
    fn answers(&self, code: &str) -> Result<(), Problem> {
        if self.missing == code {
            return Err(catalogue().problem(code));
        }
        Ok(())
    }

    /// Reports whether the database has answered.
    fn is_later(&self) -> bool {
        !self.used.lock().unwrap().is_empty()
    }

    fn now(&self) -> Timestamp {
        let wait = self.is_later().then_some(self.wait);
        Timestamp::now().after(wait.unwrap_or_default())
    }

    fn step(&self, name: &str) {
        self.steps.lock().unwrap().push(name.to_owned());
    }

    pub(super) fn steps(&self) -> Vec<String> {
        self.steps.lock().unwrap().clone()
    }

    pub(super) fn records(&self) -> Vec<String> {
        self.records.lock().unwrap().clone()
    }
}

impl Halts for World {
    fn check(&self, _: &Call, uses: &[Use<'_>]) -> Result<(), Problem> {
        self.answers("halted.halt_state")?;
        if let Some(code) = self.meanwhile.filter(|_| self.is_later()) {
            return Err(catalogue().problem(code));
        }
        let is_halted = |each: &Use<'_>| Some((each.scope, each.target)) == self.halted;
        if uses.iter().any(is_halted) {
            return Err(catalogue().problem("halted.halt"));
        }
        Ok(())
    }
}

impl KeySource for World {
    fn of<'a>(&'a self, purpose: &'a str) -> Pending<'a, Result<Arc<KeySet>, Problem>> {
        let keys = self.answers("halted.keys");
        Box::pin(ready(
            keys.map(|()| Arc::new(self.sample.published(purpose))),
        ))
    }
}

impl Ledger for World {
    fn state<'a>(&'a self, _: &'a Call, token: &'a Id) -> Pending<'a, Result<State, Problem>> {
        assert_eq!(token.as_str(), TOKEN);
        let state = self.answers("halted.provider").map(|()| self.state);
        Box::pin(ready(state))
    }
}

impl Prohibitions for World {
    fn check<'a>(
        &'a self,
        _: &'a Call,
        asked: &'a Asked,
        _: &'a Token,
    ) -> Pending<'a, Result<(), Stop>> {
        assert_eq!(asked.action.name, "payment.create");
        let checked = self.answers("halted.rules").map_err(Stop::from);
        let speaks = Block {
            rules: vec!["no-iban@2".to_owned()],
            ..Block::new(Reason::ProhibitedContent, "rules")
        };
        let is_silent = (!self.is_prohibited).then_some(());
        let checked = checked.and_then(|()| is_silent.ok_or_else(|| speaks.into()));
        Box::pin(ready(checked))
    }
}

impl Recipients for World {
    fn hide<'a>(
        &'a self,
        sender: &'a Pseudonym,
        reached: &'a [Reached],
    ) -> Pending<'a, Result<Counts, Problem>> {
        assert_eq!(sender.as_str(), "a-01h2xcejqtf2nbrexx3vqjhp41");
        assert_eq!(reached, [], "a payment reaches nobody");
        let hidden = self.answers("internal.unexpected");
        Box::pin(ready(hidden.map(|()| counts())))
    }
}

impl Memory for World {
    fn use_once<'a>(
        &'a self,
        token: &'a Token,
        counted: &'a Counts,
    ) -> Pending<'a, Result<(), Stop>> {
        assert_eq!(*counted, counts());
        if self.is_full {
            let block = Block::new(Reason::Limit, counted.each[0].kind.word());
            return Box::pin(ready(Err(block.into())));
        }
        let used = self.answers("halted.memory").map_err(Stop::from);
        let used = used.and_then(|()| {
            self.step("used");
            let is_new = self
                .used
                .lock()
                .unwrap()
                .insert(token.claims.id.to_string());
            let again = Block::new(Reason::TokenInvalid, "used");
            is_new.then_some(()).ok_or_else(|| again.into())
        });
        Box::pin(ready(used))
    }
}

impl Way for World {
    fn open(&self) -> Pending<'_, Result<Box<dyn Connection>, Problem>> {
        let line = Line {
            steps: Arc::clone(&self.steps),
            is_cut: self.missing == "unavailable.no_answer",
        };
        let opened = self.answers("unavailable.target").map(|()| {
            self.step("opened");
            Box::new(line) as Box<dyn Connection>
        });
        Box::pin(ready(opened))
    }
}

/// An open connection to the tool.
struct Line {
    steps: Arc<Mutex<Vec<String>>>,
    is_cut: bool,
}

impl Connection for Line {
    fn send(
        self: Box<Self>,
        request: Onward,
        within: Duration,
    ) -> Pending<'static, Result<Response<Bytes>, Problem>> {
        let step = format!(
            "{} {} in {}",
            request.method,
            request.path,
            within.as_secs()
        );
        self.steps.lock().unwrap().push(step);
        if self.is_cut {
            return Box::pin(ready(Err(catalogue().problem("unavailable.no_answer"))));
        }
        let mut answer = Response::new(Bytes::from_static(b"{}"));
        *answer.status_mut() = StatusCode::CREATED;
        Box::pin(ready(Ok(answer)))
    }
}

impl Evidence for World {
    fn stopped<'a>(
        &'a self,
        call: &'a Call,
        record: Record<'a>,
    ) -> Pending<'a, Result<EvidenceRef, Problem>> {
        assert_eq!(
            call.deadline, None,
            "an entry is needed also when time is up"
        );
        let written = self.answers("halted.evidence").map(|()| {
            let of = record.token.map_or("nobody knows", |_| "the token");
            let (reason, check, rules) = (record.reason, record.check, record.rules);
            let record = format!("{reason}/{check} of {of} {rules:?}");
            self.records.lock().unwrap().push(record);
            EvidenceRef {
                sequence: 7,
                hash: Hash::sha256(b"entry"),
            }
        });
        Box::pin(ready(written))
    }
}

/// Sends the payment through a guardian in this world.
pub(super) async fn pass(world: &Arc<World>, call: &Call) -> Outcome {
    let clock = Arc::clone(world);
    let own = Knowledge {
        tool: Tool {
            id: "erp-payments".to_owned(),
            versions: vec!["3.2.0".to_owned()],
        },
        translator: translator(),
        tokens: Tokens::new().unwrap(),
        receipts: Receipts::new().unwrap(),
        allowance: Allowance::new(Limits::default(), Domains::default()),
        catalogue: catalogue(),
        patience: PATIENCE,
        clock: Box::new(move || clock.now()),
    };
    let ports = Ports {
        halts: world.clone(),
        keys: world.clone(),
        ledger: world.clone(),
        prohibitions: world.clone(),
        recipients: world.clone(),
        memory: world.clone(),
        way: world.clone(),
        evidence: world.clone(),
    };
    let request = world.forger.as_ref().unwrap_or(&world.sample).request();
    Guard::new(own, ports).pass(call, request.arrived()).await
}
