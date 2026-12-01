package utils

import (
	"sync"
	"time"
)

// nonaktif: klien yang aksesnya dimatikan superadmin. Disimpan di memori supaya setiap permintaan bisa dicek tanpa query;
// shortcut: hanya benar untuk satu instance server, pakai Redis atau cek DB bila nanti server lebih dari satu.
var nonaktif sync.Map

func SetKlienAktif(id int64, aktif bool) {
	if aktif {
		nonaktif.Delete(id)
		return
	}
	nonaktif.Store(id, struct{}{})
}

func KlienAktif(id int64) bool {
	_, mati := nonaktif.Load(id)
	return !mati
}

// pesanNonaktif: alasan khusus klien nonaktif, mis. PC kasir yang sudah digantikan PC lain; tanpa itu pesan bawaan.
var pesanNonaktif sync.Map

func SetPesanNonaktif(id int64, pesan string) { pesanNonaktif.Store(id, pesan) }

func PesanNonaktif(id int64) string {
	if v, ok := pesanNonaktif.Load(id); ok {
		return v.(string)
	}
	return "Akses usaha ini dinonaktifkan. Hubungi penyedia layanan"
}

// modeLokal: klien yang transaksinya dicatat server lokal di PC kasir; cloud menolak transaksi langsung dari mereka.
var modeLokal sync.Map

func SetModeLokal(id int64, lokal bool) {
	if lokal {
		modeLokal.Store(id, struct{}{})
		return
	}
	modeLokal.Delete(id)
}

func ModeLokal(id int64) bool {
	_, ok := modeLokal.Load(id)
	return ok
}

// tokenSejak: user id -> waktu; token yang terbit sebelum waktu itu sudah dicabut. Dimuat dari users.token_sejak saat mulai.
var tokenSejak sync.Map

func CabutToken(uid int64, sejak time.Time) { tokenSejak.Store(uid, sejak) }

func TokenBerlaku(uid int64, terbit time.Time) bool {
	v, ok := tokenSejak.Load(uid)
	return !ok || !terbit.Before(v.(time.Time))
}
