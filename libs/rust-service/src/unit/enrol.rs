//! Enrolment of a unit at K22 with the files the installer gave it (K22 LLD 4).

use std::path::Path;
use std::str;

use mycelvion_contract::Cause;
use mycelvion_identity::{BundleKey, Enrolment, Identity, Name, Refusal};
use zeroize::Zeroizing;

use crate::Settings;

/// The file with certificate and key in the unit's own memory file system.
const KEPT: &str = "identity.pem";

/// Gets the first certificate from K22.
pub(super) async fn at_authority(name: Name, settings: &mut Settings) -> Result<Identity, Cause> {
    let address = settings.address("K22_ADDRESS");
    let credential = Zeroizing::new(settings.file("K22_CREDENTIAL_FILE"));
    let bundle_key = settings.file("K22_BUNDLE_KEY_FILE");
    let state = settings.optional("STATE_DIR");
    settings.check()?;
    let credential = str::from_utf8(&credential)
        .map_err(|_| Refusal::Own("the enrolment credential is not a text".to_owned()))?;
    let bundle_key = str::from_utf8(&bundle_key)
        .map_err(|_| Refusal::Bundle("bundle key is not PEM".to_owned()))?;
    let enrolment = Enrolment {
        name,
        address,
        credential: Zeroizing::new(credential.trim().to_owned()),
        bundle_key: BundleKey::from_pem(bundle_key)?,
        state: state.map(|directory| Path::new(&directory).join(KEPT)),
    };
    Ok(Identity::enrol(enrolment).await?)
}
