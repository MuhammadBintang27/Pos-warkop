package config

import (
	"database/sql"
	"fmt"
)

// Hanya di server lokal (PC kasir). outbox: baris tabel desktop yang berubah dan belum terkirim ke cloud, diisi trigger
// supaya tidak satu pun service perlu tahu soal sinkron. sinkron: satu baris kredensial dan status sinkron PC ini.
const skemaLokal = `
CREATE TABLE IF NOT EXISTS outbox (
  id BIGINT AUTO_INCREMENT PRIMARY KEY,
  tabel VARCHAR(30) NOT NULL,
  baris_id BIGINT NOT NULL,
  hapus TINYINT(1) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS sinkron (
  id TINYINT PRIMARY KEY,
  token VARCHAR(64) NOT NULL,
  asal VARCHAR(36) NOT NULL,
  batas TEXT NOT NULL,                       -- JSON {tabel: id terbesar saat disalin dari cloud}; id di atasnya dibuat di PC ini
  versi_master BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;`

// pasangSkemaLokal membuat tabel outbox/sinkron dan trigger pencatat perubahan.
// Trigger dilewati selama @sinkron_tarik terisi: data yang baru ditarik dari cloud tidak dikirim balik.
// shortcut: CREATE TRIGGER IF NOT EXISTS tidak memperbarui trigger lama; ganti nama triggernya bila isinya berubah.
func pasangSkemaLokal(mdb, db *sql.DB) error {
	if _, err := mdb.Exec(skemaLokal); err != nil {
		return err
	}
	trigger := func(nama, waktu, tabel, baris, hapus string) error {
		_, err := db.Exec(fmt.Sprintf("CREATE TRIGGER IF NOT EXISTS `%s` AFTER %s ON `%s` FOR EACH ROW "+
			"IF @sinkron_tarik IS NULL THEN INSERT INTO outbox (tabel,baris_id,hapus) VALUES ('%s',%s.id,%s); END IF",
			nama, waktu, tabel, tabel, baris, hapus))
		return err
	}
	for _, t := range TabelDesktop {
		for _, x := range [][4]string{{"i", "INSERT", "NEW", "0"}, {"u", "UPDATE", "NEW", "0"}, {"d", "DELETE", "OLD", "1"}} {
			if err := trigger("sk_"+t+"_"+x[0], x[1], t, x[2], x[3]); err != nil {
				return fmt.Errorf("trigger %s: %w", t, err)
			}
		}
	}
	for t := range KolomDesktop { // baris master dibuat dan dihapus di cloud; desktop hanya mengubah kolom miliknya
		if err := trigger("sk_"+t+"_u", "UPDATE", t, "NEW", "0"); err != nil {
			return fmt.Errorf("trigger %s: %w", t, err)
		}
	}
	return nil
}
