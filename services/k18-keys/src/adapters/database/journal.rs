//! The journal in the database (K18 LLD 4.6). Every instance writes chains of its own and begins a
//! new one with every connection. Nobody goes on with a chain that somebody else has begun.

use std::sync::Arc;
use std::time::{Duration, Instant};

use mycelvion_callctx::Pending;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_store::{Access, Parameter, Session, Type, answered};
use mycelvion_wire::{Id, Timestamp};
use tokio::sync::{mpsc, oneshot};
use tracing::{info, warn};

use crate::domain::Refusal;
use crate::domain::journal::{Chain, Journal, JournalRef, Record};

/// The records that wait at most. A server works on fewer requests at a time.
const QUEUE: usize = 1024;
/// The records that are written together at most.
const TOGETHER: usize = 256;

/// How long an instance goes on with a chain. An old one has an end, so all of it can go some day.
const LONGEST: Duration = Duration::from_hours(24);

const APPEND: &str = "INSERT INTO journal (instance, sequence, time, entry, hash)
    SELECT $1, * FROM unnest($2, $3, $4, $5)";

/// The entries of this instance. Those of requests that come together are written together.
pub struct Entries {
    orders: mpsc::Sender<Order>,
}

/// A record that has to be written, and who waits for it.
struct Order {
    record: Record,
    answer: oneshot::Sender<Result<JournalRef, Refusal>>,
}

impl Entries {
    /// Returns the journal and the part of the unit that writes it.
    pub fn new(access: Arc<Access>) -> (Self, impl Future<Output = Cause> + Send + 'static) {
        let (orders, waiting) = mpsc::channel(QUEUE);
        let writer = Writer { access, held: None };
        (Self { orders }, writer.run(waiting))
    }
}

impl Journal for Entries {
    fn write(&self, record: Record) -> Pending<'_, Result<JournalRef, Refusal>> {
        Box::pin(async move {
            let (answer, written) = oneshot::channel();
            let ended = || Refusal::Journal("nobody writes it any more".into());
            let sent = self.orders.send(Order { record, answer }).await;
            sent.map_err(|_| ended())?;
            written.await.map_err(|_| ended())?
        })
    }
}

/// Writes the records of all requests, one bundle after the other.
struct Writer {
    access: Arc<Access>,
    held: Option<Held>,
}

/// A chain and the connection that writes it.
struct Held {
    session: Session,
    chain: Chain,
    began: Instant,
}

impl Writer {
    /// Writes until nobody can send a record any more.
    async fn run(mut self, mut waiting: mpsc::Receiver<Order>) -> Cause {
        let mut orders = Vec::new();
        while waiting.recv_many(&mut orders, TOGETHER).await > 0 {
            let parts = orders.drain(..).map(|order| (order.record, order.answer));
            let (records, answers): (Vec<_>, Vec<_>) = parts.unzip();
            let places = self.write(&records).await;
            if let Err(error) = &places {
                let error = with_causes(error);
                warn!(error, count = records.len(), "entries not written");
            }
            for (index, answer) in answers.into_iter().enumerate() {
                // A request that has ended meanwhile needs no answer.
                let _ = answer.send(share(&places, index));
            }
        }
        "nobody writes to the journal any more".into()
    }

    /// Appends records to the chain in one transaction. After a failure nobody knows whether they
    /// are there, so the next ones begin another chain.
    async fn write(&mut self, records: &[Record]) -> Result<Vec<JournalRef>, Refusal> {
        let held = self.hold().await?;
        let mut chain = held.chain.clone();
        let instance = chain.instance().to_owned();
        let (mut sequences, mut times) = (Vec::new(), Vec::new());
        let (mut texts, mut places) = (Vec::new(), Vec::new());
        for record in records {
            let written = chain.append(record, Timestamp::now());
            let written = written.map_err(|error| Refusal::Defect(error.into()))?;
            let sequence = i64::try_from(written.sequence);
            sequences.push(sequence.map_err(|error| Refusal::Defect(error.into()))?);
            times.push(written.time.time());
            texts.push(written.text);
            places.push(JournalRef {
                instance: instance.clone(),
                sequence: written.sequence,
                hash: written.hash,
            });
        }
        let hashes: Vec<&str> = places.iter().map(|place| place.hash.as_str()).collect();
        let rows: [Parameter<'_>; 5] = [
            (&instance, Type::TEXT),
            (&sequences, Type::INT8_ARRAY),
            (&times, Type::TIMESTAMPTZ_ARRAY),
            (&texts, Type::TEXT_ARRAY),
            (&hashes, Type::TEXT_ARRAY),
        ];
        answered(held.session.execute_typed(APPEND, &rows)).await?;
        self.held = Some(Held { chain, ..held });
        Ok(places)
    }

    /// Returns the chain that this instance writes, or begins one. The name is new every time, so a
    /// database that was put back never goes on with a chain that K13 knows further.
    async fn hold(&mut self) -> Result<Held, Refusal> {
        let session = match self.held.take() {
            Some(held) if !held.session.is_usable() => self.access.open().await?,
            Some(held) if held.began.elapsed() < LONGEST => return Ok(held),
            Some(held) => held.session,
            None => self.access.open().await?,
        };
        let instance = format!("k18-{}", Id::generate());
        info!(instance, "begins a chain of entries");
        Ok(Held {
            session,
            chain: Chain::after(&instance, None),
            began: Instant::now(),
        })
    }
}

/// Returns the part of an outcome that belongs to one record. A failure is the same for all.
fn share(places: &Result<Vec<JournalRef>, Refusal>, index: usize) -> Result<JournalRef, Refusal> {
    match places {
        Ok(places) => {
            let place = places.get(index).cloned();
            place.ok_or_else(|| Refusal::Defect("fewer entries than records".into()))
        }
        Err(refusal @ Refusal::Defect(_)) => Err(Refusal::Defect(with_causes(refusal).into())),
        Err(refusal) => Err(Refusal::Journal(with_causes(refusal).into())),
    }
}
