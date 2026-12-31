//! The settings of the unit besides those that every unit has.

use std::path::{Path, PathBuf};
use std::time::Duration;

use mycelvion_service::Settings;

use crate::adapters::database::SignIn;
use crate::adapters::openbao::{Place, WORKLOAD};

/// The file of the key store for development in the directory that a unit has for its state.
const KEYS: &str = "keys.json";

/// The only profile in which the key store for development may be used (K18 LLD 4.4).
const DEVELOPMENT: &str = "development";

/// The key store for development in the setting.
const TEST: &str = "test";
/// `OpenBao` in the setting.
const OPENBAO: &str = "openbao";

/// The path of the Transit engine, unless the operator says something else.
const MOUNT: &str = "transit";

/// How long backups are kept, unless the operator says something else (K18 LLD 6.2).
const RETENTION: Duration = Duration::from_hours(30 * 24);
/// The limits for what the operator says: an hour and ten years.
const RETENTIONS: [Duration; 2] = [Duration::from_hours(1), Duration::from_hours(3650 * 24)];

/// Where the keys are.
pub enum Store {
    /// In a file, for development.
    Test(PathBuf),
    /// In `OpenBao`.
    OpenBao(Place),
}

impl Store {
    /// Returns the name in the certificate of the program that keeps the keys, if there is one.
    #[must_use]
    pub fn workload(&self) -> Option<&'static str> {
        match self {
            Self::Test(_) => None,
            Self::OpenBao(_) => Some(WORKLOAD),
        }
    }
}

/// The settings of the unit.
pub struct Config {
    /// The address of K02 as it stands in access tokens.
    pub issuer: String,
    /// How long backups keep the keys that are destroyed.
    pub backups: Duration,
    /// The database of keys and journal.
    pub database: SignIn,
    /// The key store.
    pub store: Store,
}

impl Config {
    /// Reads the settings of a unit with this profile. Their faults are in the settings
    /// afterwards.
    pub fn read(settings: &mut Settings, profile: &str) -> Self {
        let server = settings.optional("DATABASE_SERVER");
        let [lowest, highest] = RETENTIONS;
        Self {
            issuer: settings.text("ISSUER"),
            backups: settings.duration("BACKUP_RETENTION", RETENTION, lowest, highest),
            database: SignIn {
                address: settings.endpoint("DATABASE_ADDRESS"),
                server: server.unwrap_or_else(|| "k18-database".to_owned()),
                name: settings.text("DATABASE_NAME"),
                user: settings.text("DATABASE_USER"),
                password: settings
                    .file("DATABASE_PASSWORD_FILE")
                    .trim_ascii()
                    .to_vec(),
            },
            store: store(settings, profile),
        }
    }
}

/// Reads which key store it is, and where. The one for development needs no setting there, and no
/// other profile may have it.
fn store(settings: &mut Settings, profile: &str) -> Store {
    let chosen = match (profile, settings.optional("STORE")) {
        (DEVELOPMENT, None) => TEST,
        (DEVELOPMENT, Some(_)) => settings.choice("STORE", &[OPENBAO, TEST]),
        _ => settings.choice("STORE", &[OPENBAO]),
    };
    if chosen == TEST {
        return Store::Test(Path::new(&settings.text("STATE_DIR")).join(KEYS));
    }
    let mount = settings.optional("STORE_MOUNT");
    Store::OpenBao(Place {
        address: settings.address("K18_STORE_ADDRESS"),
        mount: mount.unwrap_or_else(|| MOUNT.to_owned()),
        token: settings.text("STORE_TOKEN_FILE").into(),
    })
}
