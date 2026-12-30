// OpenSim Terrain in a window of its own. The Go program does the work, as it does
// for a browser: this starts it with -desktop, shows its page, and gives the page
// what a browser would have: a dialog to save files with, and time to finish saving
// when the window closes (web/desktop.js).
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod files;
mod program;

use program::Program;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::Duration;
use tauri::{AppHandle, Manager, RunEvent, State, WebviewUrl, WebviewWindow, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_dialog::{DialogExt, MessageDialogKind};

const NAME: &str = "OpenSim Terrain";
/// How long the page may take to finish saving when the window closes.
const LAST_SAVE: Duration = Duration::from_secs(10);

struct Running(Mutex<Option<Program>>);
struct Closing(AtomicBool);

#[tauri::command]
fn close_window(window: WebviewWindow, closing: State<Closing>) {
    if closing.0.load(Ordering::SeqCst) {
        let _ = window.destroy();
    }
}

fn open(app: &AppHandle) -> Result<(), String> {
    let program = Program::start()?;
    let page: tauri::Url = program.page.clone();
    let origin = page.origin();
    app.manage(files::Source::new(&page));
    app.manage(Running(Mutex::new(Some(program))));
    app.add_capability(
        serde_json::json!({
            "identifier": "page",
            "windows": ["main"],
            "local": false,
            "remote": { "urls": [format!("{}/*", origin.ascii_serialization())] },
            "permissions": ["allow-choose-file", "allow-fill-from", "allow-fill-with", "allow-close-window"],
        })
        .to_string(),
    )
    .map_err(|e| e.to_string())?;
    WebviewWindowBuilder::new(app, "main", WebviewUrl::External(page))
        .title(NAME)
        .inner_size(1360.0, 860.0)
        .min_inner_size(480.0, 400.0)
        .disable_drag_drop_handler() // the page takes files that are dropped on it
        .on_navigation(move |to| to.origin() == origin)
        .build()
        .map_err(|e| e.to_string())?;
    Ok(())
}

fn on_window(window: &tauri::Window, event: &WindowEvent) {
    let WindowEvent::CloseRequested { api, .. } = event else { return };
    let app = window.app_handle();
    // Closing it a second time doesn't wait.
    if app.state::<Closing>().0.swap(true, Ordering::SeqCst) {
        return;
    }
    let Some(page) = app.get_webview_window(window.label()) else { return };
    if page.eval("window.terrainClosing ? terrainClosing() : window.__TAURI__.core.invoke('close_window')").is_err() {
        return;
    }
    api.prevent_close();
    std::thread::spawn(move || {
        std::thread::sleep(LAST_SAVE);
        let _ = page.destroy();
    });
}

fn main() {
    let app = tauri::Builder::default()
        // Two copies can't share a folder of maps, so another start shows this one.
        .plugin(tauri_plugin_single_instance::init(|app, _, _| {
            if let Some(w) = app.get_webview_window("main") {
                let _ = w.unminimize();
                let _ = w.set_focus();
            }
        }))
        .plugin(tauri_plugin_window_state::Builder::default().build())
        .plugin(tauri_plugin_dialog::init())
        .manage(Closing(AtomicBool::new(false)))
        .manage(files::Chosen::default())
        .invoke_handler(tauri::generate_handler![files::choose_file, files::fill_from, files::fill_with, close_window])
        .on_window_event(on_window)
        .setup(|app| {
            let app = app.handle().clone();
            if let Err(why) = open(&app) {
                let end = app.clone();
                app.dialog()
                    .message(why)
                    .title(format!("{NAME} can't start"))
                    .kind(MessageDialogKind::Error)
                    .show(move |_| end.exit(1));
            }
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("starting the app");
    app.run(|app, event| {
        if let RunEvent::Exit = event {
            if let Some(running) = app.try_state::<Running>() {
                running.0.lock().unwrap().take(); // stops the Go program
            }
        }
    });
}
