//! The start of a unit, in the same order everywhere: its settings, its health, its certificate,
//! its reception, and then its component.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_identity::{Identity, Name, Refusal};
use tracing::{info, warn};

use super::base::Patience;
use super::entrance::Entrance;
use super::observe::Reporting;
use super::parts::Parts;
use super::reception::Reception;
use super::{Base, Component, Failed, Health, Running, enrol, health};
use crate::{Host, Server, Settings};

/// Where a unit listens when nothing else is set: on every address of the machine.
const LISTEN: &str = ":8443";

/// How long the start waits for other components.
const WAIT: Duration = Duration::from_mins(2);
const LONGEST_WAIT: Duration = Duration::from_hours(1);

/// Gives every unit its certificate and says which ones are revoked.
const AUTHORITY: &str = "k22";

/// The settings that every unit has.
struct Common {
    name: Name,
    profile: String,
    address: Option<String>,
    health_address: Option<String>,
    reporting: Reporting,
    wait: Duration,
}

impl Common {
    /// Reads the settings of a unit with a name in certificates.
    fn read(settings: &mut Settings, workload: &str) -> Result<Self, Cause> {
        let installation = settings.text("INSTALLATION");
        let profile = settings.text("PROFILE");
        let address = settings.optional("LISTEN");
        let health_address = settings.optional("HEALTH_LISTEN");
        let reporting = Reporting::read(settings);
        let wait = settings.duration("START_WAIT", WAIT, Duration::ZERO, LONGEST_WAIT);
        let checked = settings.check();
        checked.map_err(|faults| Failed::new("settings", faults))?;
        Ok(Self {
            name: Name::new(&installation, workload)?,
            profile,
            address,
            health_address,
            reporting,
            wait,
        })
    }
}

/// Goes through the start of a unit. What it has started goes on until the unit ends.
pub(super) async fn start<B>(
    component: Component<B>,
    mut settings: Settings,
    running: &mut Running,
) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let common = Common::read(&mut settings, component.workload)?;
    let catalogue = Catalogue::load(component.number(), component.catalogue)?;
    let catalogue = Arc::new(catalogue);
    let health = Arc::new(Health::new(component.workload, component.version));
    let telemetry = common
        .reporting
        .telemetry(&common.name, component.version)?;
    let watched = telemetry.clone();
    health.add_notice("telemetry", move || watched.failure());
    answer_health_checks(common.health_address.as_deref(), &health, &running.parts).await?;

    let patience = Patience::new(Arc::clone(&health), common.wait);
    let enrolled = patience.wait_for(AUTHORITY, async || match &component.enrol {
        Some(enrol) => Ok(enrol(common.name.clone()).await?),
        None => enrol::at_authority(common.name.clone(), &mut settings).await,
    });
    let identity = Arc::new(enrolled.await?);
    keep_current(&identity, &catalogue, &health, &running.parts);
    let reports = &running.reports;
    reports.start(common.reporting, &telemetry, &identity, &health)?;

    let base = Base {
        name: common.name,
        profile: common.profile,
        settings,
        identity,
        catalogue,
        health,
        telemetry,
        parts: running.parts.clone(),
        patience,
        entrances: Vec::new(),
    };
    let address = common.address.as_deref().unwrap_or(LISTEN);
    answer_components(component.build, base, address, running).await
}

/// Lets everybody on the machine of the unit ask for its health.
async fn answer_health_checks(
    address: Option<&str>,
    health: &Arc<Health>,
    parts: &Parts,
) -> Result<(), Cause> {
    let listener = health::open(address).await?;
    let address = listener.local_addr()?.to_string();
    info!(address, "answering health checks");
    let answering = health::serve(listener, Arc::clone(health));
    parts.start("health listener", answering);
    parts.start("health", Arc::clone(health).watch());
    Ok(())
}

/// Renews certificate, bundle and lists until the unit ends. Without them the unit is not ready.
fn keep_current(
    identity: &Arc<Identity>,
    catalogue: &Arc<Catalogue>,
    health: &Health,
    parts: &Parts,
) {
    let (kept, catalogue) = (Arc::clone(identity), Arc::clone(catalogue));
    health.add("identity", move || {
        let reason = kept.degraded()?;
        let problem = catalogue.problem("halted.provider");
        Some(problem.with_provider(AUTHORITY).because(reason))
    });
    parts.start("identity", renew(Arc::clone(identity)));
}

async fn renew(identity: Arc<Identity>) -> Cause {
    let report = |refusal: Refusal| {
        warn!(error = with_causes(&refusal), "identity not refreshed");
    };
    identity.run(report).await;
    "the identity is no longer renewed".into()
}

/// Lets other components in, first to the health of the unit and then to its component as well.
async fn answer_components<B>(
    build: B,
    mut base: Base,
    address: &str,
    running: &mut Running,
) -> Result<(), Cause>
where
    B: AsyncFnOnce(&mut Base) -> Result<Server, Cause>,
{
    let (catalogue, telemetry) = (Arc::clone(&base.catalogue), base.telemetry.clone());
    let reception = Arc::new(Reception::new(catalogue, telemetry, &base.health)?);
    let host: Arc<dyn Host> = Arc::clone(&reception) as _;
    let purpose = "answering other components";
    let entrance = Entrance::open(purpose, address, &base.identity, host).await?;
    let address = entrance.address.clone();
    running.entrances.serve(entrance);

    let server = build(&mut base).await;
    let failed = |reason: Cause| {
        let workload = base.name.component();
        Failed::new(format!("start {workload}"), reason)
    };
    let checked = base.settings.check();
    checked.map_err(|faults| failed(faults.into()))?;
    let server = server.map_err(failed)?;
    let server = Arc::new(server.reporting_to(base.telemetry.clone()));
    reception.open(Arc::clone(&server));
    base.health.started(server.contracts());
    info!(address, profile = base.profile, "ready");
    for entrance in base.entrances {
        running.entrances.serve(entrance);
    }
    Ok(())
}
