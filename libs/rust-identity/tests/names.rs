//! Which texts are component names.

use mycelvion_identity::{Name, Refusal};

#[test]
fn only_registered_components_have_names() {
    for (text, is_valid) in [
        ("spiffe://acme/k13", true),
        ("spiffe://acme.example/k09-graph-1", true),
        ("spiffe://acme/k00", false),
        ("spiffe://acme/k23", false),
        ("spiffe://acme/k+1", false),
        ("spiffe://acme/k13-", false),
        ("spiffe://acme/k13/extra", false),
        ("spiffe://acme/K13", false),
        ("spiffe://-acme/k13", false),
        ("https://acme/k13", false),
        ("spiffe://user@acme/k13", false),
        ("spiffe://acme/k13?x=1", false),
        ("spiffe:///k13", false),
        ("spiffe://acme", false),
        ("", false),
    ] {
        match Name::parse(text) {
            Ok(name) => assert!(is_valid && name.to_string() == text, "{text} is accepted"),
            Err(refusal) => {
                assert!(!is_valid, "{text}: {refusal}");
                assert!(matches!(refusal, Refusal::Name(_)));
            }
        }
    }
}
