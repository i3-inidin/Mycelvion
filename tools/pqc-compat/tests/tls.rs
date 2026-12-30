//! TLS between components: which stacks understand each other, and what each of them refuses.

use std::net::TcpListener;
use std::sync::Arc;
use std::thread;

use mycelvion_pqc_compat::certificates::{Authority, CLIENT, SERVER};
use mycelvion_pqc_compat::connection::{Report, dial, serve};
use mycelvion_pqc_compat::go_side::{Server, directory, run};
use mycelvion_pqc_compat::settings::{Failure, classical, client, post_quantum, server};
use rcgen::{PKCS_ECDSA_P256_SHA256, PKCS_ML_DSA_65};
use rustls::crypto::aws_lc_rs::kx_group;
use rustls::{ClientConfig, NamedGroup, ProtocolVersion, ServerConfig};
use serde_json::{Value, json};

/// Where the Go program and the files for it lie.
const BASE: &str = env!("CARGO_TARGET_TMPDIR");

/// Connects both sides within this process and returns what each saw.
fn connect(
    serving: Arc<ServerConfig>,
    calling: Arc<ClientConfig>,
) -> (Result<Report, Failure>, Result<Report, Failure>) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let accepted = thread::spawn(move || serve(&listener, serving));
    let called = dial(address, calling);
    (accepted.join().unwrap(), called)
}

/// What every connection between components must use.
fn assert_post_quantum(report: &Report) {
    assert_eq!(report.version, Some(ProtocolVersion::TLSv1_3));
    assert_eq!(report.group, Some(NamedGroup::X25519MLKEM768));
}

/// What the Go side must report about the same connection.
fn assert_go_report(text: &str, peer: &str) {
    let report: Value = serde_json::from_str(text).unwrap();
    let expected = json!({
        "version": "TLS 1.3", "group": "X25519MLKEM768", "peer": peer, "signature": "ML-DSA-65",
    });
    assert_eq!(report, expected);
}

#[test]
fn rust_connects_with_rust() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    let (served, called) = connect(
        server(post_quantum(), &authority, &own).unwrap(),
        client(post_quantum(), &authority, Some(&other)).unwrap(),
    );
    let (served, called) = (served.unwrap(), called.unwrap());
    assert_post_quantum(&served);
    assert_post_quantum(&called);
    assert_eq!(served.peer, other.chain());
    assert_eq!(called.peer, own.chain());
}

#[test]
fn rust_server_accepts_a_go_client() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    let files = directory(BASE, "go-client").unwrap();
    authority.write(&files, "client", &other).unwrap();
    let config = server(post_quantum(), &authority, &own).unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap().to_string();
    let accepted = thread::spawn(move || serve(&listener, config));
    let printed = run(BASE, &["dial", files.to_str().unwrap(), &address]).unwrap();
    let served = accepted.join().unwrap().unwrap();
    assert_post_quantum(&served);
    assert_eq!(served.peer, other.chain());
    assert_go_report(&printed, SERVER);
}

#[test]
fn go_server_accepts_a_rust_client() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    let files = directory(BASE, "go-server").unwrap();
    authority.write(&files, "server", &own).unwrap();
    let config = client(post_quantum(), &authority, Some(&other)).unwrap();
    let go = Server::start(BASE, &files).unwrap();
    let called = dial(go.address, config).unwrap();
    assert_post_quantum(&called);
    assert_eq!(called.peer, own.chain());
    assert_go_report(&go.report().unwrap(), CLIENT);
}

#[test]
fn classical_key_exchange_is_refused_by_both_sides() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    for group in [kx_group::X25519, kx_group::SECP256R1] {
        let (served, called) = connect(
            server(post_quantum(), &authority, &own).unwrap(),
            client(classical(group), &authority, Some(&other)).unwrap(),
        );
        assert!(
            served.is_err() && called.is_err(),
            "a classical client connected"
        );
        let (served, called) = connect(
            server(classical(group), &authority, &own).unwrap(),
            client(post_quantum(), &authority, Some(&other)).unwrap(),
        );
        assert!(
            served.is_err() && called.is_err(),
            "a classical server was accepted"
        );
    }
}

#[test]
fn go_refuses_a_classical_rust_client() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    let files = directory(BASE, "go-refuses").unwrap();
    authority.write(&files, "server", &own).unwrap();
    let config = client(classical(kx_group::X25519), &authority, Some(&other)).unwrap();
    let go = Server::start(BASE, &files).unwrap();
    assert!(dial(go.address, config).is_err());
    assert!(go.report().is_err());
}

#[test]
fn classical_certificates_are_refused_even_from_a_trusted_authority() {
    let authority = Authority::new(&PKCS_ECDSA_P256_SHA256).unwrap();
    let (own, other) = (
        authority.issue(SERVER).unwrap(),
        authority.issue(CLIENT).unwrap(),
    );
    let (served, called) = connect(
        server(classical(kx_group::X25519MLKEM768), &authority, &own).unwrap(),
        client(post_quantum(), &authority, Some(&other)).unwrap(),
    );
    assert!(
        served.is_err() && called.is_err(),
        "a server with an ECDSA certificate was accepted"
    );
    let trusted = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let own = trusted.issue(SERVER).unwrap();
    let (served, _) = connect(
        server(post_quantum(), &authority, &own).unwrap(),
        client(classical(kx_group::X25519MLKEM768), &trusted, Some(&other)).unwrap(),
    );
    assert!(
        served.is_err(),
        "a client with an ECDSA certificate was accepted"
    );
}

#[test]
fn unknown_or_missing_certificates_are_refused() {
    let authority = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let stranger = Authority::new(&PKCS_ML_DSA_65).unwrap();
    let own = authority.issue(SERVER).unwrap();
    let config = server(post_quantum(), &authority, &own).unwrap();
    let foreign = stranger.issue(CLIENT).unwrap();
    for certificate in [None, Some(&foreign)] {
        let calling = client(post_quantum(), &authority, certificate).unwrap();
        let (served, _) = connect(Arc::clone(&config), calling);
        assert!(
            served.is_err(),
            "a client without a certificate of the authority connected"
        );
    }
    let other = authority.issue(CLIENT).unwrap();
    let (_, called) = connect(
        config,
        client(post_quantum(), &stranger, Some(&other)).unwrap(),
    );
    assert!(
        called.is_err(),
        "a server of another authority was accepted"
    );
}
