//! TLS between components in different languages: which stacks understand each other, and what each
//! of them refuses. Every test runs with the settings of a component on both sides, and a refusal
//! has one reason only, because everything else is as in the test where the connection works.

use std::net::{TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::thread;

use mycelvion_pqc_compat::certificates::{Authority, CLIENT, Holder, SERVER};
use mycelvion_pqc_compat::connection::{Report, dial, serve};
use mycelvion_pqc_compat::settings::{Failure, classical, client, post_quantum, server};
use mycelvion_pqc_compat::stack::{Stack, directory};
use rcgen::{PKCS_ECDSA_P256_SHA256, PKCS_ML_DSA_65, SignatureAlgorithm};
use rustls::crypto::aws_lc_rs::kx_group;
use rustls::{ClientConfig, NamedGroup, ProtocolVersion, ServerConfig};
use serde_json::{Value, json};

/// Where the Go program and the files for the programs lie.
const BASE: &str = env!("CARGO_TARGET_TMPDIR");

/// An authority with the certificates of one server and one client.
struct Certificates {
    authority: Authority,
    server: Holder,
    client: Holder,
}

impl Certificates {
    /// Issues new ones, all with keys of one algorithm.
    fn new(algorithm: &'static SignatureAlgorithm) -> Self {
        let authority = Authority::new(algorithm).unwrap();
        let (server, client) = (authority.issue(SERVER), authority.issue(CLIENT));
        Self {
            authority,
            server: server.unwrap(),
            client: client.unwrap(),
        }
    }

    /// Writes them for a program that trusts `authority`.
    fn write(&self, name: &str, authority: &Authority) -> PathBuf {
        let files = directory(BASE, name).unwrap();
        authority.write(&files, "server", &self.server).unwrap();
        authority.write(&files, "client", &self.client).unwrap();
        files
    }
}

/// Lets a program call a server in this process and returns what each side saw.
fn called_by(
    stack: Stack,
    files: &Path,
    config: Arc<ServerConfig>,
) -> (Result<Report, Failure>, Result<String, Failure>) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let accepted = thread::spawn(move || serve(&listener, config));
    let arguments = ["dial", files.to_str().unwrap(), &address.to_string()];
    let printed = stack.run(BASE, &arguments);
    // A program that ended before it called would leave the server waiting.
    drop(TcpStream::connect(address));
    (accepted.join().unwrap(), printed)
}

/// Calls a server of another stack and returns what each side saw.
fn calls(
    stack: Stack,
    files: &Path,
    config: Arc<ClientConfig>,
) -> (Result<Report, Failure>, Result<String, Failure>) {
    let serving = stack.serve(BASE, files).unwrap();
    let called = dial(serving.address, config);
    (called, serving.report())
}

/// Checks what this process saw of a connection. OpenSSL sends the certificate of the authority
/// after its own.
fn assert_post_quantum(report: &Report, peer: &Holder) {
    assert_eq!(report.version, Some(ProtocolVersion::TLSv1_3));
    assert_eq!(report.group, Some(NamedGroup::X25519MLKEM768));
    assert_eq!(report.peer.first(), peer.chain().first());
}

/// Checks what a program saw of its connection with `peer`.
fn assert_saw(stack: Stack, printed: &str, peer: &str) {
    let version = match stack {
        Stack::Go => "TLS 1.3",
        Stack::Node => "TLSv1.3",
    };
    // Node.js does not tell a server which group a connection uses. Its client has to know.
    let unknown = stack == Stack::Node && peer == CLIENT;
    let group = (!unknown).then_some("X25519MLKEM768");
    let expected =
        json!({ "version": version, "group": group, "peer": peer, "signature": "ML-DSA-65" });
    let report: Value = serde_json::from_str(printed).unwrap();
    assert_eq!(report, expected, "{stack:?}");
}

