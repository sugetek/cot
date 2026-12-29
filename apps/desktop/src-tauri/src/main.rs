//! The Cot desktop app: a window on the web UI of a Cot server, or of the Cot
//! that it runs on this Mac (see `local`).
//!
//! A server's UI comes from the server, so the app treats it like a web site. It
//! can show notifications and move the window, nothing else, and other sites open
//! in the browser. Only the UI of this Mac can also ask for a folder and go on to
//! a server.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod address;
mod local;

use serde::{Deserialize, Serialize};
use std::{fs, path::PathBuf, sync::Mutex, time::Duration};
use tauri::{
    ipc::CapabilityBuilder,
    menu::{Menu, MenuItem, Submenu},
    utils::config::BackgroundThrottlingPolicy,
    webview::NewWindowResponse,
    AppHandle, Manager, RunEvent, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder, WindowEvent,
};
use tauri_plugin_dialog::DialogExt;
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_opener::OpenerExt;
use ureq::ResponseExt;

/// The saved servers, the last used one first.
#[derive(Clone, Default, Serialize, Deserialize)]
struct Servers {
    servers: Vec<String>,
    /// The app showed this Mac last, not a server.
    #[serde(default)]
    local: bool,
}

/// What the window shows: a server, or this Mac.
#[derive(Clone)]
struct Place {
    url: Url,
    local: bool,
}

#[derive(Default)]
struct Current {
    place: Mutex<Option<Place>>,
    /// Where the UI of this Mac is, once it ran.
    local: Mutex<Option<Url>>,
}

impl Current {
    fn get(&self) -> Option<Place> {
        self.place.lock().unwrap().clone()
    }

    fn set(&self, p: Option<Place>) {
        *self.place.lock().unwrap() = p;
    }

    /// Whether the window, or a frame in it, may go to the address.
    fn allows(&self, url: &Url) -> bool {
        let here = self.local.lock().unwrap().as_ref().is_some_and(|l| l.origin() == url.origin());
        match self.get() {
            Some(p) if p.local => here,
            // A server's page has no business on this Mac.
            Some(p) => !here && address::same_host(&p.url, url),
            None => false,
        }
    }
}

fn file(app: &AppHandle) -> Result<PathBuf, String> {
    let dir = app.path().app_config_dir().map_err(|e| e.to_string())?;
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    Ok(dir.join("servers.json"))
}

fn load(app: &AppHandle) -> Servers {
    file(app).ok().and_then(|f| fs::read(f).ok()).and_then(|b| serde_json::from_slice(&b).ok()).unwrap_or_default()
}

fn save(app: &AppHandle, s: &Servers) -> Result<(), String> {
    let b = serde_json::to_vec_pretty(s).map_err(|e| e.to_string())?;
    fs::write(file(app)?, b).map_err(|e| format!("The server could not be saved: {e}"))
}

/// What the app's own page offers.
#[derive(Serialize)]
struct Choice {
    #[serde(flatten)]
    saved: Servers,
    /// The app brings a cotd for this Mac.
    here: bool,
}

#[tauri::command]
fn servers(app: AppHandle) -> Choice {
    Choice { saved: load(&app), here: local::program().is_some() }
}

#[tauri::command]
fn forget(app: AppHandle, server: String) -> Result<Servers, String> {
    let mut s = load(&app);
    s.servers.retain(|x| *x != server);
    save(&app, &s)?;
    Ok(s)
}

/// Checks that a Cot server answers at the address, and returns the address it
/// settles on: in a tailnet, http://cot goes on to https://cot.<tailnet>.ts.net.
fn check(server: &Url) -> Result<Url, String> {
    let agent: ureq::Agent = ureq::Agent::config_builder().timeout_global(Some(Duration::from_secs(8))).max_redirects(2).build().into();
    let url = server.join("ui-config.json").map_err(|e| e.to_string())?;
    let name = server.as_str().trim_end_matches('/');
    let (body, at) = agent
        .get(url.as_str())
        .call()
        .and_then(|mut r| Ok((r.body_mut().read_to_string()?, r.get_uri().to_string())))
        .map_err(|e| match e {
            ureq::Error::StatusCode(421) => format!("Cot runs at {name} but does not know that name. Add it with cotd --web-host."),
            ureq::Error::StatusCode(_) => format!("{name} answers, but it is not a Cot server."),
            e => format!("No answer from {name} ({e}). Check that Cot runs there, and that Tailscale is connected if you use it."),
        })?;
    match serde_json::from_str::<serde_json::Value>(&body) {
        Ok(v) if v.get("dev").is_some() => address::parse(&at),
        _ => Err(format!("{name} answers, but it is not a Cot server.")),
    }
}

