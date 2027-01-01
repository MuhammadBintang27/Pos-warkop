# Aplikasi desktop PSD POS (Tauri)

PC kasir menjadi **server lokal** warkop. Satu program Windows berisi:

- **Server kasir**: MariaDB (127.0.0.1:3307) dan backend Go (port 8080) dinyalakan otomatis di latar belakang. Transaksi dicatat di PC ini, jadi kasir dan tablet tetap jalan walau internet mati.
- **Sinkron**: begitu ada internet, transaksi dikirim ke server online (cloud) dan perubahan menu/harga ditarik dari sana (`backend/internal/services/sinkron_lokal.go`). Gagal di tengah jalan aman: dikirim ulang nanti tanpa dobel.
- **Stasiun cetak**: mengambil tiket dari server lokal tiap 2 detik dan mengirimnya ke printer thermal (port 9100).

Menutup jendela hanya menyembunyikannya. Program menyala otomatis saat Windows dihidupkan. Menu tray **Matikan server dan stasiun cetak, lalu keluar** menghentikan semuanya (tablet ikut berhenti).

## Syarat build (sekali saja)

- Node.js, Go
- Rust (`rustup`, toolchain `stable-x86_64-pc-windows-msvc`)
- Visual Studio Build Tools dengan workload **Desktop development with C++** (MSVC + Windows SDK)
- **MariaDB 11.4 LTS versi ZIP** (Windows x86_64) diekstrak ke `D:\Dev\mariadb-11.4`. Tidak perlu di-install.

## Build

Selalu dari **PowerShell**, bukan Git Bash (`link` milik Git Bash menimpa `link.exe` MSVC).

```
cd tauri
npm install
npm run build        # siapkan.ps1 (frontend + warkop.exe + MariaDB ke src-tauri/sumber) lalu tauri build
```

Hasil: `src-tauri/target/release/bundle/nsis/*.exe`. MariaDB di folder lain: `.\siapkan.ps1 -MariaDB <folder>` lalu `npx tauri build`.
Percobaan tanpa installer: jalankan `npm run siapkan` sekali, lalu `npx tauri dev`.

Installer meminta izin admin sekali, karena memasang aturan firewall supaya tablet di WiFi yang sama bisa membuka `warkop.exe` (`src-tauri/installer.nsh`).

## Rilis (pembaruan otomatis)

1. Naikkan versi di `package.json`, `src-tauri/Cargo.toml`, dan `src-tauri/tauri.conf.json`.
2. `npm run rilis` (PowerShell). Menghasilkan installer bertanda tangan dan `frontend/public/dl/update.json`.
3. Commit dan push. PC kasir menawarkan versi baru saat aplikasi dibuka atau lewat menu tray **Cek pembaruan**.

Kunci tanda tangan ada di `D:\Dev\kunci\psdpos.key`, tanpa password, **jangan pernah di-commit**. Cadangkan: bila hilang, PC yang sudah terpasang tidak bisa menerima pembaruan dan harus dipasang manual; bila bocor, orang lain bisa menandatangani pembaruan palsu.

## Pemakaian

1. Pasang installer lalu buka **PSD POS**. Pertama kali, masuk dengan akun **owner** (butuh internet): seluruh data usaha disalin ke PC ini. Sejak itu transaksi usaha ini hanya diterima lewat PC kasir; di server online, owner tetap mengubah menu, harga, tenant, meja, printer, pengguna, dan pengaturan.
2. Tablet di WiFi yang sama: klik kanan ikon tray › **Server dan stasiun cetak…** untuk melihat alamatnya (`http://192.168.x.x:8080`). Di APK cukup login sekali ke server online lalu tekan **Pindah ke PC kasir**; berikutnya APK langsung membuka PC kasir.
3. Atur IP tetap untuk PC kasir di router (DHCP reservation). Kalau IP-nya berubah saat internet mati, tablet tidak bisa menemukannya sampai ada internet lagi.

## Mode online

PC tidak menjadi server: jendela kasir dan stasiun cetak langsung memakai server online, MariaDB dan `warkop.exe` tidak dinyalakan. Transaksi butuh internet.

1. Bila PC ini sudah menjadi server kasir: pastikan sinkron lancar tanpa sisa, hentikan transaksi, lalu superadmin memilih **Kembali ke mode online** untuk klien itu. Sebelum ini, server online menolak langkah 2.
2. Klik kanan ikon tray › **Server dan stasiun cetak…** › **Pindah ke mode online…**, lalu masuk dengan akun owner atau kasir. Token stasiun dibuat otomatis, dan stasiun lain berhenti.
3. Kembali: **Kembali ke mode lokal** di jendela yang sama, lalu daftarkan ulang PC. Database lokal lama tidak dihapus.

## Data

Semua di `%APPDATA%\id.warkop.pos\` dan tidak terhapus saat update atau uninstall:

- `config.json`: password database, secret login, token stasiun (dibuat otomatis). **Jangan dihapus**, tanpa password ini database tidak bisa dibuka.
- `db\`: database MariaDB. `uploads\`: logo. `log\server.log`, `log\db.log`: catatan bila ada masalah.
- `backup\warkop-YYYY-MM-DD.sql`: cadangan database harian, 7 hari terakhir. Memulihkan: `mariadb --defaults-file=my.ini < backup\warkop-....sql` (oleh teknisi, saat server mati).

Pindah PC atau daftar ulang: hapus folder `db\` (data yang belum terkirim ke cloud ikut hilang, pastikan status sinkron lancar dulu), lalu buka aplikasi dan masuk lagi dengan akun owner.
