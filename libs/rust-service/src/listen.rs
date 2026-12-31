//! The TLS listener of a component with its limits and an orderly end.

use std::convert::Infallible;
use std::pin::pin;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use bytes::Bytes;
use http::{Request, Response};
use http_body_util::Full;
use hyper::body::Incoming;
use hyper::service::service_fn;
use hyper_util::rt::{TokioExecutor, TokioIo, TokioTimer};
use hyper_util::server::conn::auto::Builder;
use mycelvion_callctx::Pending;
use mycelvion_identity::{Acceptor, Identity, Refusal};
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::Semaphore;
use tokio::time::{Instant, sleep, sleep_until, timeout};
use tokio_util::sync::CancellationToken;
use tokio_util::task::TaskTracker;
use tracing::warn;

/// The time limits of connections: for the headers of a request, for a connection without a
/// request, and for everything that runs when the unit ends.
const HEADERS: Duration = Duration::from_secs(5);
const IDLE: Duration = Duration::from_secs(90);
const END: Duration = Duration::from_secs(20);

/// The total size of request headers every component accepts (interface catalogue 3).
const MAX_HEADERS: u32 = 64 << 10;

/// The open connections; one more waits until another has ended.
const MAX_CONNECTIONS: usize = 1024;

/// The pause after a connection that the system could not hand over, e.g. for want of memory.
const PAUSE: Duration = Duration::from_millis(100);

/// Whoever answers the requests of a listener: the contracts of a unit, or a proxy that passes them
/// on.
pub trait Host: Send + Sync {
    /// Answers a request. The caller is the name in the certificate of the peer. When the peer
    /// leaves, the answer is dropped, so work that must not stop between two steps goes on beside
    /// it.
    fn respond(
        self: Arc<Self>,
        caller: Option<Arc<str>>,
        request: Request<Incoming>,
    ) -> Pending<'static, Response<Full<Bytes>>>;

    /// Waits until all work has ended, also that whose callers have left. No request comes after
    /// it.
    fn finish(&self) -> Pending<'_, ()>;

    /// Reports whether there is something for callers without a certificate. It is asked anew for
    /// every connection.
    fn allows_anonymous(&self) -> bool {
        false
    }
}

/// How the connections of a listener are secured.
pub struct Acceptors {
    /// Refuses everybody who has no certificate.
    strict: Acceptor,
    /// Checks a certificate just as strictly, but needs none.
    open: Acceptor,
}

impl Acceptors {
    /// Returns those of the component with an identity.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Own`] when the TLS stack does not take the settings.
    pub fn of(identity: &Identity) -> Result<Self, Refusal> {
        Ok(Self {
            strict: identity.acceptor(true)?,
            open: identity.acceptor(false)?,
        })
    }
}

/// Some requests had not ended when the time for the end of the unit was up.
#[derive(Debug, thiserror::Error)]
#[error("requests did not end within {} seconds", END.as_secs())]
pub struct Unfinished;

/// Serves connections until the token is cancelled. Then no new request begins, and running ones
/// get time to end.
///
/// # Errors
///
/// Returns [`Unfinished`] when the time at the end was not enough.
pub async fn listen(
    listener: TcpListener,
    acceptors: Acceptors,
    host: Arc<dyn Host>,
    stop: CancellationToken,
) -> Result<(), Unfinished> {
    let mut web = Builder::new(TokioExecutor::new());
    web.http1()
        .timer(TokioTimer::new())
        .header_read_timeout(HEADERS)
        .max_buf_size(MAX_HEADERS as usize);
    web.http2()
        .timer(TokioTimer::new())
        .max_header_list_size(MAX_HEADERS);
    let door = Arc::new(Door {
        acceptors,
        host,
        web,
        stop: stop.clone(),
    });
    let places = Arc::new(Semaphore::new(MAX_CONNECTIONS));
    let connections = TaskTracker::new();
    loop {
        let next = async {
            let place = Arc::clone(&places).acquire_owned().await;
            (place, listener.accept().await)
        };
        let (place, accepted) = tokio::select! {
            next = next => next,
            () = stop.cancelled() => break,
        };
        match accepted {
            Ok((stream, _)) => {
                // Without it small answers wait for more to send; failing to set it breaks nothing.
                let _ = stream.set_nodelay(true);
                let door = Arc::clone(&door);
                connections.spawn(async move {
                    let _place = place;
                    door.serve(stream).await;
                });
            }
            Err(error) => {
                warn!(error = error.to_string(), "connection not accepted");
                sleep(PAUSE).await;
            }
        }
    }
    drop(listener);
    connections.close();
    let ended = async {
        connections.wait().await;
        door.host.finish().await;
    };
    timeout(END, ended).await.map_err(|_| Unfinished)
}

