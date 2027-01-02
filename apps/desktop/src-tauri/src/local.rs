//! Cot on this Mac: the app runs the `cotd` it brings along with `--local`,
//! which works in the user's folders and serves only this computer.
//!
//! `cotd` prints an address that signs in whoever opens it first. Started a
//! second time, it prints a new one for the one that runs already. It ends when
//! its standard input does, so it never outlives the app, even after a crash.

use std::{
    fs::{self, File, OpenOptions},
    io::{BufRead, BufReader, Read, Write},
    path::{Path, PathBuf},
    process::{Child, ChildStderr, Command, Stdio},
    sync::{mpsc, Mutex},
    thread,
    time::{Duration, Instant},
};
use url::{Host, Url};

const OPEN: &str = "Open Cot: "; // openCot in cmd/cotd
const START: Duration = Duration::from_secs(30);
const STOP: Duration = Duration::from_secs(15); // cotd takes up to 10 to pause sessions
const MAX_LOG: u64 = 5 << 20;

#[derive(Default)]
pub struct Local(Mutex<Option<Child>>);

/// The `cotd` of the app; none in a build without it.
pub fn program() -> Option<PathBuf> {
    if cfg!(debug_assertions) {
        if let Some(p) = std::env::var_os("COT_COTD") {
            return Some(p.into());
        }
    }
    let p = std::env::current_exe().ok()?.with_file_name("cotd");
    p.is_file().then_some(p)
}

impl Local {
    /// Starts `cotd` unless it runs, and returns an address that signs in.
    /// `servers` are for the user to choose from; `link` is the one to connect
    /// if there is none yet.
    pub fn open(&self, program: &Path, servers: &[String], link: Option<&String>, log: &Path) -> Result<Url, String> {
        let mut running = self.0.lock().unwrap();
        let mut child = Command::new(program)
            .args(["--local", "--until-eof"])
            .env("COT_SERVERS", servers.join(" "))
            .env("COT_LINK", link.map_or("", |l| l))
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(|e| format!("Cot could not start on this Mac: {e}"))?;
        let (send, lines) = mpsc::channel();
        let out = child.stdout.take().expect("piped");
        thread::spawn(move || {
            for l in BufReader::new(out).lines().map_while(Result::ok) {
                let _ = send.send(l);
            }
        });
        let (fail, failure) = mpsc::channel();
        let (err, log) = (child.stderr.take().expect("piped"), log.to_owned());
        thread::spawn(move || {
            let _ = fail.send(keep(err, &log));
        });
        let address = (|| {
            let end = Instant::now() + START;
            loop {
                match lines.recv_timeout(end.saturating_duration_since(Instant::now())) {
                    Ok(l) => match l.strip_prefix(OPEN) {
                        Some(a) => return sign_in(a),
                        None => continue,
                    },
                    Err(mpsc::RecvTimeoutError::Timeout) => return Err("Cot did not start on this Mac within 30 seconds.".into()),
                    Err(mpsc::RecvTimeoutError::Disconnected) => {
                        let why = failure.recv_timeout(Duration::from_secs(2)).unwrap_or_default();
                        return Err(format!("Cot could not start on this Mac: {}", if why.is_empty() { "it stopped at once" } else { &why }));
                    }
                }
            }
        })();
        if address.is_err() {
            let _ = child.kill();
            let _ = child.wait();
            return address;
        }
        // Dropping a child's input stops it: keep the one that serves.
        if running.as_mut().is_some_and(|c| matches!(c.try_wait(), Ok(None))) {
            let _ = child.wait(); // it only asked the other one
        } else {
            *running = Some(child);
        }
        address
    }

    /// Stops `cotd`, which pauses its sessions first.
    pub fn stop(&self) {
        let Some(mut child) = self.0.lock().unwrap().take() else { return };
        drop(child.stdin.take());
        let end = Instant::now() + STOP;
        while Instant::now() < end {
            if !matches!(child.try_wait(), Ok(None)) {
                return;
            }
            thread::sleep(Duration::from_millis(50));
        }
        let _ = child.kill();
        let _ = child.wait();
    }
}

/// Accepts only an address on this computer.
fn sign_in(address: &str) -> Result<Url, String> {
    match Url::parse(address.trim()) {
        Ok(u) if u.scheme() == "http" && matches!(u.host(), Some(Host::Ipv4(ip)) if ip.is_loopback()) => Ok(u),
        _ => Err("Cot on this Mac gave an address that is not its own.".into()),
    }
}

