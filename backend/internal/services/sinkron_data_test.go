package services

import (
	"encoding/json"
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

func TestUUIDAcak(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if u := uuidAcak(); !re.MatchString(u) || len(u) != 36 {
		t.Errorf("uuidAcak() = %q", u)
	}
}