/// What all connections of a listener share.
struct Door {
    acceptors: Acceptors,
    host: Arc<dyn Host>,
    web: Builder<TokioExecutor>,
    stop: CancellationToken,
}

impl Door {
    /// Secures a connection and serves it. If the unit ends first, the connection ends, too.
    async fn serve(&self, stream: TcpStream) {
        let peer = stream.peer_addr().map(|address| address.to_string());
        let acceptor = if self.host.allows_anonymous() {
            &self.acceptors.open
        } else {
            &self.acceptors.strict
        };
        let accepted = acceptor.accept(stream);
        match self.stop.run_until_cancelled(accepted).await {
            Some(Ok((stream, name))) => {
                let caller = name.map(|name| name.component().into());
                self.converse(stream, caller).await;
            }
            Some(Err(refusal)) => {
                let (address, error) = (peer.unwrap_or_default(), refusal.to_string());
                warn!(address, error, "connection refused");
            }
            None => {}
        }
    }

    /// Serves a connection until its peer leaves, it is idle for too long, or the unit ends.
    async fn converse<S>(&self, stream: S, caller: Option<Arc<str>>)
    where
        S: AsyncRead + AsyncWrite + Send + Unpin + 'static,
    {
        let activity = Arc::new(Activity::default());
        let service = service_fn(|request: Request<Incoming>| {
            let busy = Busy::new(&activity);
            let answer = Arc::clone(&self.host).respond(caller.clone(), request);
            async move {
                let answer = answer.await;
                drop(busy);
                Ok::<_, Infallible>(answer)
            }
        });
        let connection = self.web.serve_connection(TokioIo::new(stream), service);
        let mut connection = pin!(connection);
        // How a connection ended does not matter: every request has its own line in the log.
        tokio::select! {
            _ = connection.as_mut() => return,
            () = self.stop.cancelled() => {}
            () = activity.end() => {}
        }
        connection.as_mut().graceful_shutdown();
        let _ = timeout(END, connection).await;
    }
}

/// Knows since when a connection has had no request.
struct Activity(Mutex<State>);

/// The requests of a connection that are not answered yet, and the last change of their number.
struct State {
    open: usize,
    since: Instant,
}

impl Default for Activity {
    fn default() -> Self {
        Self(Mutex::new(State {
            open: 0,
            since: Instant::now(),
        }))
    }
}

impl Activity {
    fn state(&self) -> MutexGuard<'_, State> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Waits until the connection has had no request for as long as it may.
    async fn end(&self) {
        loop {
            let end = self.since() + IDLE;
            if end <= Instant::now() {
                return;
            }
            sleep_until(end).await;
        }
    }

    /// Returns the time since when there has been no request; that is now while there is one.
    fn since(&self) -> Instant {
        let state = self.state();
        if state.open == 0 {
            state.since
        } else {
            Instant::now()
        }
    }
}

/// Counts a request for as long as it is not answered, also when its future is dropped.
struct Busy(Arc<Activity>);

impl Busy {
    fn new(activity: &Arc<Activity>) -> Self {
        activity.state().open += 1;
        Self(Arc::clone(activity))
    }
}

impl Drop for Busy {
    fn drop(&mut self) {
        let mut state = self.0.state();
        state.open -= 1;
        state.since = Instant::now();
    }
}
