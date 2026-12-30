//! Only the exact, newest bundle that was signed with the installed key is used.

use std::sync::Arc;

use base64::prelude::{BASE64_STANDARD, Engine as _};

use super::SignedBundle;
use crate::local_ca::LocalAuthority;
use crate::{Refusal, Source as _};

const INSTALLATION: &str = "acme";

fn authority() -> Arc<LocalAuthority> {
    LocalAuthority::new(INSTALLATION, "https://k22.test").unwrap()
}

#[tokio::test]
async fn a_bundle_with_the_installed_key_is_accepted() {
    let authority = authority();
    let signed = authority.bundle().await.unwrap();
    let bundle = signed
        .verify(INSTALLATION, &authority.bundle_key().unwrap())
        .unwrap();
    assert_eq!(bundle.anchors.len(), 1);
    assert!(bundle.intermediates.is_empty());
    assert_eq!(bundle.version, 1);
}

#[tokio::test]
async fn changed_bundles_are_refused() {
    let (authority, other) = (authority(), authority());
    let signed = authority.bundle().await.unwrap();
    let foreign = other.bundle().await.unwrap();
    let key = authority.bundle_key().unwrap();
    let mut longer = BASE64_STANDARD.decode(&signed.signature).unwrap();
    longer.push(0);
    let changed = |change: &dyn Fn(&mut SignedBundle)| {
        let mut copy = signed.clone();
        change(&mut copy);
        copy
    };
    for (name, bundle) in [
        (
            "certificates of another authority",
            changed(&|copy| copy.bundle.clone_from(&foreign.bundle)),
        ),
        (
            "manifest of another authority",
            changed(&|copy| copy.manifest.clone_from(&foreign.manifest)),
        ),
        (
            "signature of another authority",
            changed(&|copy| copy.signature.clone_from(&foreign.signature)),
        ),
        (
            "changed manifest",
            changed(&|copy| {
                copy.manifest = copy.manifest.replace("\"version\":1", "\"version\":9");
            }),
        ),
        (
            "additional certificate",
            changed(&|copy| copy.bundle.push_str(&foreign.bundle)),
        ),
        (
            "bytes after the envelope",
            changed(&|copy| copy.signature = BASE64_STANDARD.encode(&longer)),
        ),
        ("no signature", changed(&|copy| copy.signature.clear())),
        ("a bundle of another authority", foreign.clone()),
    ] {
        let outcome = bundle.verify(INSTALLATION, &key);
        assert!(matches!(outcome, Err(Refusal::Bundle(_))), "{name}");
    }
    let outcome = signed.verify("other", &key);
    assert!(matches!(outcome, Err(Refusal::Bundle(_))));
}

#[tokio::test]
async fn an_older_bundle_does_not_come_back() {
    let authority = authority();
    let old = authority.bundle().await.unwrap();
    let component = authority.identity("k13").await.unwrap();
    authority.withdraw_root();
    component.trust().refresh_bundle().await.unwrap();
    let outcome = component.trust().anchors().replace(&old);
    assert_eq!(
        outcome,
        Err(Refusal::Bundle("version 1 after version 2".to_owned()))
    );
}
