package middleware

import "testing"

func TestReMaster(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/menu":                    true,
		"/api/menu/5":                  true,
		"/api/kategori/2":              true,
		"/api/tenant/3":                true,
		"/api/meja/posisi":             true,
		"/api/area/1":                  true,
		"/api/printer/4":               true,
		"/api/bahan/7":                 true,
		"/api/users/9":                 true,
		"/api/pengaturan/logo":         true,
		"/api/karyawan/1/bon":          true,
		"/api/gaji/2/bayar":            true,
		"/api/admin/klien/1":           true,
		"/api/menu/5/stok":             false, // stok milik PC kasir
		"/api/tenant/3/buka":           false,
		"/api/bahan/7/restock":         false,
		"/api/bahan/7/opname":          false,
		"/api/printer/4/tes":           false,
		"/api/pesanan":                 false,
		"/api/pesanan/1/bayar":         false,
		"/api/shift/buka":              false,
		"/api/pelanggan":               false,
		"/api/closing":                 false,
		"/api/stasiun/token":           false,
		"/api/tenant-saya/item/1/siap": false,
	} {
		if got := reMaster.MatchString(path); got != want {
			t.Errorf("reMaster(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestReAdminKlien(t *testing.T) {
	for path, want := range map[string]string{
		"/api/admin/klien/12":           "12",
		"/api/admin/klien/12/langganan": "12",
		"/api/admin/klien":              "",
		"/api/admin/klien/12x":          "",
	} {
		got := ""
		if m := reAdminKlien.FindStringSubmatch(path); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("reAdminKlien(%q) = %q, want %q", path, got, want)
		}
	}
}
