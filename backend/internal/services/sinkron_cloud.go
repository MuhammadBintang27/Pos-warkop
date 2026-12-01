package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"warkop/internal/config"
	"warkop/internal/dto"
	"warkop/internal/types"
	"warkop/internal/utils"
)

// fkSinkron: kolom tabel desktop yang menunjuk baris tabel desktop lain. Nilainya id di PC kasir, jadi diterjemahkan ke id
// cloud. FK ke master (menu, meja, users, tenant, bahan) tidak diterjemahkan karena id master sama di keduanya.
var fkSinkron = map[string]map[string]string{
	"pesanan":             {"shift_id": "shift"},
	"pesanan_item":        {"pesanan_id": "pesanan", "closing_id": "closing_tenant"},
	"item_bahan":          {"item_id": "pesanan_item"},
	"pembayaran":          {"pesanan_id": "pesanan", "shift_id": "shift", "pelanggan_id": "pelanggan"},
	"pembatalan":          {"pesanan_id": "pesanan"},
	"kasbon_bayar":        {"pelanggan_id": "pelanggan", "shift_id": "shift"},
	"pengeluaran":         {"shift_id": "shift"},
	"closing_tenant_bill": {"closing_id": "closing_tenant", "pesanan_id": "pesanan"},
}

// SinkronCloud: sisi cloud dari sinkron server lokal. Satu klien = satu PC kasir terdaftar.
type SinkronCloud struct {
	db   *sql.DB
	hub  *EventHub
	auth *AuthService
}

func NewSinkronCloud(db *sql.DB, hub *EventHub, auth *AuthService) *SinkronCloud {
	return &SinkronCloud{db: db, hub: hub, auth: auth}
}

