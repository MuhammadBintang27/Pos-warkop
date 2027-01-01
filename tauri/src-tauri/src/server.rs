// Server lokal di PC kasir: MariaDB (127.0.0.1:3307) lalu backend Go (0.0.0.0:8080), dinyalakan dan dijaga aplikasi ini.
// Keduanya proses anak di dalam Windows Job Object, jadi ikut mati bila aplikasi ditutup paksa dan port tidak tertinggal.

use std::{
    fs,
    io::Read,
    net::TcpStream,
    path::{Path, PathBuf},
    process::{Child, Command, Stdio},
    sync::{
        atomic::{AtomicBool, Ordering},
        Mutex,
    },
    thread,
    time::{Duration, Instant},
};

use serde::Serialize;

pub const PORT_DB: u16 = 3307; // bukan 3306 supaya tidak bentrok dengan XAMPP/MySQL lain di PC yang sama
pub const PORT: u16 = 8080; // sama dengan aturan firewall di installer.nsh

#[derive(Serialize, Clone, Default)]
pub struct StatusServer {
    pub tahap: String, // "db", "server", "siap", "galat"
    pub galat: String,
    pub backup: String, // cadangan terakhir hari ini, atau "Gagal: ..."
}

const SIMPAN_BACKUP: usize = 7;

pub struct Rahasia {
    pub db_password: String,
    pub jwt_secret: String,
    pub stasiun_token: String,
    pub cloud: String,
}

#[derive(Default)]
pub struct Server {
    pub status: Mutex<StatusServer>,
    db: Mutex<Option<Child>>,
    go: Mutex<Option<Child>>,
    jeda: AtomicBool, // penjaga di jalankan() tidak menyalakan ulang selama database sedang diganti
}

struct Jalur {
    data: PathBuf,
    mariadb: PathBuf,
    server: PathBuf,
}

impl Server {
    fn tahap(&self, tahap: &str, galat: String) {
        let mut s = self.status.lock().unwrap();
        s.tahap = tahap.into();
        s.galat = galat;
    }

    // Menyalakan semuanya lalu menjaga: proses yang mati dinyalakan ulang. Dipanggil sekali di thread sendiri.
    pub fn jalankan(&self, res: &Path, data: &Path, r: &Rahasia) {
        let j = Jalur { data: data.into(), mariadb: res.join("mariadb"), server: res.join("server") };
        loop {
            while self.jeda.load(Ordering::SeqCst) {
                thread::sleep(Duration::from_secs(1)); // mode online: server baru dinyalakan bila PC kembali ke mode lokal
            }
            match self.mulai(&j, r) {
                Ok(()) => break,
                Err(e) => self.tahap("galat", e),
            }
            while !self.jeda.load(Ordering::SeqCst) {
                thread::sleep(Duration::from_secs(1)); // gagal menyala: dicoba lagi setelah PC pindah ke mode online dan kembali
            }
        }
        let mut backup: Option<Instant> = None; // dicoba paling sering sejam sekali, termasuk bila gagal
        loop {
            // jeda dicek sebelum mencadangkan: saat dijeda database mati, cadangan pasti gagal
            if !self.jeda.load(Ordering::SeqCst) && backup.map_or(true, |t| t.elapsed() > Duration::from_secs(3600)) {
                self.cadangkan(&j);
                backup = Some(Instant::now());
            }
            thread::sleep(Duration::from_secs(5));
            if self.jeda.load(Ordering::SeqCst) {
                continue;
            }
            let db_mati = self.db.lock().unwrap().as_mut().map_or(true, |c| !matches!(c.try_wait(), Ok(None)));
            let go_mati = self.go.lock().unwrap().as_mut().map_or(true, |c| !matches!(c.try_wait(), Ok(None)));
            if db_mati || go_mati {
                let hasil = if db_mati { self.mulai(&j, r) } else { self.mulai_go(&j, r) };
                if let Err(e) = hasil {
                    self.tahap("galat", e);
                }
            }
        }
    }

