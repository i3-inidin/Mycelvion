//! Only the newest list that an authority of the bundle signed is used.

use super::Lists;
use crate::anchors::Moment;
use crate::certificate::ListAddress;
use crate::local_ca::LocalAuthority;
use crate::{Refusal, Source as _};

#[tokio::test]
async fn foreign_and_older_lists_are_refused() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let stranger = LocalAuthority::new("test", "https://k22.test").unwrap();
    let bundle = authority
        .bundle()
        .await
        .unwrap()
        .verify("test", &authority.bundle_key().unwrap())
        .unwrap();
    let address = ListAddress {
        authority: "development".to_owned(),
        partition: 0,
    };
    let older = authority.revocation_list("development", 0).await.unwrap();
    let newer = authority.revocation_list("development", 0).await.unwrap();
    let foreign = stranger.revocation_list("development", 0).await.unwrap();
    let lists = Lists::default();
    let replace = |der: &[u8]| lists.replace(&address, der, &bundle, Moment::now());

    let earlier = Moment::now();
    assert_eq!(replace(&newer), Ok(()));
    let overtaken = lists.replace(&address, &older, &bundle, earlier);
    assert_eq!(overtaken, Ok(()), "both were loaded at the same time");
    assert_eq!(replace(&newer), Ok(()), "the same list again");
    for (name, der, reason) in [
        ("older", older.as_slice(), "went back"),
        (
            "foreign",
            &foreign,
            "is not signed by an authority of the bundle",
        ),
        ("cut", &newer[..newer.len() - 1], "cannot be read"),
        ("empty", &[], "cannot be read"),
    ] {
        let reason = format!("development/0 {reason}");
        assert_eq!(replace(der), Err(Refusal::NoFreshList(reason)), "{name}");
    }
}
