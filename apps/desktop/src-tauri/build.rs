fn main() {
    // Listing the commands makes each of them need a permission.
    let commands = tauri_build::AppManifest::new().commands(&["servers", "connect", "connect_local", "forget", "notify", "open_server", "pick_folder"]);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(commands)).expect("tauri build");
}
