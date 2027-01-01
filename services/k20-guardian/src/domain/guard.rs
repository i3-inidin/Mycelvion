//! The order of the checks (K20 LLD 2). A request that does not pass all of them never reaches the
//! tool, and one that passes reaches it once.

use std::sync::Arc;
use std::time::{Duration, Instant};

use bytes::Bytes;
use http::{HeaderMap, Response};
use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Class, Problem, with_causes};
use mycelvion_jose_pq::KeySet;
use mycelvion_trust::halt::Use;
use mycelvion_wire::Timestamp;
use tokio::time::timeout;
use tracing::error;

use super::block::{Block, Reason};
use super::limits::Allowance;
use super::ports::{
    Blocks, Connection, Evidence, Halts, KeySource, Ledger, Memory, Prohibitions, Recipients,
    Record, State, Stop, Way,
};
use super::receipt::{self, Receipts};
use super::rest::{Arrived, Asked, Onward, Translator};
use super::token::{self, Claims, Token, Tokens, Tool};

/// The time that has to be left for the tool.
const LEAST: Duration = Duration::from_secs(1);

/// Whom the guardian asks.
pub struct Ports {
    /// K14.
    pub halts: Arc<dyn Halts>,
    /// K18.
    pub keys: Arc<dyn KeySource>,
    /// K19.
    pub ledger: Arc<dyn Ledger>,
    /// The rulebook of K11.
    pub prohibitions: Arc<dyn Prohibitions>,
    /// What hides recipients from the database.
    pub recipients: Arc<dyn Recipients>,
    /// The database of the guardian.
    pub memory: Arc<dyn Memory>,
    /// The way to the tool.
    pub way: Arc<dyn Way>,
    /// K13.
    pub evidence: Arc<dyn Evidence>,
    /// Whoever wants to know about blocks.
    pub blocks: Arc<dyn Blocks>,
}

/// What the guardian knows by itself.
pub struct Knowledge {
    /// The tool behind it.
    pub tool: Tool,
    /// Reads the requests to the tool.
    pub translator: Translator,
    /// Reads action tokens.
    pub tokens: Tokens,
    /// Reads receipts.
    pub receipts: Receipts,
    /// How often an agent may send to whom.
    pub allowance: Allowance,
    /// The errors of the component.
    pub catalogue: Arc<Catalogue>,
    /// How long the tool may take for its answer.
    pub patience: Duration,
    /// Tells the time.
    pub clock: Box<dyn Fn() -> Timestamp + Send + Sync>,
}

/// Decides about every request to one tool.
pub struct Guard {
    own: Knowledge,
    ports: Ports,
}

/// What became of a request (K20 LLD 2.3).
#[derive(Debug)]
pub enum Outcome {
    /// The tool has answered.
    Forwarded(Response<Bytes>),
    /// Nothing went to the tool.
    Stopped(Failure),
    /// The request went to the tool, and nobody knows whether it has acted.
    Unanswered(Failure),
}

/// What the sender gets instead of an answer of the tool.
#[derive(Debug)]
pub struct Failure {
    /// The error.
    pub problem: Problem,
    /// What the action token says, only when its signature is valid: everybody can write anything
    /// into a token that nobody has signed.
    pub token: Option<Claims>,
}

/// A request that has passed every check, and the open connection for it.
struct Passed {
    connection: Box<dyn Connection>,
    onward: Onward,
}

impl Guard {
    /// Puts the parts together.
    #[must_use]
    pub fn new(own: Knowledge, ports: Ports) -> Self {
        Self { own, ports }
    }

    /// Takes a request through all checks to the tool. The caller of the call has to be a sender
    /// that the guardian knows.
    pub async fn pass(&self, call: &Call, arrived: Arrived<'_>) -> Outcome {
        let mut token = None;
        let passed = self.check_in_time(call, arrived, &mut token).await;
        let token = token.map(|token| token.claims);
        let Passed { connection, onward } = match passed {
            Ok(passed) => passed,
            Err(stop) => return self.stop(call, stop, token).await,
        };
        // From here on nobody can say any more that nothing was sent.
        match connection.send(onward, self.time_for_tool(call)).await {
            Ok(answer) => Outcome::Forwarded(answer),
            Err(problem) => Outcome::Unanswered(Failure { problem, token }),
        }
    }

