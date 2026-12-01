package utils

import (
	"testing"
	"time"
)

func TestPesanNonaktif(t *testing.T) {
	if p := PesanNonaktif(98); p != "Akses usaha ini dinonaktifkan. Hubungi penyedia layanan" {
		t.Fatalf("tanpa alasan khusus harus pesan bawaan, dapat %q", p)
	}
	SetPesanNonaktif(98, "PC kasir ini sudah tidak dipakai")
	if p := PesanNonaktif(98); p != "PC kasir ini sudah tidak dipakai" {
		t.Fatalf("alasan khusus tidak dipakai, dapat %q", p)
	}
	if p := PesanNonaktif(97); p == "PC kasir ini sudah tidak dipakai" {
		t.Fatal("alasan khusus klien lain tidak boleh ikut")
	}
}

func TestTokenBerlaku(t *testing.T) {
	sejak := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	if !TokenBerlaku(99, sejak.Add(-time.Hour)) {
		t.Fatal("user tanpa pencabutan harus berlaku")
	}
	CabutToken(99, sejak)
	if TokenBerlaku(99, sejak.Add(-time.Second)) {
		t.Fatal("token sebelum pencabutan harus ditolak")
	}
	if !TokenBerlaku(99, sejak) {
		t.Fatal("login ulang di detik yang sama harus berlaku")
	}
}
