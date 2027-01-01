//! The key service of K18: the only way to the keys of an installation (K18 LLD, sections 1 to 4).
//! Here is only what connects its parts.

pub mod adapters;
pub mod api;
pub mod config;
pub mod domain;

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::{Pending, Verifier};
use mycelvion_contract::{Cause, with_causes};
use mycelvion_service::{Base, Component, Name, Parts, Server};
use mycelvion_store::Database;
use mycelvion_trust::Kernel;
use mycelvion_wire::Timestamp;
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::{info, warn};

use crate::adapters::database::{Entries, STEPS};
use crate::adapters::evidence::EvidenceChain;
use crate::adapters::holds::Holds;
use crate::adapters::openbao::{self, OpenBao};
use crate::adapters::test_store::TestStore;
use crate::api::{Api, Refusals};
use crate::config::{Config, Store};
use crate::domain::Refusal;
use crate::domain::facade::{Facade, Ports};
use crate::domain::journal::Journal;
use crate::domain::keys::number_at;
use crate::domain::rules::Rules;
use crate::domain::store::KeyStore;

/// The version of the program; the build of the image sets it.
const VERSION: &str = match option_env!("MYCELVION_VERSION") {
    Some(version) => version,
    None => "development",
};

/// The error of a call while the database is away.
const AWAY: &str = "halted.journal";

/// The time between two signs of life of the key store.
const PULSE: Duration = Duration::from_secs(5);

/// How often a duty is done.
#[derive(Clone, Copy)]
struct Rhythm {
    /// The time between two rounds.
    pause: Duration,
    /// The time until it is tried again when it has failed.
    again: Duration,
    /// What is missing until the first round is over.
    missing: Option<&'static str>,
}

/// Something is always due.
const STEADY: Rhythm = Rhythm {
    pause: PULSE,
    again: Duration::from_secs(30),
    missing: None,
};

/// Nothing changes for a long time, but at the start many wait for it.
const COMPARISON: Rhythm = Rhythm {
    pause: Duration::from_mins(1),
    again: PULSE,
    missing: Some("the keys are not compared yet with the evidence chain"),
};

/// Something that the facade does by itself as long as the unit runs.
type Duty = for<'a> fn(&'a Facade) -> Pending<'a, Result<(), Refusal>>;

/// Describes the unit. It has the number of the component, because it answers its main contract.
#[must_use]
pub fn component() -> Component<impl AsyncFnOnce(&mut Base) -> Result<Server, Cause>> {
    Component::new("k18", VERSION, api::ERRORS, build)
}

/// Connects the unit.
async fn build(base: &mut Base) -> Result<Server, Cause> {
    let config = Config::read(&mut base.settings, &base.profile);
    let mut kernel = Kernel::new(base);
    let (halts, cutoffs) = (kernel.halts(false)?, kernel.revocations()?);
    let evidence = kernel.evidence()?;
    let holds = Holds::new(base)?;
    base.settings.check()?;
    let table = Database::start(base, config.database, &STEPS, AWAY).await?;
    let (entries, writer) = Entries::new(Arc::clone(table.access()));
    base.run("journal", writer);
    let journal: Arc<dyn Journal> = Arc::new(entries);
    let key_store = config.store.workload();
    let (sections, destructions) = (Arc::clone(&table), Arc::clone(&table));
    let (list, locks) = (Arc::clone(&table), Arc::clone(&table));
    let signatures = Arc::clone(&table);
    let ports = Ports {
        table,
        store: store(base, config.store)?,
        journal: Arc::clone(&journal),
        sections,
        signatures,
        destructions,
        list,
        locks,
        evidence: Arc::new(EvidenceChain::new(evidence)),
        halts,
        holds: Arc::new(holds),
        numbers: Box::new(|| number_at(Timestamp::now())),
    };
    let rules = Rules::parse(api::RULES)?;
    let facade = Arc::new(Facade::new(rules, config.backups, ports));
    look_after_store(base, &facade, key_store).await;
    look_after_evidence(base, &facade).await?;
    // K13 needs keys of this unit to start, so nobody waits here until the comparison is done.
    take_over(base, "destruction list", &facade, COMPARISON, |facade| {
        Box::pin(facade.compare())
    });
    take_over(base, "upkeep", &facade, STEADY, |facade| {
        Box::pin(facade.keep_house())
    });
    let waiting = Arc::clone(&facade);
    base.health
        .add_notice("decision", move || waiting.undecided());
    let numbered = Arc::clone(&facade);
    base.health
        .add_notice("clock", move || numbered.early_number());
    let keys = Arc::clone(&facade);
    let verifier = Verifier::new(&config.issuer, base.name.number(), keys, cutoffs)?;
    let catalogue = Arc::clone(&base.catalogue);
    let refusals = Refusals::new(journal, Arc::clone(&catalogue));
    let api = Arc::new(Api::new(facade, Arc::clone(&catalogue)));
    let server = Server::new(Parts {
        catalogue,
        provided: vec![api::provided(&api)?],
        verifier: Some(verifier),
        // The facade asks for halts itself, because some purposes go on during one.
        gate: None,
        recorder: Some(Arc::new(refusals)),
    });
    Ok(server?)
}