/// Writes cotd's log to a file that stays small. Returns why it failed, if it
/// says so.
fn keep(err: ChildStderr, path: &Path) -> String {
    if let Some(d) = path.parent() {
        let _ = fs::create_dir_all(d);
    }
    let mut file: Option<File> = OpenOptions::new().create(true).append(true).open(path).ok();
    let mut size = file.as_ref().and_then(|f| f.metadata().ok()).map_or(0, |m| m.len());
    let mut why = String::new();
    let mut r = BufReader::new(err);
    let mut line = Vec::new();
    // Bytes, not text: a line that is not UTF-8 must not end the log, or cotd
    // would stop at a full pipe. The limit keeps one line from filling memory.
    while matches!((&mut r).take(1 << 20).read_until(b'\n', &mut line), Ok(n) if n > 0) {
        if let Some(f) = &mut file {
            if size > MAX_LOG {
                let _ = f.set_len(0);
                size = 0;
            }
            let _ = f.write_all(&line);
            size += line.len() as u64;
        }
        if let Some(w) = reason(&String::from_utf8_lossy(&line)) {
            why = w;
        }
        line.clear();
    }
    why
}

/// The error in cotd's last words: `… msg="cotd failed" err="…"`.
fn reason(line: &str) -> Option<String> {
    let (_, e) = line.split_once("msg=\"cotd failed\" err=")?;
    let e = e.trim();
    Some(match e.strip_prefix('"').and_then(|e| e.strip_suffix('"')) {
        Some(q) => q.replace("\\\"", "\"").replace("\\n", "\n"),
        None => e.into(),
    })
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    /// A stand-in for cotd: `run` is what it does.
    fn cotd(name: &str, run: &str) -> (PathBuf, PathBuf) {
        let dir = std::env::temp_dir().join(format!("cot-test-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let p = dir.join("cotd");
        fs::write(&p, format!("#!/bin/sh\ncd \"$(dirname \"$0\")\"\n{run}\n")).unwrap();
        fs::set_permissions(&p, fs::Permissions::from_mode(0o755)).unwrap();
        (p, dir)
    }

    #[test]
    fn runs_one_and_stops_it() {
        let (p, dir) = cotd(
            "one",
            r#"echo "$COT_SERVERS $COT_LINK $*" >args
echo noise
if [ -e running ]; then echo "Open Cot: http://127.0.0.1:7790/auth/local?token=again"; exit; fi
touch running; echo "Open Cot: http://127.0.0.1:7790/auth/local?token=first"
cat >/dev/null; rm running; touch stopped"#,
        );
        let (l, log) = (Local::default(), dir.join("logs/cotd.log"));
        let servers = ["http://a/".to_string(), "https://b/".to_string()];
        assert!(l.open(&p, &servers, servers.first(), &log).unwrap().as_str().ends_with("token=first"));
        assert_eq!(fs::read_to_string(dir.join("args")).unwrap(), "http://a/ https://b/ http://a/ --local --until-eof\n");
        for _ in 0..2 {
            assert!(l.open(&p, &servers, servers.first(), &log).unwrap().as_str().ends_with("token=again"));
        }
        assert!(dir.join("running").exists());
        l.stop();
        assert!(dir.join("stopped").exists());
        l.stop();
        // After it ended, a new one starts.
        assert!(l.open(&p, &servers, servers.first(), &log).unwrap().as_str().ends_with("token=first"));
        l.stop();
        fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn says_why_it_failed() {
        for (name, run, want) in [
            ("err", r#"echo 'time=x level=ERROR msg="cotd failed" err="listen \"tcp\": in use"' >&2; exit 1"#, "listen \"tcp\": in use"),
            ("silent", "exit 1", "it stopped at once"),
            ("elsewhere", "echo 'Open Cot: http://example.com/auth/local?token=x'; sleep 5", "not its own"),
        ] {
            let (p, dir) = cotd(name, run);
            let e = Local::default().open(&p, &[], None, &dir.join("cotd.log")).unwrap_err();
            assert!(e.contains(want), "{name}: {e}");
            fs::remove_dir_all(dir).unwrap();
        }
        assert!(Local::default().open(Path::new("/nowhere/cotd"), &[], None, Path::new("/nowhere/log")).is_err());
    }
}