#[tauri::command(async)]
fn connect(app: AppHandle, window: WebviewWindow, server: String) -> Result<(), String> {
    show_server(&app, &window, &server, "/")
}

/// The UI of this Mac goes on to one of the user's sessions on a server.
#[tauri::command(async)]
fn open_server(app: AppHandle, window: WebviewWindow, url: String) -> Result<(), String> {
    show_server(&app, &window, &url, &session_path(&url))
}

fn session_path(url: &str) -> String {
    Url::parse(url).ok().map(|u| u.path().to_string()).filter(|p| p.starts_with("/sessions/")).unwrap_or_else(|| "/".into())
}

fn show_server(app: &AppHandle, window: &WebviewWindow, server: &str, path: &str) -> Result<(), String> {
    let url = check(&address::parse(server)?)?;
    let mut s = load(app);
    s.servers.retain(|x| x != url.as_str());
    s.servers.insert(0, url.to_string());
    s.local = false;
    save(app, &s)?;
    allow(app, "server", &url, &["allow-notify"])?;
    let to = url.join(path).map_err(|e| e.to_string())?;
    app.state::<Current>().set(Some(Place { url, local: false }));
    window.navigate(to).map_err(|e| e.to_string())
}

/// Lets the pages of one origin call these commands and move the window.
fn allow(app: &AppHandle, kind: &str, url: &Url, commands: &[&str]) -> Result<(), String> {
    let origin = url.origin().ascii_serialization();
    let mut cap = CapabilityBuilder::new(format!("{kind}-{origin}")).local(false).remote(format!("{origin}/*")).window("main");
    for p in commands.iter().chain(DRAG) {
        cap = cap.permission(*p);
    }
    app.add_capability(cap).map_err(|e| e.to_string())
}

#[tauri::command(async)]
fn connect_local(app: AppHandle, window: WebviewWindow) -> Result<(), String> {
    show_local(&app, &window)
}

fn show_local(app: &AppHandle, window: &WebviewWindow) -> Result<(), String> {
    let program = local::program().ok_or("This build of the app cannot work on this Mac; build it with make desktop.")?;
    let mut s = load(app);
    let log = app.path().app_log_dir().map_err(|e| e.to_string())?.join("cotd.log");
    let sign_in = app.state::<local::Local>().open(&program, &s.servers, &log)?;
    s.local = true;
    save(app, &s)?;
    let url = sign_in.join("/").map_err(|e| e.to_string())?;
    allow(app, "local", &url, &["allow-notify", "allow-pick-folder", "allow-open-server"])?;
    let current = app.state::<Current>();
    *current.local.lock().unwrap() = Some(url.clone());
    current.set(Some(Place { url, local: true }));
    window.navigate(sign_in).map_err(|e| e.to_string())
}

/// Asks the user for a folder, for the UI of this Mac.
#[tauri::command(async)]
fn pick_folder(app: AppHandle, window: WebviewWindow) -> Option<String> {
    let f = app.dialog().file().set_parent(&window).set_title("Open Folder").blocking_pick_folder()?;
    f.into_path().ok()?.into_os_string().into_string().ok()
}

/// What `data-tauri-drag-region` needs: with the title bar hidden, the page's
/// header is where the window is moved and zoomed from.
const DRAG: &[&str] = &["core:window:allow-start-dragging", "core:window:allow-internal-toggle-maximize"];

/// On a Mac the page runs under the title bar, and the UI puts its header
/// beside the window buttons. The UI reads the attribute; old servers ignore it.
#[cfg(target_os = "macos")]
const TITLE_BAR: &str = r#"(function mark() {
  // The script can run before <html> exists.
  if (document.documentElement) document.documentElement.dataset.titlebar = "overlay";
  else new MutationObserver((_, o) => { o.disconnect(); mark(); }).observe(document, { childList: true });
})();"#;
#[cfg(not(target_os = "macos"))]
const TITLE_BAR: &str = "";

#[tauri::command]
fn notify(app: AppHandle, title: String, body: String) -> Result<(), String> {
    let cut = |s: String| s.chars().take(300).collect::<String>();
    app.notification().builder().title(cut(title)).body(cut(body)).show().map_err(|e| e.to_string())
}

/// The app's own page. A hash, such as `#choose`, keeps it from connecting by
/// itself.
fn own_page(hash: &str) -> Url {
    let base = if cfg!(any(windows, target_os = "android")) { "http://tauri.localhost/" } else { "tauri://localhost/" };
    Url::parse(&format!("{base}{hash}")).expect("valid URL")
}