    /// Checks that no halt covers the tool. When nobody knows, it is halted.
    pub(crate) fn is_open(&self, call: &Call) -> Result<(), Problem> {
        self.ports.halts.check(call, &[self.own.tool.in_halts()])
    }

    /// Stops a request without its body. Only a block uses up the token, and during a halt nothing
    /// is blocked.
    pub async fn unread(&self, call: &Call, headers: &HeaderMap, stop: Stop) -> Outcome {
        let stop = self.is_open(call).err().map_or(stop, Stop::from);
        let token = match stop {
            Stop::Blocked(_) => self.token_in(headers).await,
            Stop::Missing(_) => None,
        };
        self.stop(call, stop, token.map(|token| token.claims)).await
    }

    /// Reads a request. One that is blocked here names its token all the same.
    async fn read(&self, arrived: Arrived<'_>, known: &mut Option<Token>) -> Result<Asked, Block> {
        let asked = self.own.translator.read(arrived);
        if asked.is_err() {
            *known = self.token_in(arrived.headers).await;
        }
        asked
    }

    /// Returns the token of a request that is blocked before anybody has looked at it, so that K11
    /// learns which execution has ended. What is wrong with a token has no influence on the reason.
    async fn token_in(&self, headers: &HeaderMap) -> Option<Token> {
        let read = |keys: &KeySet| self.own.tokens.read(headers, keys);
        self.signed(token::PURPOSE, read).await.ok()
    }

    /// Reads something that others have signed. When the key can be newer than the keys that the
    /// guardian has, it gets newer ones before it decides: after an emergency rotation K18 signs at
    /// once with a new key. Without an answer of K18 that is a halt and no block.
    async fn signed<T>(
        &self,
        purpose: &str,
        read: impl Fn(&KeySet) -> Result<T, Block>,
    ) -> Result<T, Stop> {
        let asked = Instant::now();
        let keys = self.ports.keys.of(purpose).await?;
        let first = read(&keys);
        if !first.as_ref().is_err_and(|block| block.needs_keys) {
            return first.map_err(Stop::from);
        }
        let keys = self.ports.keys.since(purpose, asked).await?;
        read(&keys).map_err(Stop::from)
    }

    /// Goes through the checks as long as the sender waits. They can be given up at any point,
    /// because nothing goes to the tool before all of them have ended.
    async fn check_in_time(
        &self,
        call: &Call,
        arrived: Arrived<'_>,
        known: &mut Option<Token>,
    ) -> Result<Passed, Stop> {
        let checks = self.check(call, arrived, known);
        let Some(left) = self.time_left(call) else {
            return checks.await;
        };
        timeout(left, checks).await.unwrap_or_else(|late| {
            let problem = self.own.catalogue.problem("unavailable.deadline");
            Err(problem.because(late).into())
        })
    }

    /// Goes through the checks. The token is kept as soon as its signature is valid.
    async fn check(
        &self,
        call: &Call,
        arrived: Arrived<'_>,
        known: &mut Option<Token>,
    ) -> Result<Passed, Stop> {
        let (own, ports) = (&self.own, &self.ports);
        self.is_open(call)?;
        let asked = self.read(arrived, known).await?;

        let read = |keys: &KeySet| own.tokens.read(arrived.headers, keys);
        let token = &*known.insert(self.signed(token::PURPOSE, read).await?);
        token.check(&asked, &own.tool, (own.clock)())?;
        let state = ports.ledger.state(call, &token.claims.id).await?;
        check_state(token, state)?;

        let read = |keys: &KeySet| own.receipts.read(arrived.headers, keys);
        let receipt = self.signed(receipt::PURPOSE, read).await?;
        receipt.check(&asked, token)?;
        receipt.check_contents(&asked, token)?;
        ports.prohibitions.check(call, &asked, token).await?;
        let sender = token.claims.sender();
        let reached = own.allowance.reached(&asked.action, &asked.parameters);
        let counts = ports.recipients.hide(sender, &reached).await?;

        // Everything else that can fail comes before the token is used up and the request counted.
        let connection = ports.way.open().await?;
        let mut uses = token.in_halts();
        uses.push(own.tool.in_halts());
        self.may_go_on(call, &uses, token)?;
        ports.memory.use_once(token, &counts).await?;
        // The database may have let the request wait. Now nothing comes between check and sending.
        self.may_go_on(call, &uses, token)?;
        Ok(Passed {
            connection,
            onward: asked.onward,
        })
    }

