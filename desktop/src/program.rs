//! The Go program, which runs for as long as the app does.

use std::io::{BufRead, BufReader, Read};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::mpsc;
use std::time::{Duration, Instant};
use tauri::Url;

/// A slow disk or a virus scanner can hold it up the first time.
const START: Duration = Duration::from_secs(60);
const STOP: Duration = Duration::from_secs(6);

pub struct Program {
    child: Child,
    /// The address of its page, with the key to it.
    pub page: Url,
}

/// The app's package puts it beside the app.
fn path() -> std::io::Result<PathBuf> {
    let me = std::env::current_exe()?;
    Ok(me.with_file_name(if cfg!(windows) { "opensim-terrain.exe" } else { "opensim-terrain" }))
}

impl Program {
    pub fn start() -> Result<Program, String> {
        let path = path().map_err(|e| e.to_string())?;
        let mut command = Command::new(&path);
        command.arg("-desktop").stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped());
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x0800_0000); // CREATE_NO_WINDOW
        }
        let mut child = command.spawn().map_err(|e| format!("{} doesn't run: {e}", path.display()))?;
        let (out, errors) = (child.stdout.take().unwrap(), child.stderr.take().unwrap());

        // What it says about problems is passed on, and the end of it kept for
        // the case that it doesn't start.
        let said = std::thread::spawn(move || {
            let mut last = String::new();
            for line in BufReader::new(errors).lines().map_while(Result::ok) {
                eprintln!("{line}");
                last = line;
            }
            last
        });
        let (tell, heard) = mpsc::channel();
        std::thread::spawn(move || {
            let mut out = BufReader::new(out);
            let mut line = String::new();
            let _ = out.read_line(&mut line);
            let _ = tell.send(line);
            let _ = std::io::copy(&mut out.by_ref(), &mut std::io::sink());
        });
        let line = heard.recv_timeout(START).unwrap_or_default();
        match Url::parse(line.trim()) {
            Ok(page) => Ok(Program { child, page }),
            Err(_) => {
                let _ = child.kill();
                let _ = child.wait();
                let why = said.join().unwrap_or_default();
                Err(if why.is_empty() { "The program that keeps the maps didn't answer.".into() } else { why })
            }
        }
    }
}

impl Drop for Program {
    /// It stops when its input ends, and so also if this app dies some other way.
    fn drop(&mut self) {
        drop(self.child.stdin.take());
        let start = Instant::now();
        while start.elapsed() < STOP {
            if !matches!(self.child.try_wait(), Ok(None)) {
                return;
            }
            std::thread::sleep(Duration::from_millis(20));
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