// Daftar mengaktifkan server lokal untuk klien owner ini dan mengembalikan token sinkron (hanya sekali; di DB disimpan hash).
// Mendaftar ulang (ganti PC) membatalkan token PC lama: perubahan yang belum terkirim dari PC lama tidak akan diterima.
func (s *SinkronCloud) Daftar(req dto.LoginRequest) (*dto.SinkronToken, error) {
	res, err := s.auth.Login(req)
	if err != nil {
		return nil, err
	}
	if res.User.Role != types.RoleOwner {
		return nil, types.NewHTTPError(http.StatusForbidden, "Hanya owner yang bisa mendaftarkan PC kasir")
	}
	kid := res.User.KlienID
	// tiket di antrean cloud tidak ikut pindah: setelah ini stasiun cetak hanya mengambil dari PC kasir
	var antri int
	// tiket kedaluwarsa tidak dihitung: tidak akan dicetak lagi dan tidak tampil di halaman Belum Tercetak untuk ditutup
	if err := s.db.QueryRow("SELECT COUNT(*) FROM cetak_job WHERE klien_id=? AND status='antri' AND dibuat_at>?", kid, batasAktif()).Scan(&antri); err != nil {
		return nil, err
	}
	if antri > 0 {
		return nil, types.BadRequest(fmt.Sprintf("Masih ada %d tiket belum tercetak. Cetak atau tutup dulu di halaman Belum Tercetak, lalu coba lagi", antri))
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(b)
	if _, err := s.db.Exec("UPDATE klien SET mode_lokal=1, sinkron_token=?, sinkron_sisa=0, versi_master=versi_master+1 WHERE id=?",
		hashToken(token), kid); err != nil {
		return nil, err
	}
	utils.SetModeLokal(kid, true)
	// transaksi yang lolos pengecekan tepat sebelum dikunci diberi waktu tersimpan, supaya ikut tersalin sesudah ini
	time.Sleep(2 * time.Second)
	return &dto.SinkronToken{Token: token}, nil
}

func (s *SinkronCloud) VerifyToken(token string) (int64, bool) {
	if token == "" {
		return 0, false
	}
	var kid int64
	if s.db.QueryRow("SELECT id FROM klien WHERE sinkron_token=? AND mode_lokal=1", hashToken(token)).Scan(&kid) != nil {
		return 0, false
	}
	return kid, true
}

// Salin: seluruh data klien untuk mengisi database PC kasir yang baru didaftarkan, termasuk riwayat transaksi
// (saldo kasbon dan bill gantung dihitung dari sana).
// shortcut: semua dimuat ke memori sekaligus; cukup untuk riwayat ratusan ribu baris, pecah per tabel bila lebih.
func (s *SinkronCloud) Salin(kid int64) (*dto.SinkronData, error) {
	return s.ambil(kid, append(append([]string{}, tabelMaster...), config.TabelDesktop...))
}

// Master: data master bila versinya sudah berubah sejak versi yang dimiliki PC kasir.
func (s *SinkronCloud) Master(kid, versi int64) (*dto.SinkronData, error) {
	var kini int64
	if err := s.db.QueryRow("SELECT versi_master FROM klien WHERE id=?", kid).Scan(&kini); err != nil {
		return nil, err
	}
	if kini == versi {
		return &dto.SinkronData{Versi: kini}, nil
	}
	return s.ambil(kid, tabelMaster)
}

func (s *SinkronCloud) ambil(kid int64, tabel []string) (*dto.SinkronData, error) {
	tx, err := s.db.Begin() // satu snapshot untuk semua tabel
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := &dto.SinkronData{Tabel: map[string][]map[string]any{}}
	if err := tx.QueryRow("SELECT versi_master FROM klien WHERE id=?", kid).Scan(&out.Versi); err != nil {
		return nil, err
	}
	for _, t := range tabel {
		where := "klien_id=?"
		if t == "klien" {
			where = "id=?"
		}
		rows, err := tx.Query(fmt.Sprintf("SELECT * FROM `%s` WHERE %s", t, where), kid)
		if err != nil {
			return nil, err
		}
		if out.Tabel[t], err = barisDari(rows, t); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Dorong menerapkan perubahan dari PC kasir dalam satu transaksi. Aman dikirim ulang: baris dicari lewat (asal, lokal_id)
// atau id cloud, lalu ditimpa, jadi kiriman yang sama dua kali tidak membuat data dobel.
func (s *SinkronCloud) Dorong(kid int64, req dto.SinkronDorong) error {
	if len(req.Asal) != 36 {
		return types.BadRequest("Asal tidak valid")
	}
	if req.Alamat != "" {
		host, port, err := net.SplitHostPort(req.Alamat)
		if _, e := strconv.Atoi(port); err != nil || e != nil || net.ParseIP(host) == nil || len(req.Alamat) > 60 {
			return types.BadRequest("Alamat server lokal tidak valid")
		}
	}
	data := map[string]dto.SinkronTabel{}
	for _, d := range req.Data {
		if !slices.Contains(config.TabelDesktop, d.Tabel) && config.KolomDesktop[d.Tabel] == nil {
			return types.BadRequest("Tabel " + d.Tabel + " tidak boleh dikirim PC kasir")
		}
		data[d.Tabel] = d
	}
	err := utils.WithTx(s.db, func(tx *sql.Tx) error {
		a := &terapan{s: s, tx: tx, kid: kid, asal: req.Asal, batas: req.Batas, peta: map[string]map[int64]int64{}}
		// hapus dulu (anak lebih dulu): baris baru bisa memakai kunci unik baris yang dihapus, mis. closing tenant ulang
		for i := len(config.TabelDesktop) - 1; i >= 0; i-- {
			t := config.TabelDesktop[i]
			for _, id := range data[t].Hapus {
				if err := a.hapus(t, id); err != nil {
					return err
				}
			}
		}
		for _, t := range config.TabelDesktop {
			for _, row := range data[t].Ubah {
				if err := a.ubah(t, row); err != nil {
					return err
				}
			}
		}
		for t, kols := range config.KolomDesktop {
			for _, row := range data[t].Ubah {
				if err := a.ubahKolom(t, kols, row); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec("UPDATE klien SET alamat_lokal=?, sinkron_at=?, sinkron_sisa=? WHERE id=?", req.Alamat, time.Now(), max(req.Sisa, 0), kid)
		return err
	})
	if err == nil && len(req.Data) > 0 {
		s.hub.Publish(kid, "pesanan", "meja", "menu", "shift") // dashboard owner yang sedang terbuka ikut diperbarui
	}
	return err
}

// Alamat: alamat server lokal klien untuk tablet, dilaporkan PC kasir setiap sinkron.
func (s *SinkronCloud) Alamat(kid int64) (*dto.AlamatLokal, error) {
	var lokal bool
	var alamat string
	if err := s.db.QueryRow("SELECT mode_lokal, alamat_lokal FROM klien WHERE id=?", kid).Scan(&lokal, &alamat); err != nil {
		return nil, err
	}
	out := &dto.AlamatLokal{}
	if lokal && alamat != "" {
		out.Alamat = "http://" + alamat
	}
	return out, nil
}

type terapan struct {
	s     *SinkronCloud
	tx    *sql.Tx
	kid   int64
	asal  string
	batas map[string]int64
	peta  map[string]map[int64]int64 // tabel -> id desktop -> id cloud
}

// asli: baris yang disalin dari cloud saat PC didaftarkan, id-nya sudah id cloud.
func (a *terapan) asli(tabel string, id int64) bool { return id <= a.batas[tabel] }

func (a *terapan) catat(tabel string, lokal, cloud int64) {
	if a.peta[tabel] == nil {
		a.peta[tabel] = map[int64]int64{}
	}
	a.peta[tabel][lokal] = cloud
}

// idCloud: id cloud untuk id desktop; sql.ErrNoRows bila barisnya belum pernah terkirim.
func (a *terapan) idCloud(tabel string, lokal int64) (int64, error) {
	if id, ok := a.peta[tabel][lokal]; ok {
		return id, nil
	}
	var id int64
	var err error
	if a.asli(tabel, lokal) {
		err = a.tx.QueryRow(fmt.Sprintf("SELECT id FROM `%s` WHERE id=? AND klien_id=?", tabel), lokal, a.kid).Scan(&id)
	} else {
		err = a.tx.QueryRow(fmt.Sprintf("SELECT id FROM `%s` WHERE klien_id=? AND asal=? AND lokal_id=?", tabel), a.kid, a.asal, lokal).Scan(&id)
	}
	if err == nil {
		a.catat(tabel, lokal, id)
	}
	return id, err
}

func (a *terapan) hapus(tabel string, lokal int64) error {
	id, err := a.idCloud(tabel, lokal)
	if err == sql.ErrNoRows {
		return nil // dibuat lalu dihapus sebelum sempat terkirim
	}
	if err != nil {
		return err
	}
	_, err = a.tx.Exec(fmt.Sprintf("DELETE FROM `%s` WHERE id=? AND klien_id=?", tabel), id, a.kid)
	return err
}

func (a *terapan) ubah(tabel string, row map[string]any) error {
	lokal, ok := angka(row["id"])
	if !ok {
		return types.BadRequest("Baris " + tabel + " tanpa id")
	}
	ada, err := kolomTabel(a.s.db, tabel)
	if err != nil {
		return err
	}
	cols := kolomUrut(row, ada, "id", "klien_id", "asal", "lokal_id")
	vals := make([]any, len(cols))
	for i, c := range cols {
		vals[i] = row[c]
		induk, fk := fkSinkron[tabel][c]
		if !fk || row[c] == nil {
			continue
		}
		n, ok := angka(row[c])
		if !ok {
			return types.BadRequest(fmt.Sprintf("%s.%s tidak valid", tabel, c))
		}
		if vals[i], err = a.idCloud(induk, n); err == sql.ErrNoRows {
			return types.BadRequest(fmt.Sprintf("%s %d untuk %s belum ada di cloud", induk, n, tabel))
		} else if err != nil {
			return err
		}
	}
	set := make([]string, len(cols))
	for i, c := range cols {
		set[i] = fmt.Sprintf("`%s`=?", c)
	}
	if a.asli(tabel, lokal) {
		var x int
		if a.tx.QueryRow(fmt.Sprintf("SELECT 1 FROM `%s` WHERE id=? AND klien_id=?", tabel), lokal, a.kid).Scan(&x) == nil {
			_, err := a.tx.Exec(fmt.Sprintf("UPDATE `%s` SET %s WHERE id=? AND klien_id=?", tabel, strings.Join(set, ",")),
				append(vals, lokal, a.kid)...)
			a.catat(tabel, lokal, lokal)
			return err
		}
	}
	// asal & lokal_id ikut ditimpa: bila yang bentrok kunci unik lain (closing tenant yang sama), baris itu jadi milik kiriman ini
	ubah := make([]string, 0, len(cols)+2)
	for _, c := range append([]string{"asal", "lokal_id"}, cols...) {
		ubah = append(ubah, fmt.Sprintf("`%s`=VALUES(`%s`)", c, c))
	}
	semua := append([]string{"klien_id", "asal", "lokal_id"}, cols...)
	q := fmt.Sprintf("INSERT INTO `%s` (`%s`) VALUES (%s) ON DUPLICATE KEY UPDATE %s",
		tabel, strings.Join(semua, "`,`"), tanya(len(semua)), strings.Join(ubah, ","))
	if _, err := a.tx.Exec(q, append([]any{a.kid, a.asal, lokal}, vals...)...); err != nil {
		return err
	}
	var id int64
	if err := a.tx.QueryRow(fmt.Sprintf("SELECT id FROM `%s` WHERE klien_id=? AND asal=? AND lokal_id=?", tabel), a.kid, a.asal, lokal).Scan(&id); err != nil {
		return err
	}
	a.catat(tabel, lokal, id)
	return nil
}

// ubahKolom: kolom master milik PC kasir (stok, habis, tenant buka). Barisnya sendiri dibuat dan dihapus di cloud.
func (a *terapan) ubahKolom(tabel string, kols []string, row map[string]any) error {
	id, ok := angka(row["id"])
	if !ok {
		return types.BadRequest("Baris " + tabel + " tanpa id")
	}
	set := make([]string, 0, len(kols))
	vals := make([]any, 0, len(kols)+2)
	for _, c := range kols {
		if v, ada := row[c]; ada {
			set = append(set, fmt.Sprintf("`%s`=?", c))
			vals = append(vals, v)
		}
	}
	if len(set) == 0 {
		return nil
	}
	_, err := a.tx.Exec(fmt.Sprintf("UPDATE `%s` SET %s WHERE id=? AND klien_id=?", tabel, strings.Join(set, ",")), append(vals, id, a.kid)...)
	return err
}