    /// Checks what can change while a request waits: that nobody has halted anything the token
    /// names, that the token has not ended, and that the tool has time enough.
    fn may_go_on(&self, call: &Call, uses: &[Use<'_>], token: &Token) -> Result<(), Stop> {
        self.ports.halts.check(call, uses)?;
        token.check_times((self.own.clock)())?;
        if self.time_for_tool(call) < LEAST {
            return Err(self.own.catalogue.problem("unavailable.deadline").into());
        }
        Ok(())
    }

    /// Returns how long the sender waits, if it has said so.
    fn time_left(&self, call: &Call) -> Option<Duration> {
        call.deadline.map(|end| end.since((self.own.clock)()))
    }

    /// Returns how long the tool may take: no longer than its configuration allows, and than the
    /// sender waits.
    fn time_for_tool(&self, call: &Call) -> Duration {
        let (left, most) = (self.time_left(call), self.own.patience);
        left.map_or(most, |left| left.min(most))
    }

    /// Stops a request. The answer goes out only when the evidence chain knows why.
    async fn stop(&self, call: &Call, stop: Stop, token: Option<Claims>) -> Outcome {
        // The entry is needed even when the sender has no time left; writing has its own limit.
        let call = Call {
            deadline: None,
            ..call.clone()
        };
        let claims = token.as_ref();
        let problem = match stop {
            Stop::Blocked(block) => self.blocked(&call, block, claims).await,
            Stop::Missing(problem) => self.missing(&call, problem, claims).await,
        };
        Outcome::Stopped(Failure { problem, token })
    }

    /// Writes down a block and tells others about it. Without the entry the guardian halts instead
    /// (I-03).
    async fn blocked(&self, call: &Call, block: Block, claims: Option<&Claims>) -> Problem {
        let record = Record {
            reason: block.reason.word(),
            check: block.check,
            token: claims.map(|claims| &claims.id),
            rules: &block.rules,
        };
        let written = self.ports.evidence.stopped(call, record).await;
        if let Ok(entry) = &written {
            self.ports.blocks.tell(record, claims, entry).await;
        }
        let code = format!("forbidden.{}", block.reason.word());
        let problem = self.own.catalogue.problem(&code).because(block);
        match written {
            Ok(entry) => problem.with_evidence(entry),
            Err(missing) => {
                without_evidence(call, &problem);
                missing
            }
        }
    }

    /// Writes down that the guardian halts, if K13 is there. A tool that cannot be reached and a
    /// sender without time are no decisions about the request, so they have no entry.
    async fn missing(&self, call: &Call, problem: Problem, claims: Option<&Claims>) -> Problem {
        let reason = match problem.class() {
            Class::Halted => "halted",
            Class::Internal => "internal",
            _ => return problem,
        };
        let record = Record {
            reason,
            check: last_part(problem.code()),
            token: claims.map(|claims| &claims.id),
            rules: &[],
        };
        let written = self.ports.evidence.stopped(call, record).await;
        if let Ok(entry) = written {
            return problem.with_evidence(entry);
        }
        without_evidence(call, &problem);
        problem
    }
}

/// Returns the reason in an error code.
#[must_use]
pub fn last_part(code: &str) -> &str {
    code.rsplit('.').next().unwrap_or(code)
}

/// Keeps in the log what the evidence chain could not take.
fn without_evidence(call: &Call, problem: &Problem) {
    let (run, code, error) = (call.run.as_str(), problem.code(), with_causes(problem));
    error!(run, code, error, "request stopped without evidence");
}

/// Checks that K11 has consumed the token and that K19 has not forgotten anything since.
fn check_state(token: &Token, state: State) -> Result<(), Block> {
    let check = match state {
        State::Open => "not_consumed",
        State::Revoked => "revoked",
        State::Expired => "expired",
        State::Consumed { epoch } if epoch != token.claims.epoch => "epoch",
        State::Consumed { .. } => return Ok(()),
    };
    Err(Block::new(Reason::TokenInvalid, check))
}

#[cfg(test)]
mod tests;
