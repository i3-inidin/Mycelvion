//! The settings of the unit besides those that every unit has.

use std::path::{Path, PathBuf};
use std::time::Duration;

use mycelvion_service::Settings;

use crate::adapters::database::SignIn;

/// The file of the key store for development in the directory that a unit has for its state.
const KEYS: &str = "keys.json";

/// How long backups are kept, unless the operator says something else (K18 LLD 6.2).
const RETENTION: Duration = Duration::from_hours(30 * 24);
/// The limits for what the operator says: an hour and ten years.
const RETENTIONS: [Duration; 2] = [Duration::from_hours(1), Duration::from_hours(3650 * 24)];

/// The settings of the unit.
pub struct Config {
    /// The address of K02 as it stands in access tokens.
    pub issuer: String,
    /// How long backups keep the keys that are destroyed.
    pub backups: Duration,
    /// The database of keys and journal.
    pub database: SignIn,
    /// The file of the key store for development.
    pub keys: PathBuf,
}

impl Config {
    /// Reads the settings. Their faults are in the settings afterwards.
    pub fn read(settings: &mut Settings) -> Self {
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
            keys: Path::new(&settings.text("STATE_DIR")).join(KEYS),
        }
    }
}
