package config

import (
	"database/sql"
	"fmt"
)

// kolomBaru: kolom yang ditambahkan setelah tabelnya sudah ada di DB klien. schema.sql hanya membuat tabel baru,
// jadi kolom baru juga harus didaftarkan di sini; dijalankan setiap start dan dilewati bila kolom sudah ada.
// shortcut: hanya ADD COLUMN, nilai ENUM, dan index baru; ubah tipe/hapus kolom masih perlu ALTER manual atau migrasi bernomor.
// Kolom asal/lokal_id tabel desktop dan kolom sinkron klien hanya ada di sini, tidak di schema.sql.
var kolomBaru = []struct{ tabel, kolom, definisi string }{
	{"menu", "harga_modal", "INT NOT NULL DEFAULT 0 AFTER harga"},
	{"pesanan_item", "modal", "INT NOT NULL DEFAULT 0 AFTER qty"},
	{"bahan_log", "biaya", "DECIMAL(14,4) NULL AFTER harga_beli"},
	{"users", "token_sejak", "DATETIME NULL AFTER aktif"},
	{"meja", "area_id", "BIGINT NULL AFTER nama"},
	{"tenant", "komisi_per_menu", "TINYINT(1) NOT NULL DEFAULT 0 AFTER komisi_persen"},
	{"menu", "komisi", "INT NOT NULL DEFAULT 0 AFTER harga_modal"},
	{"pesanan_item", "komisi", "INT NOT NULL DEFAULT 0 AFTER modal"},
	{"closing_tenant", "komisi_per_menu", "TINYINT(1) NOT NULL DEFAULT 0 AFTER komisi_persen"},
	{"closing_tenant_bill", "komisi", "INT NOT NULL DEFAULT 0 AFTER diskon"},
	{"users", "dihapus", "DATETIME NULL AFTER token_sejak"},
	{"pesanan_item", "diproses_at", "DATETIME NULL AFTER closing_id"},
	{"cetak_job", "diabaikan_oleh", "VARCHAR(100) NULL AFTER selesai_at"},
	{"tenant", "warna", "VARCHAR(7) NOT NULL DEFAULT '' AFTER printer_id"},
	{"tenant", "tanpa_tiket", "TINYINT(1) NOT NULL DEFAULT 0 AFTER printer_id"},
	{"pesanan", "gantung_at", "DATETIME NULL AFTER diskon"},
	{"pesanan", "gantung_catatan", "VARCHAR(100) NOT NULL DEFAULT '' AFTER gantung_at"},
	{"pesanan", "gantung_oleh", "BIGINT NULL AFTER gantung_catatan"},
	{"pesanan", "jumlah_orang", "INT NULL AFTER gantung_oleh"},
	// klien yang memakai server lokal: transaksinya hanya diterima lewat sinkron, master tetap diubah di cloud
	{"klien", "mode_lokal", "TINYINT(1) NOT NULL DEFAULT 0"},
	{"klien", "sinkron_token", "VARCHAR(64) NULL"},
	{"klien", "alamat_lokal", "VARCHAR(60) NOT NULL DEFAULT ''"}, // ip:port PC kasir di WiFi warkop, dilaporkan saat sinkron
	{"klien", "sinkron_at", "DATETIME NULL"},
	{"klien", "versi_master", "BIGINT NOT NULL DEFAULT 0"},
	{"klien", "sinkron_sisa", "INT NOT NULL DEFAULT 0"}, // perubahan di PC kasir yang belum terkirim saat sinkron terakhir
}

// TabelDesktop: tabel yang barisnya dibuat server lokal di PC kasir, urut induk dulu. Di cloud, baris kiriman desktop
// ditandai asal (UUID instalasi desktop) + lokal_id (id di desktop); cloud tetap memakai id-nya sendiri.
var TabelDesktop = []string{
	"pelanggan", "shift", "closing_tenant", "pesanan", "pesanan_item", "item_bahan",
	"pembayaran", "pembatalan", "kasbon_bayar", "pengeluaran", "bahan_log", "closing_tenant_bill",
}

// KolomDesktop: kolom tabel master yang diubah di PC kasir (stok, habis, tenant buka); kolom lain milik cloud.
var KolomDesktop = map[string][]string{
	"menu":   {"stok", "tersedia"},
	"bahan":  {"stok", "harga_rata"},
	"tenant": {"buka"},
}

// indeksBaru: index yang ditambahkan setelah tabelnya ada.
var indeksBaru []struct{ tabel, nama, definisi string }

func init() {
	for _, t := range TabelDesktop {
		kolomBaru = append(kolomBaru,
			struct{ tabel, kolom, definisi string }{t, "asal", "VARCHAR(36) NULL"},
			struct{ tabel, kolom, definisi string }{t, "lokal_id", "BIGINT NULL"})
		indeksBaru = append(indeksBaru, struct{ tabel, nama, definisi string }{t, "uq_sinkron", "UNIQUE KEY uq_sinkron (asal, lokal_id)"})
	}
}

// enumBaru: nilai ENUM yang ditambahkan setelah tabelnya ada; definisi lengkap kolomnya dipasang ulang bila nilainya belum ada.
var enumBaru = []struct{ tabel, kolom, nilai, definisi string }{
	{"pesanan", "status", "gantung", "ENUM('open','lunas','batal','gabung','gantung') NOT NULL DEFAULT 'open'"},
	{"pembayaran", "metode", "kabur", "ENUM('tunai','qris','transfer','kasbon','kabur') NOT NULL"},
}

func tambahKolom(db *sql.DB) error {
	for _, k := range kolomBaru {
		var ada int
		if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND COLUMN_NAME=?`, k.tabel, k.kolom).Scan(&ada); err != nil {
			return err
		}
		if ada > 0 {
			continue
		}
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE `%s` ADD COLUMN `%s` %s", k.tabel, k.kolom, k.definisi)); err != nil {
			return fmt.Errorf("tambah kolom %s.%s: %w", k.tabel, k.kolom, err)
		}
	}
	for _, e := range enumBaru {
		var ada int
		if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND COLUMN_NAME=? AND COLUMN_TYPE LIKE ?`, e.tabel, e.kolom, "%'"+e.nilai+"'%").Scan(&ada); err != nil {
			return err
		}
		if ada > 0 {
			continue
		}
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE `%s` MODIFY `%s` %s", e.tabel, e.kolom, e.definisi)); err != nil {
			return fmt.Errorf("ubah enum %s.%s: %w", e.tabel, e.kolom, err)
		}
	}
	for _, x := range indeksBaru {
		var ada int
		if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.STATISTICS
			WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=? AND INDEX_NAME=?`, x.tabel, x.nama).Scan(&ada); err != nil {
			return err
		}
		if ada > 0 {
			continue
		}
		if _, err := db.Exec(fmt.Sprintf("ALTER TABLE `%s` ADD %s", x.tabel, x.definisi)); err != nil {
			return fmt.Errorf("tambah index %s.%s: %w", x.tabel, x.nama, err)
		}
	}
	return nil
}