    fn mulai(&self, j: &Jalur, r: &Rahasia) -> Result<(), String> {
        self.tahap("db", String::new());
        self.mulai_db(j, r)?;
        self.mulai_go(j, r)
    }

    fn mulai_db(&self, j: &Jalur, r: &Rahasia) -> Result<(), String> {
        let datadir = j.data.join("db");
        let log = j.data.join("log");
        fs::create_dir_all(&log).map_err(|e| e.to_string())?;
        if !datadir.join("mysql").exists() {
            // pertama kali: buat database kosong dengan password root acak
            let _ = fs::remove_dir_all(&datadir); // sisa pemasangan yang gagal di tengah jalan
            let keluar = perintah(&j.mariadb.join("bin").join("mariadb-install-db.exe"))
                .arg(format!("--datadir={}", datadir.display()))
                .arg(format!("--password={}", r.db_password))
                .stdout(berkas_log(&log.join("db-pasang.log"))?)
                .stderr(berkas_log(&log.join("db-pasang.log"))?)
                .status()
                .map_err(|e| format!("Gagal menyiapkan database: {e}"))?;
            if !keluar.success() {
                return Err(format!("Gagal menyiapkan database, lihat {}", log.join("db-pasang.log").display()));
            }
        }
        let ini = j.data.join("my.ini");
        fs::write(&ini, isi_ini(j, &datadir, &log, r)).map_err(|e| e.to_string())?;
        let anak = perintah(&j.mariadb.join("bin").join("mariadbd.exe"))
            .arg(format!("--defaults-file={}", ini.display()))
            .spawn()
            .map_err(|e| format!("Database tidak bisa dijalankan: {e}"))?;
        masuk_job(&anak);
        *self.db.lock().unwrap() = Some(anak);
        // pertama kali InnoDB menyiapkan berkasnya, bisa lebih dari 10 detik di PC lambat
        tunggu(Duration::from_secs(90), || TcpStream::connect(("127.0.0.1", PORT_DB)).is_ok())
            .then_some(())
            .ok_or_else(|| format!("Database tidak menyala, lihat {}", log.join("db.log").display()))
    }

    fn mulai_go(&self, j: &Jalur, r: &Rahasia) -> Result<(), String> {
        self.tahap("server", String::new());
        if let Some(mut lama) = self.go.lock().unwrap().take() {
            let _ = lama.kill();
            let _ = lama.wait();
        }
        let log = j.data.join("log").join("server.log");
        potong_log(&log);
        let anak = perintah(&j.server.join("warkop.exe"))
            .current_dir(&j.data)
            .env("APP_ENV", "lokal")
            .env("PORT", PORT.to_string())
            .env("DB_DSN", format!("root:{}@tcp(127.0.0.1:{PORT_DB})/warkop", r.db_password))
            .env("JWT_SECRET", &r.jwt_secret)
            .env("STASIUN_TOKEN", &r.stasiun_token)
            .env("CLOUD_URL", &r.cloud)
            .env("STATIC_DIR", j.server.join("dist"))
            .env("UPLOAD_DIR", j.data.join("uploads"))
            .env("TZ_NAME", "Asia/Jakarta")
            .stdout(berkas_log(&log)?)
            .stderr(berkas_log(&log)?)
            .spawn()
            .map_err(|e| format!("Server tidak bisa dijalankan: {e}"))?;
        masuk_job(&anak);
        *self.go.lock().unwrap() = Some(anak);
        if !tunggu(Duration::from_secs(60), sehat) {
            return Err(format!("Server tidak menyala (port {PORT} mungkin dipakai program lain), lihat {}", log.display()));
        }
        self.tahap("siap", String::new());
        Ok(())
    }

