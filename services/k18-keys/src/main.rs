//! The program `k18-keys`. What it consists of is in the library of the same name, so that tests can
//! run it, too.

use std::process::ExitCode;

fn main() -> ExitCode {
    mycelvion_service::main(k18_keys::component())
}
