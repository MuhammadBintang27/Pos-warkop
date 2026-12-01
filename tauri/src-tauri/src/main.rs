#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::{
    collections::{HashMap, HashSet},
    fs,
    io::{Read, Write},
    net::{TcpStream, ToSocketAddrs},
    path::PathBuf,
    sync::{
        atomic::{AtomicBool, Ordering},
        Arc, Mutex,
    },
    thread,
    time::{Duration, Instant},
};

use base64::{engine::general_purpose::STANDARD, Engine};
use serde::{Deserialize, Serialize};
use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Manager, State, WebviewUrl, WebviewWindowBuilder, WindowEvent,
};
use tauri_plugin_autostart::{MacosLauncher, ManagerExt};
use tauri_plugin_dialog::{DialogExt, MessageDialogButtons};
use tauri_plugin_updater::UpdaterExt;

mod server;
use server::{Rahasia, Server, StatusServer};

const JEDA_POLL: Duration = Duration::from_secs(2);
const JEDA_ULANG: Duration = Duration::from_secs(15);
const BATAS_LOG: usize = 30;
// Cloud tertanam di aplikasi (pindah domain berarti build ulang installer). PC kasir sendiri menjadi server lokal:
// jendela kasir dan stasiun cetak memakai server di PC ini, cloud hanya untuk sinkron.
const CLOUD: &str = "https://psdpos.paripurnasentosadigital.id";

#[derive(Serialize, Deserialize, Default, Clone)]
struct Config {
    #[serde(default)]
    server: String,
    #[serde(default)]
    token: String,
    #[serde(default)]
    aktif: bool,
    #[serde(default)]
    db_password: String,
    #[serde(default)]
    jwt_secret: String,
}

#[derive(Serialize, Default, Clone)]
struct Status {
    aktif: bool,
    terhubung: bool,
    pesan: String,
    log: Vec<String>,
}

struct Bersama {
    config: Mutex<Config>,
    status: Mutex<Status>,
    berkas: PathBuf,
    server: Server,
    data: PathBuf,
    res: PathBuf,
}

#[derive(Deserialize)]
struct Amplop<T> {
    data: T,
}

#[derive(Deserialize)]
struct Pekerjaan {
    id: i64,
    ip: String,
    port: u16,
    #[serde(default)]
    data: Option<String>,
    #[serde(default)]
    payload: serde_json::Value,
}

type Bagi = Arc<Bersama>;

impl Bersama {
    fn simpan(&self) {
        if let Ok(c) = self.config.lock() {
            let _ = fs::write(&self.berkas, serde_json::to_string_pretty(&*c).unwrap_or_default());
        }
    }

    fn catat(&self, teks: String) {
        let mut s = self.status.lock().unwrap();
        s.log.insert(0, format!("{}  {}", chrono::Local::now().format("%H:%M:%S"), teks));
        s.log.truncate(BATAS_LOG);
    }
}

// ---- stasiun cetak: ambil tiket dari server, kirim ke printer, lapor ----

fn galat_http(e: ureq::Error) -> String {
    match e {
        ureq::Error::Status(kode, res) => {
            let isi: String = res.into_string().unwrap_or_default().chars().take(120).collect();
            format!("Server menjawab {kode}: {isi}")
        }
        ureq::Error::Transport(t) => t.to_string(),
    }
}

fn alamat_api(cfg: &Config, path: &str) -> String {
    format!("{}/api/stasiun{}", cfg.server.trim_end_matches('/'), path)
}

fn api_get<T: serde::de::DeserializeOwned>(cfg: &Config, path: &str) -> Result<T, String> {
    let res = ureq::get(&alamat_api(cfg, path))
        .set("X-Stasiun-Token", &cfg.token)
        .timeout(Duration::from_secs(10))
        .call()
        .map_err(galat_http)?;
    let amplop: Amplop<T> = res.into_json().map_err(|e| e.to_string())?;
    Ok(amplop.data)
}