fn is_own_page(url: &Url) -> bool {
    let own = own_page("");
    url.scheme() == own.scheme() && url.host() == own.host()
}

fn open_outside(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "http" | "https" | "mailto") {
        if let Err(e) = app.opener().open_url(url.as_str(), None::<&str>) {
            eprintln!("open {url}: {e}");
        }
    }
}

fn open_window(app: &AppHandle) -> tauri::Result<()> {
    let (nav, new) = (app.clone(), app.clone());
    let builder = WebviewWindowBuilder::new(app, "main", WebviewUrl::App("index.html".into()));
    #[cfg(target_os = "macos")]
    let builder = builder
        .title_bar_style(tauri::TitleBarStyle::Overlay)
        .hidden_title(true);
    #[cfg_attr(not(target_os = "macos"), allow(unused_variables))]
    let window = builder
        .title("Cot")
        .inner_size(1280.0, 840.0)
        .min_inner_size(380.0, 480.0)
        .initialization_script(include_str!("notification.js"))
        .initialization_script(TITLE_BAR)
        // Keep following the sessions while the window is hidden.
        .background_throttling(BackgroundThrottlingPolicy::Disabled)
        // Frames ask here too: the server shows previews on other ports.
        // Only its own origin may call the app (see `connect`).
        .on_navigation(move |url| {
            let current = nav.state::<Current>();
            if is_own_page(url) || url.scheme() == "about" || current.allows(url) {
                return true;
            }
            if current.local.lock().unwrap().as_ref().is_some_and(|l| l.origin() == url.origin()) {
                return false;
            }
            open_outside(&nav, url);
            false
        })
        .on_new_window(move |url, _| {
            open_outside(&new, &url);
            NewWindowResponse::Deny
        })
        .on_document_title_changed(|window, title| {
            // The UI starts its title with the number of sessions that need you.
            let count = title.strip_prefix('(').and_then(|t| t.split_once(')')).and_then(|(n, _)| n.parse::<i64>().ok());
            let _ = window.set_badge_count(count);
            let _ = window.set_title(&title);
        })
        .build()?;
    #[cfg(target_os = "macos")]
    toolbar(&window);
    Ok(())
}

/// Gives the window an empty toolbar. macOS then makes the title bar as tall
/// as the UI's 52px header row and places the window buttons in it itself,
/// with the inset of its own apps, so they stay put on resize.
#[cfg(target_os = "macos")]
fn toolbar(window: &WebviewWindow) {
    use objc2::{MainThreadMarker, MainThreadOnly};
    use objc2_app_kit::{NSTitlebarSeparatorStyle, NSToolbar, NSWindow, NSWindowToolbarStyle};
    use objc2_foundation::NSString;
    let Ok(ptr) = window.ns_window() else { return };
    let ptr = ptr as usize;
    let _ = window.run_on_main_thread(move || unsafe {
        let Some(mtm) = MainThreadMarker::new() else { return };
        let w: &NSWindow = &*(ptr as *const NSWindow);
        let bar = NSToolbar::initWithIdentifier(NSToolbar::alloc(mtm), &NSString::from_str("cot"));
        w.setToolbar(Some(&bar));
        w.setToolbarStyle(NSWindowToolbarStyle::Unified);
        w.setTitlebarSeparatorStyle(NSTitlebarSeparatorStyle::None);
    });
}

