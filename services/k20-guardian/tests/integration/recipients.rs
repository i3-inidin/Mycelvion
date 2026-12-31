//! The key that hides recipients: one for each database, and nothing goes on without it.

use std::sync::Arc;

use k20_guardian::adapters::recipients::HiddenRecipients;
use k20_guardian::domain::limits::{Count, Kind, Reached};
use k20_guardian::domain::ports::Recipients;
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::Installation;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_trust::keys::{Keys, provider};
use mycelvion_trust::local_kernel::KeyService;
use mycelvion_wire::Pseudonym;
use tokio::join;

use super::memory::{catalogue, connected};

const AGENT: &str = "a-01h2xcejqtf2nbrexx3vqjhp41";

/// A database, and K18.
struct Around {
    local: LocalDatabase,
    installation: Installation,
    service: KeyService,
}

impl Around {
    async fn start() -> Self {
        let local = LocalDatabase::new("k20").await.unwrap();
        // The first instance makes the tables.
        connected(&local).await;
        let installation = local.installation();
        Self {
            service: KeyService::start(&installation).await.unwrap(),
            installation,
            local,
        }
    }

    /// Returns what hides recipients in one instance of the guardian.
    async fn instance(&self) -> HiddenRecipients {
        let calls = provider(self.service.address()).unwrap();
        let calls = self.installation.client("k20", calls).await.unwrap();
        let keys = Arc::new(Keys::new(calls, catalogue()));
        HiddenRecipients::new(connected(&self.local).await, keys, catalogue())
    }
}

fn reached(kind: Kind, name: &str) -> Reached {
    Reached {
        kind,
        name: name.to_owned(),
        most: 2,
    }
}

/// Hides one recipient of an agent.
async fn hide(by: &HiddenRecipients, agent: &str, whom: &Reached) -> Result<Count, Problem> {
    let agent = Pseudonym::parse(agent).unwrap();
    let counts = by.hide(&agent, std::slice::from_ref(whom)).await?;
    assert_eq!(counts.len(), 1);
    Ok(counts[0])
}

#[tokio::test]
async fn all_instances_count_for_the_same_recipient() {
    let around = Around::start().await;
    let (one, other) = (around.instance().await, around.instance().await);
    let domain = reached(Kind::ExternalDomain, "example.com");
    // Both find no key and want to make it.
    let (first, second) = join!(hide(&one, AGENT, &domain), hide(&other, AGENT, &domain));
    let first = first.unwrap();
    assert_eq!(first, second.unwrap());
    assert_eq!((first.kind, first.most), (Kind::ExternalDomain, 2));
    let restarted = around.instance().await;
    assert_eq!(hide(&restarted, AGENT, &domain).await.unwrap(), first);
}

#[tokio::test]
async fn another_agent_domain_or_kind_counts_for_itself() {
    let around = Around::start().await;
    let hidden = around.instance().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let first = hide(&hidden, AGENT, &domain).await.unwrap().index;
    let other_agent = "a-01h2xcejqtf2nbrexx3vqjhp42";
    let others = [
        (other_agent, domain),
        (AGENT, reached(Kind::ExternalDomain, "example.net")),
        (AGENT, reached(Kind::InternalAddress, "example.com")),
    ];
    for (agent, whom) in others {
        let other = hide(&hidden, agent, &whom).await.unwrap().index;
        assert_ne!(other, first, "{agent} {whom:?}");
    }
}

#[tokio::test]
async fn without_the_key_only_requests_that_reach_nobody_go_on() {
    let around = Around::start().await;
    around.service.fail(Some("halted.halt"));
    let hidden = around.instance().await;
    let agent = Pseudonym::parse(AGENT).unwrap();
    assert_eq!(hidden.hide(&agent, &[]).await.unwrap(), []);
    let domain = reached(Kind::ExternalDomain, "example.com");
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
    assert!(hidden.failure().is_some());
    // For two seconds nobody asks K18 again.
    around.service.fail(None);
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
    let restarted = around.instance().await;
    assert!(hide(&restarted, AGENT, &domain).await.is_ok());
    assert_eq!(restarted.failure(), None);
}

#[tokio::test]
async fn a_refusal_of_k18_halts_and_does_not_block() {
    let around = Around::start().await;
    around.service.fail(Some("forbidden.denied"));
    let hidden = around.instance().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
}
