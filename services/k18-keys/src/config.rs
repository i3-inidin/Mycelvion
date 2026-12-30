//! The settings of the unit besides those that every unit has.

use std::path::{Path, PathBuf};

use mycelvion_service::Settings;

use crate::adapters::database::SignIn;

/// The file of the key store for development in the directory that a unit has for its state.
const KEYS: &str = "keys.json";

/// The settings of the unit.
pub struct Config {
    /// The address of K02 as it stands in access tokens.
    pub issuer: String,
    /// The database of keys and journal.
    pub database: SignIn,
    /// The file of the key store for development.
    pub keys: PathBuf,
}

impl Config {
    /// Reads the settings. Their faults are in the settings afterwards.
    pub fn read(settings: &mut Settings) -> Self {
        let server = settings.optional("DATABASE_SERVER");
        Self {
            issuer: settings.text("ISSUER"),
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
