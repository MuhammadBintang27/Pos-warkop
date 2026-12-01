package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// tabelMaster: tabel milik cloud yang ditarik ke PC kasir, urut induk dulu.
var tabelMaster = []string{
	"klien", "users", "kategori", "printer", "tenant", "menu", "varian_grup", "varian_opsi",
	"area", "meja", "pengaturan", "bahan", "resep", "resep_opsi",
}

// kolomRahasia: tidak pernah dikirim ke PC kasir.
var kolomRahasia = map[string]string{"klien": "sinkron_token"}

// barisDari membaca semua baris menjadi map kolom->nilai yang aman dijadikan JSON lalu ditulis ulang ke MySQL.
func barisDari(rows *sql.Rows, tabel string) ([]map[string]any, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptr := make([]any, len(cols))
		for i := range vals {
			ptr[i] = &vals[i]
		}
		if err := rows.Scan(ptr...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if c != kolomRahasia[tabel] {
				m[c] = nilaiJSON(vals[i])
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func nilaiJSON(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time: // DATE tanpa jam supaya diterima kolom DATE; DATETIME tengah malam tetap benar dibaca sebagai 00:00
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02")
		}
		return x.Format("2006-01-02 15:04:05")
	}
	return v
}

// angka membaca id dari nilai JSON (json.Number, float64) atau dari kolom yang terbaca sebagai teks.
func angka(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case float64:
		return int64(x), true
	case json.Number:
		n, err := x.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(x, 10, 64)
		return n, err == nil
	}
	return 0, false
}

// kolomTabel: daftar kolom tabel di database ini. Nama kolom kiriman pihak lain disaring dengan ini sebelum masuk ke SQL,
// sekaligus melewati kolom yang belum ada bila versi desktop dan cloud berbeda.
var kolomCache sync.Map

func kolomTabel(db *sql.DB, tabel string) (map[string]bool, error) {
	if v, ok := kolomCache.Load(tabel); ok {
		return v.(map[string]bool), nil
	}
	rows, err := db.Query(`SELECT COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME=?`, tabel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ada := map[string]bool{}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		ada[c] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ada) == 0 {
		return nil, fmt.Errorf("tabel %s tidak ada", tabel)
	}
	kolomCache.Store(tabel, ada)
	return ada, nil
}

// kolomUrut: kolom baris yang ada di tabel, urut nama supaya SQL-nya selalu sama.
func kolomUrut(row map[string]any, ada map[string]bool, buang ...string) []string {
	cols := make([]string, 0, len(row))
	for k := range row {
		if ada[k] && !slices.Contains(buang, k) {
			cols = append(cols, k)
		}
	}
	sort.Strings(cols)
	return cols
}

type eksekutor interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// tulisBaris menyisipkan baris apa adanya; bila kuncinya sudah ada, semua kolom ditimpa kecuali yang dilewati.
func tulisBaris(x eksekutor, tabel string, row map[string]any, ada map[string]bool, lewati []string) error {
	cols := kolomUrut(row, ada)
	if len(cols) == 0 {
		return nil
	}
	vals := make([]any, len(cols))
	ubah := make([]string, 0, len(cols))
	for i, c := range cols {
		vals[i] = row[c]
		if !slices.Contains(lewati, c) {
			ubah = append(ubah, fmt.Sprintf("`%s`=VALUES(`%s`)", c, c))
		}
	}
	q := fmt.Sprintf("INSERT INTO `%s` (`%s`) VALUES (%s)", tabel, strings.Join(cols, "`,`"), tanya(len(cols)))
	if len(ubah) > 0 {
		q += " ON DUPLICATE KEY UPDATE " + strings.Join(ubah, ",")
	} else {
		q = strings.Replace(q, "INSERT", "INSERT IGNORE", 1)
	}
	_, err := x.Exec(q, vals...)
	return err
}

func tanya(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
