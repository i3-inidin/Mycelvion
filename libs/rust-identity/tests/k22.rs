//! A component enrols, renews and starts again at the stand-in of K22, a real Go program. The test
//! builds it, so it needs the Go toolchain.

use std::fs;
use std::io::{BufRead as _, BufReader};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};

use mycelvion_identity::{BundleKey, Enrolment, Identity, Name, Refusal};
use mycelvion_wire::Id;
use serde_json::Value;

/// A running stand-in with its directories.
struct Standin {
    process: Child,
    address: String,
    folder: PathBuf,
}

impl Standin {
    fn start() -> Self {
        let folder = Path::new(env!("CARGO_TARGET_TMPDIR")).join(Id::generate().as_str());
        fs::create_dir_all(&folder).unwrap();
        let program = folder.join("k22-standin");
        let built = Command::new("go")
            .args(["build", "-o"])
            .args([program.as_os_str(), "./src".as_ref()])
            .current_dir("../../services/k22-standin")
            .status()
            .unwrap();
        assert!(built.success(), "the stand-in cannot be built");
        let mut process = Command::new(&program)
            .env("MYCELVION_K22_INSTALLATION", "test")
            .env("MYCELVION_K22_PROFILE", "development")
            .env("MYCELVION_K22_LISTEN", "127.0.0.1:0")
            .env("MYCELVION_K22_HEALTH_LISTEN", "127.0.0.1:0")
            .env("MYCELVION_K22_AUTHORITY_DIR", folder.join("authority"))
            .env("MYCELVION_K22_CREDENTIAL_DIR", folder.join("credentials"))
            .env("MYCELVION_K22_COMPONENTS", "k13,k18")
            .stdout(Stdio::piped())
            .spawn()
            .unwrap();
        let mut lines = BufReader::new(process.stdout.take().unwrap()).lines();
        let address = lines
            .by_ref()
            .map(|line| serde_json::from_str::<Value>(&line.unwrap()).unwrap())
            .find(|entry| entry["msg"] == "ready")
            .map(|entry| format!("https://{}", entry["address"].as_str().unwrap()))
            .expect("the stand-in ended before it was ready");
        // The rest of the log must be read, or the stand-in stops when the pipe is full.
        std::thread::spawn(move || lines.for_each(drop));
        Self {
            process,
            address,
            folder,
        }
    }

    /// Returns what the installer hands to a component.
    fn enrolment(&self, component: &str, state: Option<PathBuf>) -> Enrolment {
        let directory = self.folder.join("credentials").join(component);
        let read = |name| fs::read_to_string(directory.join(name)).unwrap();
        Enrolment {
            name: Name::new("test", component).unwrap(),
            address: self.address.clone(),
            credential: read("credential").trim().to_owned().into(),
            bundle_key: BundleKey::from_pem(&read("bundle-key.pem")).unwrap(),
            state,
        }
    }
}

impl Drop for Standin {
    fn drop(&mut self) {
        // The process may have ended on its own; the test reports its own findings.
        let _ = self.process.kill();
        let _ = self.process.wait();
    }
}

#[tokio::test]
async fn a_component_enrols_renews_and_starts_again() {
    let standin = Standin::start();
    let state = standin.folder.join("identity.pem");
    let enrolment = || standin.enrolment("k18", Some(state.clone()));

    let component = Identity::enrol(enrolment()).await.unwrap();
    assert_eq!(component.name().component(), "k18");
    assert_eq!(component.degraded(), None);
    let first = component.serial();
    component.renew().await.unwrap();
    let second = component.serial();
    assert_ne!(first, second, "a renewal gives a new certificate");
    component.trust().refresh_bundle().await.unwrap();
    component.trust().refresh_lists().await.unwrap();

    let restarted = Identity::enrol(enrolment()).await.unwrap();
    assert_eq!(restarted.serial(), second, "the kept certificate is used");
    restarted.renew().await.unwrap();

    let outcome = Identity::enrol(standin.enrolment("k18", None)).await;
    let Err(Refusal::Authority(reason)) = outcome else {
        panic!("the credential was valid twice");
    };
    assert!(reason.contains("CREDENTIAL_INVALID"), "{reason}");
}

#[tokio::test]
async fn a_bundle_signed_with_another_key_gives_no_identity() {
    let (standin, other) = (Standin::start(), Standin::start());
    let mut enrolment = standin.enrolment("k13", None);
    enrolment.bundle_key = other.enrolment("k13", None).bundle_key;
    let outcome = Identity::enrol(enrolment).await;
    assert!(matches!(outcome, Err(Refusal::Bundle(_))));
}

#[tokio::test]
async fn an_address_that_nobody_answers_is_reported_as_such() {
    let standin = Standin::start();
    let mut enrolment = standin.enrolment("k13", None);
    enrolment.address = "https://127.0.0.1:1".to_owned();
    let outcome = Identity::enrol(enrolment).await;
    assert!(matches!(outcome, Err(Refusal::Unreachable(_))));

    let mut enrolment = standin.enrolment("k13", None);
    enrolment.address = standin.address.replace("https", "http");
    let outcome = Identity::enrol(enrolment).await;
    assert!(matches!(outcome, Err(Refusal::Authority(_))));
}