    // Cadangan harian database di <data>\backup, 7 hari terakhir disimpan. Melindungi transaksi yang belum terkirim ke
    // cloud bila database rusak; memulihkannya (mariadb < berkas.sql) dikerjakan teknisi.
    fn cadangkan(&self, j: &Jalur) {
        let dir = j.data.join("backup");
        let nama = format!("warkop-{}.sql", chrono::Local::now().format("%Y-%m-%d"));
        let hasil = if dir.join(&nama).exists() {
            Ok(())
        } else {
            buat_cadangan(j, &dir, &nama)
        };
        self.status.lock().unwrap().backup = match hasil {
            Ok(()) => nama,
            Err(e) => format!("Gagal: {e}"),
        };
    }

    // Daftar ulang PC yang sudah dilepas cloud: database lama disimpan sebagai db-lama-<waktu> (tidak dihapus), lalu
    // penjaga menyalakan server dengan database kosong sehingga halaman pembuka menampilkan form daftar lagi.
    pub fn mulai_ulang_kosong(&self, data: &Path, res: &Path) -> Result<(), String> {
        self.jeda.store(true, Ordering::SeqCst);
        self.matikan(data, res);
        let lama = data.join(format!("db-lama-{}", chrono::Local::now().format("%Y%m%d-%H%M%S")));
        let hasil = fs::rename(data.join("db"), &lama).map_err(|e| format!("Database lama tidak bisa dipindahkan: {e}"));
        self.tahap("db", String::new());
        self.jeda.store(false, Ordering::SeqCst);
        hasil
    }

    // Server yang sedang dinyalakan tidak bisa dihentikan dengan bersih: prosesnya bisa baru muncul setelah matikan().
    pub fn sedang_menyala(&self) -> bool {
        matches!(self.status.lock().unwrap().tahap.as_str(), "db" | "server")
    }

    // Kembali dari mode online. Tahap diubah dulu supaya halaman pembuka menunggu, bukan membaca "siap" yang lama.
    pub fn nyalakan(&self) {
        self.tahap("db", String::new());
        self.lanjutkan();
    }

    // Sebelum pembaruan dan saat pindah ke mode online: penjaga dijeda dulu supaya server tidak dinyalakan lagi saat berkasnya ditimpa.
    pub fn hentikan(&self, data: &Path, res: &Path) {
        self.jeda.store(true, Ordering::SeqCst);
        self.matikan(data, res);
    }

    // Pemasangan batal: penjaga menyalakan server lagi.
    pub fn lanjutkan(&self) {
        self.jeda.store(false, Ordering::SeqCst);
    }

    // Saat keluar: server dulu supaya tidak ada transaksi setengah jalan, lalu database dimatikan dengan rapi.
    pub fn matikan(&self, data: &Path, res: &Path) {
        if let Some(mut go) = self.go.lock().unwrap().take() {
            let _ = go.kill();
            let _ = go.wait();
        }
        let Some(mut db) = self.db.lock().unwrap().take() else { return };
        let _ = perintah(&res.join("mariadb").join("bin").join("mariadb-admin.exe"))
            .arg(format!("--defaults-file={}", data.join("my.ini").display()))
            .arg("shutdown")
            .status();
        if !tunggu(Duration::from_secs(20), || matches!(db.try_wait(), Ok(Some(_)))) {
            let _ = db.kill(); // InnoDB memulihkan diri saat menyala berikutnya
        }
    }
}

// Ditulis ke berkas sementara lalu diganti nama, supaya cadangan yang terputus di tengah tidak dianggap jadi.
fn buat_cadangan(j: &Jalur, dir: &Path, nama: &str) -> Result<(), String> {
    fs::create_dir_all(dir).map_err(|e| e.to_string())?;
    let sementara = dir.join("sedang-dibuat.sql");
    let keluar = perintah(&j.mariadb.join("bin").join("mariadb-dump.exe"))
        .arg(format!("--defaults-file={}", j.data.join("my.ini").display()))
        .args(["--single-transaction", "--databases", "warkop"])
        .arg(format!("--result-file={}", sementara.display()))
        .status()
        .map_err(|e| e.to_string())?;
    if !keluar.success() {
        return Err(format!("mariadb-dump berhenti dengan kode {:?}", keluar.code()));
    }
    fs::rename(&sementara, dir.join(nama)).map_err(|e| e.to_string())?;
    let mut semua: Vec<String> = fs::read_dir(dir)
        .map_err(|e| e.to_string())?
        .filter_map(|e| e.ok())
        .map(|e| e.file_name().to_string_lossy().into_owned())
        .filter(|n| n.starts_with("warkop-") && n.ends_with(".sql"))
        .collect();
    semua.sort(); // nama bertanggal YYYY-MM-DD: urut nama = urut tanggal
    for lama in semua.iter().rev().skip(SIMPAN_BACKUP) {
        let _ = fs::remove_file(dir.join(lama));
    }
    Ok(())
}