fn api_post(cfg: &Config, path: &str, isi: Option<serde_json::Value>) -> Result<(), String> {
    let req = ureq::post(&alamat_api(cfg, path))
        .set("X-Stasiun-Token", &cfg.token)
        .timeout(Duration::from_secs(10));
    let hasil = match isi {
        Some(b) => req.send_json(b),
        None => req.call(),
    };
    hasil.map(|_| ()).map_err(galat_http)
}

fn kirim_ke_printer(ip: &str, port: u16, data: &[u8]) -> Result<(), String> {
    let alamat = (ip, port)
        .to_socket_addrs()
        .map_err(|e| format!("Alamat printer tidak valid: {e}"))?
        .next()
        .ok_or_else(|| "Alamat printer tidak ditemukan".to_string())?;
    let mut soket = TcpStream::connect_timeout(&alamat, Duration::from_secs(5))
        .map_err(|e| format!("Tidak bisa terhubung ke {ip}:{port} ({e})"))?;
    soket.set_write_timeout(Some(Duration::from_secs(5))).ok();
    cek_status(&mut soket)?;
    soket.write_all(data).map_err(|e| format!("Gagal mengirim ke printer: {e}"))?;
    soket.flush().map_err(|e| e.to_string())
}

// Printer tetap menerima data walau kertas habis/tutup terbuka, jadi tanya dulu statusnya (ESC/POS DLE EOT).
// Printer yang tidak menjawab dianggap siap, supaya printer murah tanpa fitur status tetap bisa mencetak.
fn cek_status(soket: &mut TcpStream) -> Result<(), String> {
    soket.set_read_timeout(Some(Duration::from_millis(800))).ok();
    let mut tanya = |n: u8| -> Option<u8> {
        soket.write_all(&[0x10, 0x04, n]).ok()?;
        let mut b = [0u8; 1];
        soket.read_exact(&mut b).ok()?;
        // byte status ESC/POS selalu berpola 0xx1 0x10 (bit 1 & 4 = 1, bit 0 & 7 = 0); selain itu bukan jawaban status
        (b[0] & 0x93 == 0x12).then_some(b[0])
    };
    if let Some(b) = tanya(2) {
        let galat = galat_offline(b);
        if !galat.is_empty() {
            return Err(galat.into());
        }
    }
    if tanya(4).is_some_and(|b| b & 0x60 == 0x60) {
        return Err("Kertas printer habis".into());
    }
    Ok(())
}

fn galat_offline(b: u8) -> &'static str {
    if b & 0x04 != 0 {
        "Tutup printer terbuka"
    } else if b & 0x20 != 0 {
        "Kertas printer habis"
    } else if b & 0x40 != 0 {
        "Printer error (cek kertas macet/pemotong)"
    } else {
        ""
    }
}

#[cfg(test)]
mod tes {
    use super::{galat_offline, tanpa_verbatim};
    use std::path::PathBuf;

    #[test]
    fn buang_awalan_verbatim() {
        let p = |s: &str| PathBuf::from(s);
        assert_eq!(tanpa_verbatim(p(r"\\?\C:\Program Files\PSD POS")), p(r"C:\Program Files\PSD POS"));
        assert_eq!(tanpa_verbatim(p(r"C:\Users\a\AppData")), p(r"C:\Users\a\AppData"));
        assert_eq!(tanpa_verbatim(p(r"\\?\UNC\server\share")), p(r"\\?\UNC\server\share"));
    }

    #[test]
    fn baca_status_offline() {
        assert_eq!(galat_offline(0x12), "");
        assert_eq!(galat_offline(0x16), "Tutup printer terbuka");
        assert_eq!(galat_offline(0x32), "Kertas printer habis");
        assert_eq!(galat_offline(0x52), "Printer error (cek kertas macet/pemotong)");
    }
}

fn ringkas(p: &serde_json::Value) -> String {
    let teks = |k: &str| p.get(k).and_then(|v| v.as_str()).unwrap_or("").to_string();
    format!("{} · {} · {}", teks("judul"), teks("tenant"), teks("mejaNama"))
}

