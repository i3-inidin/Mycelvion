//! What K15 hears from a unit.

use std::sync::Arc;

use tokio::sync::Notify;

use super::watched::{Log, watch_with};
use super::{authority, component, read, server, with_part};
use crate::Base;
use crate::local_installation::Installation;

#[tokio::test]
async fn a_unit_reports_until_its_end() {
    let installation = Installation::of(authority());
    let collector = installation.collect().await.unwrap();
    let broken = Arc::new(Notify::new());
    let told = Arc::clone(&broken);
    let build = async move |base: &mut Base| with_part(base, told, false);
    let unit = component(installation.authority(), build);
    let settings = [
        ("K15_COLLECTOR_ADDRESS", collector.address()),
        ("TELEMETRY_INTERVAL", "1s"),
    ];
    let ended = watch_with(unit, &settings, async |log: &Log| {
        let report = log.report(r#""ready":true"#).await;
        assert!(report.get("notices").is_none(), "{report}");
        let address = log.address("ready").await;
        read(installation.authority(), &address).await;
        let parts = [
            r#""mycelvion.k09.requests.duration""#,
            r#""stringValue":"readNote""#,
            r#""mycelvion.k09.ready""#,
            r#""mycelvion.k09.notices""#,
            r#""mycelvion.k09.certificate.remaining""#,
            r#""mycelvion.k09.process.tasks""#,
            "answering health checks",
            "request answered",
        ];
        assert_eq!(collector.missing("k09", &parts).await, [""; 0]);
        broken.notify_one();
        log.end().await;
    });
    ended.await.unwrap_err();
    let reported = collector.reported("k09");
    assert!(reported.contains("forwarder: lost its queue"), "{reported}");
}

#[tokio::test]
async fn a_unit_without_its_collector_works_and_says_so() {
    let authority = authority();
    let unit = component(&authority, async |base: &mut Base| server(base));
    let settings = [
        ("K15_COLLECTOR_ADDRESS", "https://127.0.0.1:1"),
        ("TELEMETRY_INTERVAL", "1s"),
    ];
    let ended = watch_with(unit, &settings, async |log: &Log| {
        let away = "telemetry: the collector does not answer";
        let report = log.report(away).await;
        assert_eq!(report["ready"], true);
        read(&authority, &log.address("ready").await).await;
    });
    ended.await.unwrap();
}