/// Prepares the key store. Whether it answers is found out later, again and again.
fn store(base: &Base, chosen: Store) -> Result<Arc<dyn KeyStore>, Cause> {
    Ok(match chosen {
        Store::Test(file) => Arc::new(TestStore::open(file)?),
        Store::OpenBao(place) => {
            let transport = base.identity.transport(openbao::WORKLOAD)?;
            Arc::new(OpenBao::new(place, transport))
        }
    })
}

/// Lets the key store show what it can do, now and as long as the unit runs. Without any key that
/// works the unit is not ready, and its health names the program that keeps the keys.
async fn look_after_store(base: &Base, facade: &Arc<Facade>, program: Option<&'static str>) {
    facade.look_after_store().await;
    base.run("key store", watch_store(Arc::clone(facade)));
    let (watched, catalogue) = (Arc::clone(facade), Arc::clone(&base.catalogue));
    base.health.add("key store", move || {
        let reason = watched.outage()?;
        let problem = catalogue.problem("halted.store").because(reason);
        Some(match program {
            Some(program) => problem.with_provider(program),
            None => problem,
        })
    });
    let watched = Arc::clone(facade);
    base.health
        .add_notice("not served", move || watched.unserved());
}

/// Lets the journal get into the evidence chain. No key is used before it is known how far K13 is.
async fn look_after_evidence(base: &Base, facade: &Arc<Facade>) -> Result<(), Cause> {
    let known = base.wait_for("evidence", async || {
        let looked = facade.look_after_evidence().await;
        looked.map_err(|refusal| api::problem(&base.catalogue, refusal).into())
    });
    known.await?;
    take_over(base, "evidence", facade, STEADY, |facade| {
        Box::pin(facade.hand_over())
    });
    let age = base.telemetry.gauge("outbox.age", "s", &[Name::Kind]);
    let watched = Arc::clone(facade);
    base.telemetry.before(move || {
        if let Some(waiting) = watched.backlog() {
            age.set(waiting.as_secs_f64(), &["section"]);
        }
    });
    Ok(())
}

/// Lets the facade do a duty as long as the unit runs. While it fails, the reason is a notice, and
/// so is what is missing before the first round.
fn take_over(base: &Base, name: &'static str, facade: &Arc<Facade>, rhythm: Rhythm, duty: Duty) {
    let (failed, failure) = watch::channel(rhythm.missing.map(str::to_owned));
    let work = repeat(name, Arc::clone(facade), rhythm, duty, failed);
    base.run(name, work);
    base.health
        .add_notice(name, move || failure.borrow().clone());
}

/// Looks after the key store again and again, and logs every change. It never ends by itself.
async fn watch_store(facade: Arc<Facade>) -> Cause {
    let mut seen = Some("nothing is known".to_owned());
    loop {
        let missing = facade.outage().or_else(|| facade.unserved());
        if missing != seen {
            if let Some(error) = &missing {
                warn!(error, "the key store does not serve everything");
            } else {
                info!("no fault of the key store is known");
            }
        }
        seen = missing;
        sleep(PULSE).await;
        facade.look_after_store().await;
    }
}

/// Does a duty again and again, and logs every change of what fails. It never ends by itself.
async fn repeat(
    name: &'static str,
    facade: Arc<Facade>,
    rhythm: Rhythm,
    duty: Duty,
    failed: watch::Sender<Option<String>>,
) -> Cause {
    loop {
        let failure = duty(&facade).await.err();
        let failure = failure.map(|refusal| with_causes(&refusal));
        let known = failed.send_replace(failure.clone());
        if known != failure {
            if let Some(error) = &failure {
                warn!(error, "{name} does not work");
            } else {
                info!("{name} works");
            }
        }
        let Rhythm { pause, again, .. } = rhythm;
        sleep(if failure.is_some() { again } else { pause }).await;
    }
}