fn proses(cfg: &Config, sh: &Bersama, job: &Pekerjaan, sudah: &mut HashSet<i64>) -> Result<(), String> {
    // sudah tercetak tetapi laporan ke server belum berhasil: jangan dicetak dua kali
    if !sudah.contains(&job.id) {
        let data = job
            .data
            .as_deref()
            .filter(|d| !d.is_empty())
            .ok_or_else(|| "Tugas tidak punya data cetak".to_string())?;
        let bait = STANDARD.decode(data).map_err(|e| format!("Data cetak rusak: {e}"))?;
        kirim_ke_printer(&job.ip, job.port, &bait)?;
        sudah.insert(job.id);
        sh.catat(format!("Tercetak: {}", ringkas(&job.payload)));
    }
    api_post(cfg, &format!("/jobs/{}/selesai", job.id), None)
}

fn putaran(cfg: &Config, sh: &Bersama, sudah: &mut HashSet<i64>, tunda: &mut HashMap<i64, Instant>) -> Result<(), String> {
    let jobs: Vec<Pekerjaan> = api_get(cfg, "/jobs")?;
    {
        let mut s = sh.status.lock().unwrap();
        s.aktif = true;
        s.terhubung = true;
        s.pesan = if jobs.is_empty() { "Siap".into() } else { format!("{} tiket menunggu", jobs.len()) };
    }
    for job in jobs {
        if tunda.get(&job.id).is_some_and(|t| *t > Instant::now()) {
            continue;
        }
        match proses(cfg, sh, &job, sudah) {
            Ok(()) => {
                sudah.remove(&job.id);
                tunda.remove(&job.id);
            }
            Err(e) => {
                tunda.insert(job.id, Instant::now() + JEDA_ULANG);
                sh.catat(format!("Gagal: {e}"));
                let galat: String = e.chars().take(250).collect();
                let _ = api_post(cfg, &format!("/jobs/{}/gagal", job.id), Some(serde_json::json!({ "galat": galat })));
            }
        }
    }
    Ok(())
}

fn jalankan_stasiun(sh: Bagi) {
    let mut sudah: HashSet<i64> = HashSet::new();
    let mut tunda: HashMap<i64, Instant> = HashMap::new();
    loop {
        let cfg = sh.config.lock().unwrap().clone();
        if cfg.aktif && !cfg.token.is_empty() && !cfg.server.is_empty() {
            if let Err(e) = putaran(&cfg, &sh, &mut sudah, &mut tunda) {
                let mut s = sh.status.lock().unwrap();
                s.aktif = true;
                s.terhubung = false;
                s.pesan = format!("Tidak tersambung ke server: {e}");
            }
        } else {
            let mut s = sh.status.lock().unwrap();
            s.aktif = false;
            s.terhubung = false;
            s.pesan = "Mati".into();
        }
        thread::sleep(JEDA_POLL);
    }
}

// ---- perintah untuk halaman lokal (launcher dan pengaturan stasiun) ----

#[tauri::command]
async fn ambil_config(sh: State<'_, Bagi>) -> Result<serde_json::Value, String> {
    let c = sh.config.lock().unwrap();
    Ok(serde_json::json!({ "server": c.server, "data": sh.data.display().to_string() }))
}

#[tauri::command]
async fn status_server(sh: State<'_, Bagi>) -> Result<StatusServer, String> {
    Ok(sh.server.status.lock().unwrap().clone())
}

#[tauri::command]
async fn daftar_ulang(app: AppHandle, sh: State<'_, Bagi>) -> Result<(), String> {
    sh.server.mulai_ulang_kosong(&sh.data, &sh.res)?;
    // jendela kasir masih menampilkan halaman server yang baru dimatikan: kembali ke halaman pembuka (form daftar)
    if let Some(w) = app.get_webview_window("main") {
        if let Ok(url) = "http://tauri.localhost/index.html".parse::<tauri::Url>() {
            let _ = w.navigate(url);
        }
        let _ = w.show();
        let _ = w.set_focus();
    }
    Ok(())
}

#[tauri::command]
async fn status_stasiun(sh: State<'_, Bagi>) -> Result<Status, String> {
    Ok(sh.status.lock().unwrap().clone())
}

// ---- pembaruan otomatis ----