/// Checks that both sides gave up, the program because of TLS and nothing else.
fn assert_refused(
    stack: Stack,
    (own, printed): (Result<Report, Failure>, Result<String, Failure>),
    what: &str,
) {
    assert!(own.is_err(), "{stack:?} accepted {what}");
    let words = printed.expect_err(what).to_string();
    let mark = match stack {
        Stack::Go => "tls: ",
        Stack::Node => "SSL",
    };
    assert!(words.contains(mark), "{stack:?}, {what}: {words}");
}

#[test]
fn every_stack_connects_with_rust_in_both_roles() {
    let given = Certificates::new(&PKCS_ML_DSA_65);
    for stack in [Stack::Go, Stack::Node] {
        let files = given.write(&format!("{stack:?}-connects"), &given.authority);
        let config = server(post_quantum(), &given.authority, &given.server).unwrap();
        let (served, printed) = called_by(stack, &files, config);
        assert_saw(stack, &printed.unwrap(), SERVER);
        assert_post_quantum(&served.unwrap(), &given.client);
        let config = client(post_quantum(), &given.authority, Some(&given.client)).unwrap();
        let (called, printed) = calls(stack, &files, config);
        assert_saw(stack, &printed.unwrap(), CLIENT);
        assert_post_quantum(&called.unwrap(), &given.server);
    }
}

#[test]
fn go_and_node_connect_in_both_roles() {
    let given = Certificates::new(&PKCS_ML_DSA_65);
    let files = given.write("go-and-node", &given.authority);
    for (serving, calling) in [(Stack::Go, Stack::Node), (Stack::Node, Stack::Go)] {
        let started = serving.serve(BASE, &files).unwrap();
        let address = started.address.to_string();
        let printed = calling.run(BASE, &["dial", files.to_str().unwrap(), &address]);
        assert_saw(calling, &printed.unwrap(), SERVER);
        assert_saw(serving, &started.report().unwrap(), CLIENT);
    }
}

#[test]
fn every_stack_refuses_classical_key_exchange() {
    let given = Certificates::new(&PKCS_ML_DSA_65);
    for stack in [Stack::Go, Stack::Node] {
        let files = given.write(&format!("{stack:?}-exchange"), &given.authority);
        for group in [kx_group::X25519, kx_group::SECP256R1] {
            let config = server(classical(group), &given.authority, &given.server).unwrap();
            let connected = called_by(stack, &files, config);
            assert_refused(stack, connected, "a classical server");
            let config = client(classical(group), &given.authority, Some(&given.client)).unwrap();
            let connected = calls(stack, &files, config);
            assert_refused(stack, connected, "a classical client");
        }
    }
}

#[test]
fn every_stack_refuses_classical_certificates_even_from_a_trusted_authority() {
    let given = Certificates::new(&PKCS_ML_DSA_65);
    let old = Certificates::new(&PKCS_ECDSA_P256_SHA256);
    let provider = || classical(kx_group::X25519MLKEM768);
    for stack in [Stack::Go, Stack::Node] {
        // The program has a certificate as it must be, and trusts the authority of the other side.
        let files = given.write(&format!("{stack:?}-certificates"), &old.authority);
        let config = server(provider(), &given.authority, &old.server).unwrap();
        let connected = called_by(stack, &files, config);
        assert_refused(stack, connected, "a server with an ECDSA certificate");
        let config = client(provider(), &given.authority, Some(&old.client)).unwrap();
        let connected = calls(stack, &files, config);
        assert_refused(stack, connected, "a client with an ECDSA certificate");
    }
}

#[test]
fn every_stack_refuses_a_client_without_a_certificate() {
    let given = Certificates::new(&PKCS_ML_DSA_65);
    for stack in [Stack::Go, Stack::Node] {
        let files = given.write(&format!("{stack:?}-anonymous"), &given.authority);
        let config = client(post_quantum(), &given.authority, None).unwrap();
        let connected = calls(stack, &files, config);
        assert_refused(stack, connected, "a client without a certificate");
    }
}