fn show(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

fn menu(app: &AppHandle) -> tauri::Result<Menu<tauri::Wry>> {
    let menu = Menu::default(app)?;
    menu.insert(
        &Submenu::with_items(app, "Server", true, &[
            &MenuItem::with_id(app, "new", "New Session", true, Some("CmdOrCtrl+N"))?,
            &MenuItem::with_id(app, "palette", "Command Palette…", true, Some("CmdOrCtrl+K"))?,
            &MenuItem::with_id(app, "settings", "Settings…", true, Some("CmdOrCtrl+,"))?,
            &MenuItem::with_id(app, "reload", "Reload", true, Some("CmdOrCtrl+R"))?,
            &MenuItem::with_id(app, "folder", "Open Folder…", local::program().is_some(), Some("CmdOrCtrl+O"))?,
            &MenuItem::with_id(app, "switch", "Switch Between This Mac and Server", local::program().is_some(), Some("CmdOrCtrl+Shift+L"))?,
            &MenuItem::with_id(app, "choose", "Change Server…", true, Some("CmdOrCtrl+Shift+O"))?,
        ])?,
        1,
    )?;
    Ok(menu)
}

fn on_menu(app: &AppHandle, id: &str) {
    let Some(w) = app.get_webview_window("main") else { return };
    let current = app.state::<Current>().get();
    let _ = match (id, current) {
        ("new", Some(p)) => w.navigate(p.url),
        // The menu takes these keys before the page sees them: hand them on.
        // The page only listens; it still cannot call the app.
        ("palette" | "settings", Some(_)) => w.eval(format!("window.dispatchEvent(new CustomEvent('cot:command', {{ detail: '{id}' }}))")),
        ("reload", _) => w.reload(),
        ("folder", Some(p)) if p.local => w.eval("window.dispatchEvent(new CustomEvent('cot:command', { detail: 'folder' }))"),
        ("folder", _) => go(app, w, None),
        ("switch", Some(p)) if p.local => match load(app).servers.into_iter().next() {
            Some(s) => go(app, w, Some(s)),
            None => choose(app, &w, "#choose"),
        },
        ("switch", _) => go(app, w, None),
        ("choose", _) => choose(app, &w, "#choose"),
        _ => return,
    };
    show(app);
}

fn choose(app: &AppHandle, w: &WebviewWindow, hash: &str) -> tauri::Result<()> {
    app.state::<Current>().set(None);
    w.navigate(own_page(hash))
}

/// Shows a server, or this Mac, from the menu. That can take a while, so not on
/// the main thread. If it fails, the app's own page says why.
fn go(app: &AppHandle, w: WebviewWindow, server: Option<String>) -> tauri::Result<()> {
    let app = app.clone();
    std::thread::spawn(move || {
        let done = match server {
            Some(s) => show_server(&app, &w, &s, "/"),
            None => show_local(&app, &w),
        };
        if let Err(e) = done {
            let e: String = url::form_urlencoded::byte_serialize(e.as_bytes()).collect();
            let _ = choose(&app, &w, &format!("#error={e}"));
        }
    });
    Ok(())
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _, _| show(app)))
        .plugin(tauri_plugin_window_state::Builder::default().build())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_dialog::init())
        // Its script would cancel clicks on links and call the plugin, which a
        // server's page may not. `on_new_window` opens them instead.
        .plugin(tauri_plugin_opener::Builder::new().open_js_links_on_click(false).build())
        .manage(Current::default())
        .manage(local::Local::default())
        .invoke_handler(tauri::generate_handler![servers, connect, connect_local, forget, notify, open_server, pick_folder])
        .menu(menu)
        .on_menu_event(|app, e| on_menu(app, e.id().as_ref()))
        .on_window_event(|window, event| {
            // As usual on a Mac, closing the window keeps the app running, and
            // with it the notifications.
            if let (true, WindowEvent::CloseRequested { api, .. }) = (cfg!(target_os = "macos"), event) {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .setup(|app| Ok(open_window(app.handle())?))
        .build(tauri::generate_context!())
        .expect("start Cot")
        .run(|_app, _event| {
            if let RunEvent::Exit = _event {
                _app.state::<local::Local>().stop();
            }
            #[cfg(target_os = "macos")]
            if let RunEvent::Reopen { .. } = _event {
                show(_app);
            }
        });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn where_the_window_may_go() {
        let u = |s: &str| Url::parse(s).unwrap();
        let c = Current::default();
        *c.local.lock().unwrap() = Some(u("http://127.0.0.1:7790/"));
        assert!(!c.allows(&u("http://127.0.0.1:7790/")));
        c.set(Some(Place { url: u("http://127.0.0.1:7790/"), local: true }));
        assert!(c.allows(&u("http://127.0.0.1:7790/auth/local?token=x")));
        assert!(!c.allows(&u("http://127.0.0.1:3000/"))); // a dev server opens in the browser
        c.set(Some(Place { url: u("http://127.0.0.1:7780/"), local: false }));
        assert!(c.allows(&u("http://127.0.0.1:7801/"))); // a preview
        assert!(!c.allows(&u("http://127.0.0.1:7790/")));
    }

    #[test]
    fn only_sessions_open_directly() {
        for (url, want) in [("https://cot.example.com/sessions/s1?x#y", "/sessions/s1"), ("https://cot.example.com/settings/users", "/"), ("nonsense", "/")] {
            assert_eq!(session_path(url), want);
        }
    }

    #[test]
    fn reads_servers_of_older_versions() {
        let s: Servers = serde_json::from_str(r#"{"servers":["http://localhost:7780/"]}"#).unwrap();
        assert!(!s.local && s.servers.len() == 1);
    }
}