const JEDA_CEK_ULANG: Duration = Duration::from_secs(15 * 60);
static MEMPERBARUI: AtomicBool = AtomicBool::new(false); // satu pemeriksaan saja pada satu waktu

fn pesan(app: &AppHandle, isi: String) {
    app.dialog().message(isi).title("PSD POS").show(|_| {});
}

// Bertanya dulu: pemasangan mematikan server kasir, jadi kasir yang memilih waktunya.
async fn perbarui(app: &AppHandle, diminta: bool) -> Result<(), String> {
    let sh = app.state::<Bagi>().inner().clone();
    let s = sh.clone();
    let updater = app
        .updater_builder()
        // server dan database dimatikan dengan rapi sebelum installer menimpa berkasnya
        .on_before_exit(move || s.server.hentikan(&s.data, &s.res))
        .build()
        .map_err(|e| e.to_string())?;
    let Some(baru) = updater.check().await.map_err(|e| e.to_string())? else {
        if diminta {
            pesan(app, "Aplikasi sudah versi terbaru.".into());
        }
        return Ok(());
    };
    let setuju = app
        .dialog()
        .message(format!(
            "Versi baru {} tersedia.\n\nSelama dipasang, kasir dan tablet berhenti beberapa menit. Pasang saat sedang sepi.",
            baru.version
        ))
        .title("PSD POS")
        .buttons(MessageDialogButtons::OkCancelCustom("Pasang sekarang".into(), "Nanti".into()))
        .blocking_show();
    if !setuju {
        return Ok(());
    }
    // diunduh dan diperiksa tanda tangannya selagi server masih jalan; internet putus tidak mengganggu kasir
    let berkas = baru.download(|_, _| {}, || {}).await.map_err(|e| e.to_string())?;
    baru.install(berkas).map_err(|e| {
        sh.server.lanjutkan();
        e.to_string()
    })
}

fn cek_pembaruan(app: AppHandle, diminta: bool) -> bool {
    if MEMPERBARUI.swap(true, Ordering::SeqCst) {
        return false;
    }
    let hasil = tauri::async_runtime::block_on(perbarui(&app, diminta));
    MEMPERBARUI.store(false, Ordering::SeqCst);
    if let Err(e) = &hasil {
        if diminta {
            pesan(&app, format!("Pembaruan gagal: {e}"));
        }
    }
    hasil.is_ok()
}

// ---- jendela dan tray ----

fn tampilkan_utama(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

fn buka_stasiun(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("stasiun") {
        let _ = w.show();
        let _ = w.set_focus();
        return;
    }
    let _ = WebviewWindowBuilder::new(app, "stasiun", WebviewUrl::App("stasiun.html".into()))
        .title("Server dan stasiun cetak")
        .inner_size(560.0, 680.0)
        .build();
}

fn pasang_tray(app: &AppHandle) -> tauri::Result<()> {
    let buka = MenuItem::with_id(app, "buka", "Buka PSD POS", true, None::<&str>)?;
    // "&" di menu Windows menjadi penanda tombol pintas dan tidak tampil, jadi ditulis "dan"
    let stasiun = MenuItem::with_id(app, "stasiun", "Server dan stasiun cetak…", true, None::<&str>)?;
    let baru = MenuItem::with_id(app, "baru", "Cek pembaruan", true, None::<&str>)?;
    // tablet ikut berhenti bertransaksi, jadi tulisannya dibuat jelas
    let keluar = MenuItem::with_id(app, "keluar", "Matikan server kasir dan keluar", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&buka, &stasiun, &baru, &keluar])?;
    TrayIconBuilder::new()
        .icon(app.default_window_icon().unwrap().clone())
        .tooltip("PSD POS")
        .menu(&menu)
        .on_menu_event(|app, event| match event.id.as_ref() {
            "buka" => tampilkan_utama(app),
            "stasiun" => buka_stasiun(app),
            "baru" => {
                let app = app.clone();
                thread::spawn(move || cek_pembaruan(app, true));
            }
            "keluar" => {
                let sh = app.state::<Bagi>().inner().clone();
                sh.server.matikan(&sh.data, &sh.res);
                app.exit(0)
            }
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                tampilkan_utama(tray.app_handle());
            }
        })
        .build(app)?;
    Ok(())
}

