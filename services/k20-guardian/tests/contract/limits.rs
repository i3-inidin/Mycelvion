//! How many mails of one agent the running unit lets through to the same recipient.

use mycelvion_callctx::Call;
use mycelvion_wire::{Hash, Id, canonical};
use serde_json::{Value, json};

use super::proxy::{Order, entry, forwarded, pay, request, stopped};
use super::running::{Around, Told, Unit};

/// Sends a mail to somebody as the adapter of K11.
async fn mail(around: &Around, unit: &Unit, to: &[&str]) -> Told {
    let parameters = json!({"from": "mail:support", "to": to, "subject": "Status",
        "body": "All is well."});
    let hash = |value: &Value| Hash::sha256(&canonical(value).unwrap()).to_string();
    let token = Id::generate();
    let order = Order {
        token: token.as_str(),
        action: "mail.send",
        target: "mail:support",
        path: "/mailboxes/support/messages",
        body: &parameters.to_string(),
        params: &hash(&parameters),
        content: &hash(&json!({"params": parameters, "bodies": []})),
    };
    let call = Call::start("system.tool-call");
    unit.sender.send(request(around, &call, &order)).await
}

#[tokio::test]
async fn the_third_mail_to_the_same_recipient_in_a_day_is_blocked() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        // Two people of one organisation outside, and two colleagues.
        forwarded(&mail(&around, &unit, &["carl@example.com", "ada@example.org"]).await);
        forwarded(&mail(&around, &unit, &["dora@example.com", "bob@example.org"]).await);
        assert_eq!(around.tool.arrived().len(), 2);

        let told = mail(&around, &unit, &["erik@example.com", "eva@example.org"]).await;
        let body = stopped(told, "k20.forbidden.limit");
        let entry = entry(&around);
        assert_eq!(entry["reason"], "limit");
        assert_eq!(entry["check"], "external_domain");
        assert_eq!(entry["jti"], body["token"]);
        assert_eq!(around.tool.arrived(), [""; 0]);

        // Colleagues count by address, and an action without recipients not at all.
        forwarded(&mail(&around, &unit, &["ada@example.org", "eva@example.org"]).await);
        let told = mail(&around, &unit, &["ada@example.org"]).await;
        stopped(told, "k20.forbidden.limit");
        forwarded(&mail(&around, &unit, &["eva@example.org"]).await);
        forwarded(&pay(&around, &unit).await);
        assert_eq!(around.tool.arrived().len(), 3);
        let entries = around.kernel.chain.entries("h.guardian");
        assert_eq!(entries[1].fields["check"], "internal_address");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn without_the_key_no_mail_goes_on() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        // From here on the unit has the keys with which it checks signatures.
        forwarded(&pay(&around, &unit).await);
        assert_eq!(around.tool.arrived().len(), 1);
        around.keys.fail(Some("halted.halt"));
        let told = mail(&around, &unit, &["carl@example.com"]).await;
        stopped(told, "k20.halted.keys");
        let entry = entry(&around);
        assert_eq!([&entry["reason"], &entry["check"]], ["halted", "keys"]);
        assert_eq!(around.tool.arrived(), [""; 0]);
        // The other keys are still there: the payment gets as far as its used token.
        let again = pay(&around, &unit).await;
        stopped(again, "k20.forbidden.token_invalid");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn the_database_shows_neither_agent_nor_recipient() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        forwarded(&mail(&around, &unit, &["carl@example.com", "robert@example.org"]).await);
    });
    ended.await.unwrap();
    let session = around.database.open().await.unwrap();
    let all = "SELECT concat(sends, encode(hidden, 'escape')) FROM sends";
    let rows = session.query_typed(all, &[]).await.unwrap();
    assert_eq!(rows.len(), 2);
    for row in &rows {
        let row: String = row.get(0);
        // None of them can come up by chance in hexadecimal digits.
        for name in ["example", "carl", "robert", "a-01h2"] {
            assert!(!row.contains(name), "{row}");
        }
    }
}