fn isi_ini(j: &Jalur, datadir: &Path, log: &Path, r: &Rahasia) -> String {
    let p = |x: &Path| x.display().to_string().replace('\\', "/");
    format!(
        "[mysqld]\n\
         basedir={}\n\
         datadir={}\n\
         port={PORT_DB}\n\
         bind-address=127.0.0.1\n\
         log-error={}\n\
         character-set-server=utf8mb4\n\
         innodb_buffer_pool_size=128M\n\
         innodb_flush_log_at_trx_commit=1\n\
         skip-name-resolve\n\
         max_connections=50\n\
         \n\
         [client]\n\
         user=root\n\
         password={}\n\
         host=127.0.0.1\n\
         port={PORT_DB}\n",
        p(&j.mariadb),
        p(datadir),
        p(&log.join("db.log")),
        r.db_password
    )
}

fn perintah(exe: &Path) -> Command {
    let mut c = Command::new(exe);
    c.stdin(Stdio::null());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        c.creation_flags(0x0800_0000); // CREATE_NO_WINDOW: tanpa jendela hitam
    }
    c
}

fn berkas_log(p: &Path) -> Result<fs::File, String> {
    fs::OpenOptions::new().create(true).append(true).open(p).map_err(|e| format!("Log {}: {e}", p.display()))
}

// log server dimulai ulang bila sudah besar; isi lama tidak dibutuhkan setelah sebesar itu
fn potong_log(p: &Path) {
    if fs::metadata(p).is_ok_and(|m| m.len() > 10 << 20) {
        let _ = fs::remove_file(p);
    }
}

fn tunggu(batas: Duration, mut cek: impl FnMut() -> bool) -> bool {
    let mulai = Instant::now();
    while mulai.elapsed() < batas {
        if cek() {
            return true;
        }
        thread::sleep(Duration::from_millis(500));
    }
    false
}

fn sehat() -> bool {
    ureq::get(&format!("http://127.0.0.1:{PORT}/health"))
        .timeout(Duration::from_secs(2))
        .call()
        .ok()
        .and_then(|r| {
            let mut s = String::new();
            r.into_reader().take(200).read_to_string(&mut s).ok()?;
            s.contains("\"ok\"").then_some(())
        })
        .is_some()
}

#[cfg(windows)]
fn masuk_job(anak: &Child) {
    use std::{os::windows::io::AsRawHandle, sync::OnceLock};
    use windows_sys::Win32::System::JobObjects::{
        AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation, SetInformationJobObject,
        JOBOBJECT_EXTENDED_LIMIT_INFORMATION, JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
    };
    // handle job tidak pernah ditutup: Windows menutupnya saat aplikasi berakhir, lalu semua anaknya ikut dimatikan
    static JOB: OnceLock<usize> = OnceLock::new();
    let job = *JOB.get_or_init(|| unsafe {
        let job = CreateJobObjectW(std::ptr::null(), std::ptr::null());
        let mut info: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = std::mem::zeroed();
        info.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
        SetInformationJobObject(
            job,
            JobObjectExtendedLimitInformation,
            &info as *const _ as *const _,
            std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
        );
        job as usize
    });
    unsafe {
        AssignProcessToJobObject(job as _, anak.as_raw_handle() as _);
    }
}

#[cfg(not(windows))]
fn masuk_job(_: &Child) {}
