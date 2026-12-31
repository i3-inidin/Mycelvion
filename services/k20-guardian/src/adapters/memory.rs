//! The tokens that have reached the tool and what counts for the limits, in the guardian's own
//! database (K20 LLD 2.5).

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_store::{Database, Fault, Parameter, Step, Type};
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::warn;

use crate::domain::block::{Block, Reason};
use crate::domain::limits::Counts;
use crate::domain::ports::{Memory, Stop};
use crate::domain::token::{SKEW, Token};

/// The error of the unit when nobody can say whether a token was used.
pub const AWAY: &str = "halted.memory";
/// The error of the unit without the key with which earlier requests were counted.
pub const NO_KEY: &str = "halted.keys";

/// The steps of the schema in their order.
pub const STEPS: [Step; 2] = [
    (
        "0001_used_tokens.sql",
        include_str!("memory/0001_used_tokens.sql"),
    ),
    ("0002_sends.sql", include_str!("memory/0002_sends.sql")),
];

/// Adds a token that nobody has added before and counts its request, in one statement. The database
/// knows nothing about tokens that were issued before it began.
const USE: &str = "SELECT use_token(
    $1, to_timestamp($2), to_timestamp($3), $4, $5, $6, $7, make_interval(hours => $8))";

/// Forgets the tokens that have ended an hour ago, and what cannot count any more: the contract of
/// the configuration allows 168 hours at the most. So the past is still there when somebody chooses
/// a longer time, and no instance forgets what counts for another one.
const FORGET: &str = "DELETE FROM used_tokens WHERE expires < now() - interval '1 hour'";
const FORGET_SENDS: &str = "DELETE FROM sends WHERE sent < now() - interval '168 hours'";

/// The time between two rounds of forgetting, and after a round that has failed.
const ROUND: Duration = Duration::from_mins(10);
const AGAIN: Duration = Duration::from_secs(30);

/// Remembers which tokens have reached the tool, and how often agents have sent to whom. All
/// instances of a guardian share the database.
pub struct UsedTokens {
    database: Arc<Database>,
    catalogue: Arc<Catalogue>,
    /// For how many hours a request counts.
    hours: i32,
    failure: watch::Sender<Option<String>>,
}

impl UsedTokens {
    /// Takes the database of the guardian, whose schema is current.
    #[must_use]
    pub fn new(database: Arc<Database>, catalogue: Arc<Catalogue>, hours: i32) -> Self {
        Self {
            database,
            catalogue,
            hours,
            failure: watch::Sender::new(None),
        }
    }

    /// Lets the database use up a token and count its request, and returns what it says.
    async fn ask(&self, token: &Token, counts: &Counts) -> Result<String, Cause> {
        let (claims, each) = (&token.claims, &counts.each);
        let indexes: Vec<_> = each.iter().map(|count| count.index.as_slice()).collect();
        let kinds: Vec<_> = each.iter().map(|count| count.kind.word()).collect();
        let limits: Vec<_> = each.iter().map(|count| i64::from(count.most)).collect();
        let values: [Parameter<'_>; 8] = [
            (&claims.id.as_str(), Type::TEXT),
            // The clocks of K19 and of the database may differ.
            (&claims.issued_at.saturating_sub(SKEW), Type::INT8),
            (&claims.expires, Type::INT8),
            (&counts.key, Type::TEXT),
            (&indexes, Type::BYTEA_ARRAY),
            (&kinds, Type::TEXT_ARRAY),
            (&limits, Type::INT8_ARRAY),
            (&self.hours, Type::INT4),
        ];
        let rows = self.database.query(USE, &values).await?;
        let row = rows.first().ok_or("the memory has said nothing")?;
        Ok(row.try_get(0)?)
    }

    /// Returns why a request does not go on. Whatever nobody knows is a halt.
    fn refusal(&self, said: &str, counts: &Counts) -> Stop {
        let halted = |code, reason: &str| -> Stop {
            self.catalogue.problem(code).because(reason).into()
        };
        match said {
            "used" => Block::new(Reason::TokenInvalid, "used").into(),
            "unknown" => halted(AWAY, "the token is older than the memory"),
            "other_key" => halted(NO_KEY, "earlier requests were counted with another key"),
            other => {
                let mut kinds = counts.each.iter().map(|count| count.kind.word());
                match kinds.find(|kind| *kind == other) {
                    Some(kind) => Block::new(Reason::Limit, kind).into(),
                    None => halted(AWAY, "the memory has said something unknown"),
                }
            }
        }
    }

    /// Forgets once what nobody needs any more.
    async fn forget_once(&self) -> Result<(), Fault> {
        self.database.execute(FORGET, &[]).await?;
        self.database.execute(FORGET_SENDS, &[]).await?;
        Ok(())
    }

    /// Forgets old tokens and counts again and again. It never ends by itself.
    pub async fn forget(self: Arc<Self>) -> Cause {
        loop {
            let failure = self.forget_once().await.err();
            let pause = if failure.is_some() { AGAIN } else { ROUND };
            let failure = failure.map(|fault| with_causes(&fault));
            let before = self.failure.send_replace(failure.clone());
            if let (Some(error), None) = (failure, before) {
                warn!(error, "used tokens and counts are not forgotten");
            }
            sleep(pause).await;
        }
    }

    /// Tells why nothing was forgotten the last time, or nothing.
    #[must_use]
    pub fn failure(&self) -> Option<String> {
        self.failure.borrow().clone()
    }
}

impl Memory for UsedTokens {
    fn use_once<'a>(
        &'a self,
        token: &'a Token,
        counts: &'a Counts,
    ) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async move {
            match self.ask(token, counts).await {
                Ok(said) if said == "new" => Ok(()),
                Ok(said) => Err(self.refusal(&said, counts)),
                Err(cause) => Err(self.catalogue.problem(AWAY).because(cause).into()),
            }
        })
    }
}
