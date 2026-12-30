//! The settings of the unit besides those that every unit has.

use mycelvion_service::Settings;

use crate::adapters::database::SignIn;

/// The settings of the unit.
pub struct Config {
    /// The address of K02 as it stands in access tokens.
    pub issuer: String,
    /// The database of keys and journal.
    pub database: SignIn,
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
        }
    }
}