// Windows memberi folder instalasi berawalan \\?\ (C:\Program Files berbentuk \\?\C:\Program Files). Server Go dan
// MariaDB tidak selalu membacanya dengan benar (pernah membuat halaman kasir 403), jadi dibuang sekali di sini.
fn tanpa_verbatim(p: PathBuf) -> PathBuf {
    match p.to_str().and_then(|s| s.strip_prefix(r"\\?\")) {
        Some(s) if !s.starts_with("UNC") => PathBuf::from(s),
        _ => p,
    }
}

// 32 byte acak sebagai 64 huruf hex: password database, secret JWT, token stasiun
fn acak() -> String {
    let mut b = [0u8; 32];
    getrandom::getrandom(&mut b).expect("sumber acak Windows tidak tersedia");
    b.iter().map(|x| format!("{x:02x}")).collect()
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _argv, _cwd| tampilkan_utama(app)))
        .plugin(tauri_plugin_autostart::init(MacosLauncher::LaunchAgent, Some(vec!["--sembunyi"])))
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .invoke_handler(tauri::generate_handler![ambil_config, status_server, status_stasiun, daftar_ulang])
        .on_window_event(|window, event| {
            // menutup jendela utama hanya menyembunyikannya, supaya stasiun cetak tetap hidup di tray
            if let WindowEvent::CloseRequested { api, .. } = event {
                if window.label() == "main" {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .setup(|app| {
            let dir = app.path().app_config_dir()?;
            fs::create_dir_all(&dir).ok();
            let berkas = dir.join("config.json");
            let mut config: Config = fs::read_to_string(&berkas)
                .ok()
                .and_then(|t| serde_json::from_str(&t).ok())
                .unwrap_or_default();
            config.server = format!("http://127.0.0.1:{}", server::PORT); // menimpa alamat cloud lama di config.json
            config.aktif = true; // stasiun cetak selalu menyala bersama server lokal
            // rahasia dibuat sekali per PC; token stasiun lama (dari cloud) diganti karena stasiun kini memakai server lokal
            for (nilai, baru) in [(&mut config.db_password, false), (&mut config.jwt_secret, false), (&mut config.token, true)] {
                if nilai.is_empty() || (baru && nilai.len() != 64) {
                    *nilai = acak();
                }
            }
            let rahasia = Rahasia {
                db_password: config.db_password.clone(),
                jwt_secret: config.jwt_secret.clone(),
                stasiun_token: config.token.clone(),
                cloud: CLOUD.into(),
            };
            let sh: Bagi = Arc::new(Bersama {
                config: Mutex::new(config),
                status: Mutex::new(Status { pesan: "Mati".into(), ..Default::default() }),
                berkas,
                server: Server::default(),
                data: tanpa_verbatim(app.path().app_data_dir()?),
                res: tanpa_verbatim(app.path().resource_dir()?),
            });
            sh.simpan();
            app.manage(sh.clone());
            // server kasir harus hidup sendiri saat PC dinyalakan, walau jendela belum dibuka
            let _ = app.autolaunch().enable();
            let srv = sh.clone();
            thread::spawn(move || srv.server.jalankan(&srv.res, &srv.data, &rahasia));

            let sembunyi = std::env::args().any(|a| a == "--sembunyi");
            WebviewWindowBuilder::new(app, "main", WebviewUrl::App("index.html".into()))
                .title("PSD POS")
                .inner_size(1366.0, 820.0)
                .visible(!sembunyi)
                .build()?;

            pasang_tray(app.handle())?;
            let h = app.handle().clone();
            // saat PC baru menyala internet sering belum siap: diulang sampai satu pemeriksaan berhasil
            thread::spawn(move || {
                while !cek_pembaruan(h.clone(), false) {
                    thread::sleep(JEDA_CEK_ULANG);
                }
            });
            thread::spawn(move || jalankan_stasiun(sh));
            Ok(())
        })
        .run(tauri::generate_context!())
        .expect("gagal menjalankan aplikasi PSD POS");
}
