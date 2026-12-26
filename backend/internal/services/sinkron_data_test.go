package services

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"testing"
	"time"

	"warkop/internal/config"
)

func TestNilaiJSON(t *testing.T) {
	jkt := time.FixedZone("WIB", 7*3600)
	for _, tc := range []struct {
		in   any
		want any
	}{
		{[]byte("12.5000"), "12.5000"},
		{time.Date(2026, 12, 1, 0, 0, 0, 0, jkt), "2026-12-01"},
		{time.Date(2026, 12, 1, 9, 5, 7, 0, jkt), "2026-12-01 09:05:07"},
		{int64(7), int64(7)},
		{nil, nil},
	} {
		if got := nilaiJSON(tc.in); got != tc.want {
			t.Errorf("nilaiJSON(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestAngka(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want int64
		ok   bool
	}{
		{json.Number("4294967297"), 4294967297, true},
		{float64(12), 12, true},
		{"35", 35, true},
		{int64(9), 9, true},
		{"x", 0, false},
		{nil, 0, false},
	} {
		got, ok := angka(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("angka(%v) = %d,%v want %d,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestKolomUrut(t *testing.T) {
	row := map[string]any{"qty": 1, "id": 5, "nama": "Kopi", "kolom_asing": "x", "klien_id": 1}
	ada := map[string]bool{"id": true, "qty": true, "nama": true, "klien_id": true}
	if got := kolomUrut(row, ada, "id", "klien_id"); !reflect.DeepEqual(got, []string{"nama", "qty"}) {
		t.Errorf("kolomUrut = %v", got)
	}
}

// Setiap FK yang diterjemahkan harus menunjuk tabel desktop yang dikirim lebih dulu dalam urutan sinkron.
func TestFKSinkronUrutInduk(t *testing.T) {
	posisi := map[string]int{}
	for i, tb := range config.TabelDesktop {
		posisi[tb] = i
	}
	for anak, fk := range fkSinkron {
		for kolom, induk := range fk {
			pi, ok1 := posisi[induk]
			pa, ok2 := posisi[anak]
			if !ok1 || !ok2 || pi >= pa {
				t.Errorf("%s.%s -> %s: induk harus tabel desktop yang urut lebih dulu", anak, kolom, induk)
			}
		}
	}
}

func TestCatatHasilRiwayat(t *testing.T) {
	s := &SinkronLokal{}
	putus := errors.New("Tidak tersambung ke cloud")
	s.catatHasil(0, false, nil) // sinkron tanpa perubahan: tidak dicatat
	s.catatHasil(3, false, nil)
	s.catatHasil(0, false, putus)
	s.catatHasil(0, false, putus) // galat yang sama berulang: sekali saja
	s.catatHasil(0, true, nil)
	if len(s.riwayat) != 3 || !s.riwayat[0].Tarik || s.riwayat[1].Galat != putus.Error() || s.riwayat[2].Kirim != 3 {
		t.Fatalf("riwayat = %+v", s.riwayat)
	}
	if s.galat != "" || s.terakhir == nil {
		t.Errorf("status setelah berhasil: galat=%q terakhir=%v", s.galat, s.terakhir)
	}
	for range batasRiwayat + 5 {
		s.catatHasil(1, false, nil)
	}
	if len(s.riwayat) != batasRiwayat {
		t.Errorf("riwayat %d baris, batas %d", len(s.riwayat), batasRiwayat)
	}
}

func TestUUIDAcak(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if u := uuidAcak(); !re.MatchString(u) || len(u) != 36 {
		t.Errorf("uuidAcak() = %q", u)
	}
}

func TestTambahInduk(t *testing.T) {
	batas := map[string]int64{"pesanan": 100}
	sudah := map[string]map[int64]bool{"pesanan_item": {1: false, 2: false}, "pesanan": {150: false}}
	baru := map[string]map[int64]bool{}
	rows := []map[string]any{
		{"id": int64(1), "pesanan_id": int64(12199), "closing_id": nil}, // induk belum ikut kiriman
		{"id": int64(2), "pesanan_id": int64(150)},                      // sudah ikut
		{"id": int64(3), "pesanan_id": int64(90)},                       // salinan awal, sudah di cloud
	}
	tambahInduk("pesanan_item", rows, batas, sudah, baru)
	want := map[string]map[int64]bool{"pesanan": {12199: false}}
	if !reflect.DeepEqual(baru, want) {
		t.Errorf("baru = %v, want %v", baru, want)
	}
	if _, ok := sudah["pesanan"][12199]; !ok {
		t.Error("12199 tidak dicatat di sudah")
	}
}
