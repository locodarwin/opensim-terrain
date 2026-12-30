//! Saving files where the person says. The page never names a folder: it can only
//! fill the file that was chosen in the dialog, once.

use base64::Engine;
use std::io::{Read, Write};
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use tauri::{AppHandle, Manager, State, Url, WebviewWindow};
use tauri_plugin_dialog::DialogExt;

/// Where the page's files come from.
pub struct Source {
    page: Url,
    cookie: String,
}

impl Source {
    pub fn new(page: &Url) -> Source {
        let key = page.query_pairs().find(|(k, _)| k == "key").map(|(_, v)| v.into_owned()).unwrap_or_default();
        Source { page: page.clone(), cookie: format!("terrain-window={key}") }
    }
}

#[derive(Default)]
pub struct Chosen {
    file: Mutex<Option<PathBuf>>,
    folder: Mutex<Option<PathBuf>>, // that the last one was in
}

#[tauri::command]
pub async fn choose_file(window: WebviewWindow, chosen: State<'_, Chosen>, name: String) -> Result<Option<String>, String> {
    let mut dialog = window.dialog().file().set_parent(&window).set_file_name(&name);
    if let Some(kind) = Path::new(&name).extension().and_then(|k| k.to_str()) {
        dialog = dialog.add_filter(format!(".{kind}"), &[kind]);
    }
    // Without a folder the dialog opens in the app's own, which for an AppImage is gone
    // when the app closes. (WebKit needs the app to stay in that one.)
    let folder = chosen.folder.lock().unwrap().clone();
    if let Some(folder) = [folder, window.path().download_dir().ok(), window.path().home_dir().ok()].into_iter().flatten().find(|f| f.is_dir()) {
        dialog = dialog.set_directory(folder);
    }
    let Some(file) = dialog.blocking_save_file() else { return Ok(None) };
    let file = file.into_path().map_err(|e| e.to_string())?;
    let kept = file.file_name().ok_or("That isn't a file name.")?.to_string_lossy().into_owned();
    *chosen.folder.lock().unwrap() = file.parent().map(Path::to_path_buf);
    *chosen.file.lock().unwrap() = Some(file);
    Ok(Some(kept))
}

fn take(chosen: &Chosen) -> Result<PathBuf, String> {
    chosen.file.lock().unwrap().take().ok_or_else(|| "No file was chosen.".into())
}

/// Fills a file with what is at an address of the Go program's.
#[tauri::command]
pub async fn fill_from(app: AppHandle, address: String) -> Result<(), String> {
    let file = take(&app.state::<Chosen>())?;
    let source = app.state::<Source>();
    let address = Url::parse(&address).map_err(|e| e.to_string())?;
    if address.origin() != source.page.origin() {
        return Err("That address isn't this app's.".into());
    }
    let cookie = source.cookie.clone();
    tauri::async_runtime::spawn_blocking(move || {
        let answer = match ureq::get(address.as_str()).set("Cookie", &cookie).call() {
            Ok(answer) => answer,
            Err(ureq::Error::Status(_, answer)) => return Err(answer.into_string().unwrap_or_default().trim().to_string()),
            Err(e) => return Err(e.to_string()),
        };
        // A transfer that breaks off is shorter than it said.
        let size = answer.header("Content-Length").and_then(|n| n.parse::<u64>().ok());
        fill(&file, answer.into_reader(), size)
    })
    .await
    .map_err(|e| e.to_string())?
}

/// Fills a file with data from the page itself, as base64.
#[tauri::command]
pub async fn fill_with(app: AppHandle, data: String) -> Result<(), String> {
    let file = take(&app.state::<Chosen>())?;
    let data = base64::engine::general_purpose::STANDARD.decode(data).map_err(|e| e.to_string())?;
    fill(&file, data.as_slice(), None)
}

/// Writes beside the file first, so that one which is there already stays whole if
/// something goes wrong.
fn fill(file: &Path, mut from: impl Read, size: Option<u64>) -> Result<(), String> {
    let name = file.file_name().unwrap_or_default().to_string_lossy();
    let part = file.with_file_name(format!(".{name}.part"));
    let done = (|| {
        let mut to = std::fs::File::create(&part)?;
        let got = std::io::copy(&mut from, &mut to)?;
        if size.is_some_and(|size| size != got) {
            return Err(std::io::Error::other("the end of it is missing"));
        }
        to.flush()?;
        to.sync_all()?;
        drop(to);
        std::fs::rename(&part, file)
    })();
    done.map_err(|e| {
        let _ = std::fs::remove_file(&part);
        format!("{name} couldn't be saved: {e}.")
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_file_is_replaced_whole_or_not_at_all() {
        let dir = std::env::temp_dir().join(format!("terrain-fill-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("map one.r32");
        fill(&file, &b"first"[..], Some(5)).unwrap();
        assert_eq!(std::fs::read(&file).unwrap(), b"first");
        assert!(fill(&file, &b"sec"[..], Some(6)).unwrap_err().contains("map one.r32"));
        assert_eq!(std::fs::read(&file).unwrap(), b"first");
        fill(&file, &b"second"[..], None).unwrap();
        assert_eq!(std::fs::read(&file).unwrap(), b"second");
        assert_eq!(std::fs::read_dir(&dir).unwrap().count(), 1, "something is left beside it");
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn the_key_comes_from_the_pages_address() {
        let source = Source::new(&Url::parse("http://127.0.0.1:4000/?key=ABC").unwrap());
        assert_eq!(source.cookie, "terrain-window=ABC");
    }
}
