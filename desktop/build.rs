// The commands that a page can use. capabilities are given to the app's own
// address only, in src/main.rs.
fn main() {
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(
        tauri_build::AppManifest::new().commands(&["choose_file", "fill_from", "fill_with", "close_window"]),
    ))
    .expect("building the app");
}
