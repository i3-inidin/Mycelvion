//! The prohibitions of K11 in the running unit: which payments they stop, and that nothing goes on
//! without them.

use k20_guardian::domain::rulebook::PURPOSE;
use mycelvion_jose_pq::Algorithm;
use mycelvion_trust::local_kernel::LocalKeys;
use serde_json::json;

use super::neighbours::prohibition;
use super::proxy::{TOKEN, entry, forwarded, pay, pay_until, stopped};
use super::running::{Around, Told, Unit};

#[tokio::test]
async fn a_payment_that_a_prohibition_speaks_about_is_blocked() {
    let around = Around::start().await;
    let keys = &around.keys.keys;
    around.rulebook.says(Ok(json!([
        prohibition(keys, "baseline.other", "deny if input.mode != \"write\""),
        prohibition(
            keys,
            "baseline.large",
            "deny if input.parameters.amount_cents > 100000"
        ),
        prohibition(
            keys,
            "baseline.outside",
            "deny if input.target != \"erp:company-02\""
        ),
    ])));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        let told = pay(&around, &unit).await;
        let body = stopped(told, "k20.forbidden.prohibited_content");
        assert_eq!(body["token"], TOKEN);
        let expected = json!({
            "guardian": "k20", "protocol": "rest", "source": "k11", "result": "block",
            "reason": "prohibited_content", "check": "rules", "jti": TOKEN,
            "rules": ["baseline.large@1", "baseline.outside@1"],
        });
        assert_eq!(entry(&around), expected);
        let counted = [
            r#""mycelvion.k20.refusals""#,
            r#"{"key":"agent","value":{"stringValue":"a-01h2xcejqtf2nbrexx3vqjhp41"}}"#,
            r#"{"key":"tool","value":{"stringValue":"erp-payments"}}"#,
            r#"{"key":"action_type","value":{"stringValue":"payment.create"}}"#,
        ];
        let missing = around.collector.missing("k20", &counted).await;
        assert_eq!(missing, [""; 0]);
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn nothing_goes_on_without_rules_that_count() {
    let foreign = LocalKeys::default();
    foreign.renew(PURPOSE, Some(Algorithm::EdDsa)).unwrap();
    for says in [
        Err("unavailable.not_built"),
        Err("halted.evidence"),
        Ok(json!([])),
        Ok(json!([prohibition(
            &foreign,
            "baseline.silent",
            "deny := false"
        )])),
    ] {
        let around = Around::start().await;
        around.rulebook.says(says.clone());
        let ended = around.watch(&around.configuration, async |unit: Unit| {
            unit.is_ready().await;
            let body = stopped(pay(&around, &unit).await, "k20.halted.rules");
            assert_eq!(body["token"], TOKEN, "{says:?}");
            let entry = entry(&around);
            assert_eq!([&entry["reason"], &entry["check"]], ["halted", "rules"]);
        });
        ended.await.unwrap();
    }
}

#[tokio::test]
async fn a_rule_without_an_answer_halts_the_payment() {
    let around = Around::start().await;
    let failing = "deny if to_number(input.action) > 1";
    let failing = prohibition(&around.keys.keys, "baseline.failing", failing);
    around.rulebook.says(Ok(json!([failing])));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        stopped(pay(&around, &unit).await, "k20.halted.rules");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn the_guardian_asks_until_k11_has_its_rules() {
    let around = Around::start().await;
    around.rulebook.says(Err("halted.evidence"));
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        stopped(pay(&around, &unit).await, "k20.halted.rules");
        let silent = prohibition(&around.keys.keys, "baseline.silent", "deny := false");
        around.rulebook.says(Ok(json!([silent])));
        let goes_on = |told: &Told| told.body["code"] != "k20.halted.rules";
        forwarded(&pay_until(&around, &unit, goes_on).await);
    });
    ended.await.unwrap();
}
