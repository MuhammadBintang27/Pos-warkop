package dto

import "time"

type SinkronToken struct {
	Token string `json:"token"`
}

// SinkronData: isi tabel per nama tabel. Tabel nil berarti master di cloud belum berubah sejak Versi yang dikirim desktop.
type SinkronData struct {
	Versi int64                       `json:"versi"`
	Tabel map[string][]map[string]any `json:"tabel,omitempty"`
}

type SinkronTabel struct {
	Tabel string           `json:"tabel"`
	Ubah  []map[string]any `json:"ubah,omitempty"`  // isi baris terbaru, id = id di desktop
	Hapus []int64          `json:"hapus,omitempty"` // id di desktop
}

type SinkronDorong struct {
	Asal   string           `json:"asal"`   // UUID instalasi desktop
	Alamat string           `json:"alamat"` // ip:port server lokal di WiFi warkop, untuk tablet
	Batas  map[string]int64 `json:"batas"`  // id terbesar per tabel saat PC didaftarkan; id sampai batas ini adalah id cloud
	Data   []SinkronTabel   `json:"data"`
	Sisa   int              `json:"sisa"` // perubahan yang belum ikut kiriman ini; 0 berarti PC kasir sudah habis terkirim
}

type AlamatLokal struct {
	Alamat string `json:"alamat"` // http://ip:port, kosong bila usaha ini belum memakai server lokal
}

type StatusLokal struct {
	Siap      bool       `json:"siap"`      // database PC ini sudah berisi data usaha
	Terdaftar bool       `json:"terdaftar"` // PC ini tersambung ke cloud untuk sinkron
	Alamat    string     `json:"alamat"`    // alamat untuk tablet
	Antrean   int        `json:"antrean"`   // perubahan yang belum terkirim ke cloud
	Terakhir  *time.Time `json:"terakhir"`  // sinkron terakhir yang berhasil
	Galat     string     `json:"galat"`
}
