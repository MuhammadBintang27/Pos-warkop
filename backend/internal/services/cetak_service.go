package services

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"warkop/internal/config"
	"warkop/internal/dto"
	"warkop/internal/types"
	"warkop/internal/utils"
)

type CetakService struct {
	db   *sql.DB
	hub  *EventHub
	peng *PengaturanService

	mu       sync.Mutex
	terakhir map[int64]time.Time // ponytail: waktu poll stasiun terakhir disimpan di memori; hilang saat server restart dan tidak dibagi antar instance
}

const (
	jenisDapur   = "dapur"
	jenisBatal   = "batal"
	jenisTes     = "tes"
	jenisStruk   = "struk"
	jenisClosing = "closing"

	masaAktifJob        = 6 * time.Hour // tiket yang lebih lama tidak dicetak lagi supaya tidak keluar sebagai tiket basi
	macetSetelah        = 20 * time.Second
	stasiunHidupSetelah = 15 * time.Second
	kunciTokenStasiun   = "token_stasiun"
)

func NewCetakService(db *sql.DB, hub *EventHub, peng *PengaturanService) *CetakService {
	return &CetakService{db: db, hub: hub, peng: peng, terakhir: map[int64]time.Time{}}
}

func batasAktif() time.Time { return time.Now().Add(-masaAktifJob) }

// Antrekan membuat satu tugas cetak per tenant yang punya printer. Mengembalikan tenant mana yang sudah dijadwalkan,
// sehingga klien hanya mencetak sendiri untuk tenant yang belum punya printer. Tenant tanpa_tiket ikut ditandai
// tanpa dibuatkan tugas: pesanannya hanya masuk ke HP tenant, jadi klien juga tidak boleh memunculkan dialog cetak.
func (s *CetakService) Antrekan(tx *sql.Tx, kid int64, jenis string, t *dto.KirimResponse) (map[int64]bool, error) {
	antrean := map[int64]bool{}
	var urut []int64
	items := map[int64][]dto.TiketItem{}
	nama := map[int64]string{}
	for _, i := range t.Items {
		if _, ada := items[i.TenantID]; !ada {
			urut = append(urut, i.TenantID)
			nama[i.TenantID] = i.TenantNama
		}
		items[i.TenantID] = append(items[i.TenantID], dto.TiketItem{Qty: i.Qty, Nama: i.Nama, Opsi: i.Opsi, Catatan: i.Catatan})
	}

	for _, id := range urut {
		var printerID int64
		var lebarMM int
		var tanpaTiket bool
		err := tx.QueryRow(`SELECT t.tanpa_tiket,COALESCE(p.id,0),COALESCE(p.lebar_mm,0) FROM tenant t
			LEFT JOIN printer p ON p.id=t.printer_id AND p.aktif=1 WHERE t.id=? AND t.klien_id=?`, id, kid).Scan(&tanpaTiket, &printerID, &lebarMM)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if tanpaTiket {
			antrean[id] = true
			continue
		}
		if printerID == 0 {
			continue
		}
		judul := "BATAL"
		if jenis == jenisDapur {
			judul = "PESANAN BARU"
			if t.Tambahan[id] {
				judul = "PESANAN TAMBAHAN"
			}
		}
		if err := s.simpanJob(tx, kid, printerID, lebarMM, jenis, dto.TiketPayload{
			Judul: judul, Nomor: t.Nomor, MejaNama: t.MejaNama, AtasNama: t.AtasNama, Oleh: t.Oleh, Tenant: nama[id],
			Waktu: time.Now(), Items: items[id],
		}); err != nil {
			return nil, err
		}
		antrean[id] = true
	}
	return antrean, nil
}

// simpanJob menyimpan tiket (untuk riwayat) beserta perintah printer yang sudah siap kirim.
func (s *CetakService) simpanJob(tx *sql.Tx, kid, printerID int64, lebarMM int, jenis string, p dto.TiketPayload) error {
	return s.simpanData(tx, kid, printerID, jenis, p, escposTiket(p, lebarMM))
}

func (s *CetakService) simpanData(tx *sql.Tx, kid, printerID int64, jenis string, payload any, data []byte) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO cetak_job (klien_id,printer_id,jenis,payload,data,dibuat_at) VALUES (?,?,?,?,?,?)",
		kid, printerID, jenis, string(raw), data, time.Now())
	return err
}

// printerKasir mengembalikan printer struk: pilihan perangkat kasir (pilih>0) bila ada, kalau tidak setelan umum klien.
// ok=false bila belum diatur atau printernya sudah dihapus.
func (s *CetakService) printerKasir(kid, pilih int64) (usaha *dto.PengaturanRequest, printerID int64, lebarMM int, ok bool, err error) {
	if usaha, err = s.peng.Get(kid); err != nil {
		return
	}
	if pilih <= 0 {
		if usaha.PrinterKasirID == nil {
			return
		}
		pilih = *usaha.PrinterKasirID
	}
	err = s.db.QueryRow("SELECT id,lebar_mm FROM printer WHERE id=? AND klien_id=? AND aktif=1", pilih, kid).Scan(&printerID, &lebarMM)
	if err == sql.ErrNoRows {
		return usaha, 0, 0, false, nil
	}
	return usaha, printerID, lebarMM, err == nil, err
}

// gabungStruk menyatukan baris yang tercetak sama (nama, varian, harga). Catatan tidak dicetak di struk,
// jadi tidak ikut membedakan; dapur tetap menerima tiket per pengiriman.
func gabungStruk(items []dto.ItemResponse) []dto.StrukItem {
	var out []dto.StrukItem
	idx := map[string]int{}
	for _, i := range items {
		k := i.Nama + "|" + strconv.Itoa(i.Harga) + "|" + i.Opsi
		if n, ada := idx[k]; ada {
			out[n].Qty += i.Qty
			continue
		}
		idx[k] = len(out)
		out = append(out, dto.StrukItem{Qty: i.Qty, Nama: i.Nama, Opsi: i.Opsi, Harga: i.Harga})
	}
	return out
}

// CetakStruk mengantrekan struk pesanan lunas, atau bill tagihan untuk pesanan yang belum dibayar, ke printer kasir.
// Hasil false bila printer kasir belum diatur.
func (s *CetakService) CetakStruk(kid, pesananID, pilih int64) (bool, error) {
	usaha, printerID, lebarMM, ok, err := s.printerKasir(kid, pilih)
	if err != nil || !ok {
		return false, err
	}
	p, err := loadPesanan(s.db, kid, pesananID)
	if err != nil {
		return false, err
	}
	judul := "STRUK"
	switch p.Status {
	case types.StatusLunas:
	case types.StatusOpen, types.StatusGantung:
		judul = "BILL"
	default:
		return false, types.BadRequest("Pesanan yang dibatalkan tidak bisa dicetak")
	}
	payload := dto.StrukPayload{
		Judul: judul, MejaNama: p.MejaNama, Usaha: usaha.NamaUsaha, Alamat: usaha.Alamat, Footer: usaha.FooterStruk,
		ID: p.ID, AtasNama: p.AtasNama, Kasir: p.Kasir, Items: gabungStruk(p.Items),
		Subtotal: p.Subtotal, Diskon: p.Diskon, Total: p.Total,
	}
	payload.Waktu = time.Now() // bill tagihan: jam dicetak
	if p.LunasAt != nil {
		payload.Waktu = *p.LunasAt
	}
	for _, b := range p.Pembayaran {
		payload.Bayar = append(payload.Bayar, dto.StrukBayar{Metode: string(b.Metode), Pelanggan: b.Pelanggan, Diterima: b.Diterima, Kembalian: b.Kembalian})
	}
	err = utils.WithTx(s.db, func(tx *sql.Tx) error {
		return s.simpanData(tx, kid, printerID, jenisStruk, payload, escposStruk(payload, lebarMM, logoRaster(s.peng.BacaLogo(kid, usaha.Logo), lebarMM)))
	})
	if err != nil {
		return false, err
	}
	s.hub.Publish(kid, "cetak")
	return true, nil
}

// CetakClosing mengantrekan bill closing tenant. Isinya berasal dari layar closing owner; nama usaha diambil dari pengaturan.
// shortcut: angka tidak dihitung ulang di server; owner yang mengirim hanya bisa mencetak angka palsu di printernya sendiri.
func (s *CetakService) CetakClosing(kid, pilih int64, p dto.ClosingPayload) (bool, error) {
	usaha, printerID, lebarMM, ok, err := s.printerKasir(kid, pilih)
	if err != nil || !ok {
		return false, err
	}
	p.Judul, p.Usaha, p.MejaNama = "BILL CLOSING", usaha.NamaUsaha, ""
	err = utils.WithTx(s.db, func(tx *sql.Tx) error {
		return s.simpanData(tx, kid, printerID, jenisClosing, p, escposClosing(p, lebarMM))
	})
	if err != nil {
		return false, err
	}
	s.hub.Publish(kid, "cetak")
	return true, nil
}

func (s *CetakService) CetakRekapTenant(kid, pilih int64, p dto.RekapTenantPayload) (bool, error) {
	usaha, printerID, lebarMM, ok, err := s.printerKasir(kid, pilih)
	if err != nil || !ok {
		return false, err
	}
	p.Usaha = usaha.NamaUsaha
	err = utils.WithTx(s.db, func(tx *sql.Tx) error {
		return s.simpanData(tx, kid, printerID, jenisClosing, p, escposRekapTenant(p, lebarMM))
	})
	if err != nil {
		return false, err
	}
	s.hub.Publish(kid, "cetak")
	return true, nil
}

func (s *CetakService) CetakShift(kid, id, pilih int64) (bool, error) {
	usaha, printerID, lebarMM, ok, err := s.printerKasir(kid, pilih)
	if err != nil || !ok {
		return false, err
	}
	d, err := detailShift(s.db, kid, id)
	if err != nil {
		return false, err
	}
	err = utils.WithTx(s.db, func(tx *sql.Tx) error {
		return s.simpanData(tx, kid, printerID, jenisClosing, d, escposShift(usaha.NamaUsaha, d, lebarMM))
	})
	if err != nil {
		return false, err
	}
	s.hub.Publish(kid, "cetak")
	return true, nil
}

// ---- printer (owner) ----

func (s *CetakService) ListPrinter(kid int64) ([]dto.PrinterResponse, error) {
	rows, err := s.db.Query(`SELECT p.id,p.nama,p.ip,p.port,p.lebar_mm,
		(SELECT COUNT(*) FROM cetak_job j WHERE j.printer_id=p.id AND j.status='antri' AND j.dibuat_at>?)
		FROM printer p WHERE p.klien_id=? AND p.aktif=1 ORDER BY p.id`, batasAktif(), kid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dto.PrinterResponse{}
	for rows.Next() {
		var p dto.PrinterResponse
		if err := rows.Scan(&p.ID, &p.Nama, &p.IP, &p.Port, &p.LebarMM, &p.Antri); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *CetakService) CreatePrinter(kid int64, req dto.PrinterRequest) error {
	_, err := s.db.Exec("INSERT INTO printer (klien_id,nama,ip,port,lebar_mm) VALUES (?,?,?,?,?)", kid, req.Nama, req.IP, req.Port, req.LebarMM)
	return err
}

func (s *CetakService) UpdatePrinter(kid, id int64, req dto.PrinterRequest) error {
	if _, err := s.db.Exec("UPDATE printer SET nama=?, ip=?, port=?, lebar_mm=? WHERE id=? AND klien_id=? AND aktif=1", req.Nama, req.IP, req.Port, req.LebarMM, id, kid); err != nil {
		return err
	}
	var ada int
	if s.db.QueryRow("SELECT 1 FROM printer WHERE id=? AND klien_id=? AND aktif=1", id, kid).Scan(&ada) != nil {
		return types.NotFound("Printer")
	}
	return nil
}

func (s *CetakService) DeletePrinter(kid, id int64) error {
	res, err := s.db.Exec("UPDATE printer SET aktif=0 WHERE id=? AND klien_id=? AND aktif=1", id, kid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return types.NotFound("Printer")
	}
	_, err = s.db.Exec("UPDATE tenant SET printer_id=NULL WHERE klien_id=? AND printer_id=?", kid, id)
	return err
}

// Tes mengantrekan tiket percobaan; berhasil bila tercetak, artinya seluruh jalur (server, stasiun, printer) sudah benar.
func (s *CetakService) Tes(kid, id int64) error {
	var nama string
	var lebarMM int
	if s.db.QueryRow("SELECT nama,lebar_mm FROM printer WHERE id=? AND klien_id=? AND aktif=1", id, kid).Scan(&nama, &lebarMM) != nil {
		return types.NotFound("Printer")
	}
	return utils.WithTx(s.db, func(tx *sql.Tx) error {
		return s.simpanJob(tx, kid, id, lebarMM, jenisTes, dto.TiketPayload{
			Judul: "TES CETAK", MejaNama: "-", Tenant: nama, Waktu: time.Now(),
			Items: []dto.TiketItem{{Qty: 1, Nama: "Printer terhubung"}},
		})
	})
}

// ---- token stasiun ----

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// BuatToken membuat token baru (yang lama tidak berlaku lagi). Token hanya ditampilkan sekali; di database disimpan hash-nya.
func (s *CetakService) BuatToken(kid int64) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	_, err := s.db.Exec(`INSERT INTO pengaturan (klien_id,kunci,nilai) VALUES (?,?,?) ON DUPLICATE KEY UPDATE nilai=VALUES(nilai)`,
		kid, kunciTokenStasiun, hashToken(token))
	return token, err
}

// VerifyToken mengembalikan klien pemilik token stasiun; token disimpan sebagai hash sehingga pencarian langsung memakai hash.
func (s *CetakService) VerifyToken(token string) (int64, bool) {
	if token == "" {
		return 0, false
	}
	var kid int64
	// server lokal: stasiun di PC yang sama memakai token dari aplikasi desktop; DB lokal hanya berisi satu klien
	if lokal := config.Get().StasiunToken; lokal != "" && subtle.ConstantTimeCompare([]byte(token), []byte(lokal)) == 1 {
		return kid, s.db.QueryRow("SELECT id FROM klien ORDER BY id LIMIT 1").Scan(&kid) == nil
	}
	if s.db.QueryRow("SELECT klien_id FROM pengaturan WHERE kunci=? AND nilai=?", kunciTokenStasiun, hashToken(token)).Scan(&kid) != nil {
		return 0, false
	}
	return kid, true
}

// ---- dipakai stasiun cetak ----

func (s *CetakService) AmbilJob(kid int64) ([]dto.StasiunJob, error) {
	s.mu.Lock()
	s.terakhir[kid] = time.Now()
	s.mu.Unlock()

	rows, err := s.db.Query(`SELECT j.id,j.jenis,p.ip,p.port,p.lebar_mm,j.payload,j.data FROM cetak_job j JOIN printer p ON p.id=j.printer_id
		WHERE j.klien_id=? AND j.status='antri' AND j.dibuat_at>? ORDER BY j.id LIMIT 20`, kid, batasAktif())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dto.StasiunJob{}
	for rows.Next() {
		var j dto.StasiunJob
		var payload string
		if err := rows.Scan(&j.ID, &j.Jenis, &j.IP, &j.Port, &j.LebarMM, &payload, &j.Data); err != nil {
			return nil, err
		}
		j.Payload = json.RawMessage(payload)
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *CetakService) Selesai(kid, id int64) error {
	if _, err := s.db.Exec("UPDATE cetak_job SET status='selesai', selesai_at=? WHERE id=? AND klien_id=? AND status='antri'", time.Now(), id, kid); err != nil {
		return err
	}
	s.hub.Publish(kid, "cetak")
	return nil
}

func (s *CetakService) Gagal(kid, id int64, galat string) error {
	if _, err := s.db.Exec("UPDATE cetak_job SET percobaan=percobaan+1, galat=? WHERE id=? AND klien_id=? AND status='antri'", galat, id, kid); err != nil {
		return err
	}
	// kabari layar hanya di kegagalan pertama; stasiun mencoba ulang tiap 15 detik dan tidak perlu memicu muat ulang tiap kali
	var n int
	if s.db.QueryRow("SELECT percobaan FROM cetak_job WHERE id=? AND klien_id=?", id, kid).Scan(&n) == nil && n == 1 {
		s.hub.Publish(kid, "cetak")
	}
	return nil
}

// ---- tampilan owner dan kasir ----

// maksRiwayatCetak membatasi satu tampilan; rentang yang lebih ramai perlu dipersempit dengan filter.
const maksRiwayatCetak = 1000

// Riwayat: tiket cetak dalam rentang tanggal (default hari ini), terbaru dulu, dengan filter jenis/printer/status/cari.
func (s *CetakService) Riwayat(kid int64, q dto.CetakRiwayatQuery) ([]dto.CetakJob, error) {
	from, to, err := parseRange(q.Dari, q.Sampai, time.Now())
	if err != nil {
		return nil, err
	}
	batas := batasAktif()
	where := "WHERE j.klien_id=? AND j.dibuat_at>=? AND j.dibuat_at<?"
	args := []any{kid, from, to}
	if q.Jenis != "" {
		where += " AND j.jenis=?"
		args = append(args, q.Jenis)
	}
	if q.Printer > 0 {
		where += " AND j.printer_id=?"
		args = append(args, q.Printer)
	}
	// status turunan, sama dengan yang ditampilkan di bawah
	switch q.Status {
	case "selesai":
		where += " AND j.status='selesai' AND j.diabaikan_oleh IS NULL"
	case "diabaikan":
		where += " AND j.diabaikan_oleh IS NOT NULL"
	case "antri":
		where += " AND j.status='antri' AND j.dibuat_at>=?"
		args = append(args, batas)
	case "kedaluwarsa":
		where += " AND j.status='antri' AND j.dibuat_at<?"
		args = append(args, batas)
	case "galat": // pernah gagal dicoba, apa pun hasil akhirnya
		where += " AND j.galat<>''"
	}
	if term := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q.Q), "#")); term != "" {
		like := "%" + term + "%"
		where += ` AND (JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.mejaNama')) LIKE ? OR JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.atasNama')) LIKE ?
			OR JSON_UNQUOTE(JSON_EXTRACT(j.payload,'$.tenant')) LIKE ? OR CAST(JSON_EXTRACT(j.payload,'$.id') AS CHAR)=?)`
		args = append(args, like, like, like, term)
	}
	rows, err := s.db.Query(`SELECT j.id,p.nama,j.jenis,j.payload,j.status,j.percobaan,j.galat,j.dibuat_at,j.selesai_at,j.diabaikan_oleh
		FROM cetak_job j JOIN printer p ON p.id=j.printer_id `+where+` ORDER BY j.id DESC LIMIT `+strconv.Itoa(maksRiwayatCetak), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dto.CetakJob{}
	for rows.Next() {
		var j dto.CetakJob
		var payload string
		var diabaikan sql.NullString
		if err := rows.Scan(&j.ID, &j.Printer, &j.Jenis, &payload, &j.Status, &j.Percobaan, &j.Galat, &j.DibuatAt, &j.SelesaiAt, &diabaikan); err != nil {
			return nil, err
		}
		if diabaikan.Valid {
			j.Status, j.Galat = "diabaikan", "Diabaikan oleh "+diabaikan.String
		}
		var p struct {
			dto.TiketPayload
			ID int64 `json:"id"` // hanya di payload struk/bill
		}
		if json.Unmarshal([]byte(payload), &p) == nil {
			j.Judul, j.Tenant, j.MejaNama, j.AtasNama, j.Bill = p.Judul, p.Tenant, p.MejaNama, p.AtasNama, p.ID
		}
		if j.Status == "antri" && j.DibuatAt.Before(batas) {
			j.Status = "kedaluwarsa"
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// Ulang membuat salinan tugas cetak sebagai tugas baru (yang lama tetap tercatat), dikirim ke printer yang
// berlaku sekarang: printer tenant/kasir bisa sudah diganti sejak tiket dibuat.
func (s *CetakService) Ulang(kid, id int64) error {
	var printerID int64
	var jenis, payload string
	var data []byte
	err := s.db.QueryRow("SELECT printer_id,jenis,payload,data FROM cetak_job WHERE id=? AND klien_id=?", id, kid).Scan(&printerID, &jenis, &payload, &data)
	if err == sql.ErrNoRows {
		return types.NotFound("Tugas cetak")
	}
	if err != nil {
		return err
	}
	var lebarMM int
	switch jenis {
	case jenisDapur, jenisBatal:
		var p dto.TiketPayload
		// shortcut: tenant dicari dari nama di payload karena cetak_job tidak menyimpan tenant_id; tidak ketemu → tetap printer lama
		if json.Unmarshal([]byte(payload), &p) == nil &&
			s.db.QueryRow("SELECT p.id,p.lebar_mm FROM tenant t JOIN printer p ON p.id=t.printer_id AND p.aktif=1 WHERE t.nama=? AND t.klien_id=? AND t.aktif=1 LIMIT 1", p.Tenant, kid).Scan(&printerID, &lebarMM) == nil {
			data = escposTiket(p, lebarMM)
		}
	case jenisStruk, jenisClosing:
		usaha, pid, lebar, ok, err := s.printerKasir(kid, 0)
		if err != nil {
			return err
		}
		if ok {
			printerID = pid
			var p dto.StrukPayload
			// closing punya beberapa format dengan jenis yang sama, jadi bytenya dipakai apa adanya
			if jenis == jenisStruk && json.Unmarshal([]byte(payload), &p) == nil {
				data = escposStruk(p, lebar, logoRaster(s.peng.BacaLogo(kid, usaha.Logo), lebar))
			}
		}
	}
	if _, err := s.db.Exec("INSERT INTO cetak_job (klien_id,printer_id,jenis,payload,data,dibuat_at) VALUES (?,?,?,?,?,?)",
		kid, printerID, jenis, payload, data, time.Now()); err != nil {
		return err
	}
	s.hub.Publish(kid, "cetak")
	return nil
}

// Abaikan menutup tiket macet tanpa mencetaknya (misal sudah dicetak lewat browser atau disampaikan lisan),
// supaya tidak keluar belakangan saat printer menyala lagi. Tercatat siapa yang mengabaikan.
func (s *CetakService) Abaikan(kid, id int64, oleh string) error {
	res, err := s.db.Exec("UPDATE cetak_job SET status='selesai', selesai_at=?, diabaikan_oleh=? WHERE id=? AND klien_id=? AND status='antri'",
		time.Now(), oleh, id, kid)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return types.NotFound("Tiket yang belum tercetak")
	}
	s.hub.Publish(kid, "cetak")
	return nil
}

const maksDaftarMacet = 50

func (s *CetakService) Status(kid int64) (*dto.CetakStatus, error) {
	st := dto.CetakStatus{Daftar: []dto.CetakMacet{}}
	batasMacet := time.Now().Add(-macetSetelah)
	// tiket yang sudah gagal dicoba langsung dihitung macet, tanpa menunggu batas waktu
	if err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(dibuat_at<? OR galat<>''),0) FROM cetak_job WHERE klien_id=? AND status='antri' AND dibuat_at>?`,
		batasMacet, kid, batasAktif()).Scan(&st.Antri, &st.Macet); err != nil {
		return nil, err
	}
	if st.Macet > 0 {
		rows, err := s.db.Query(`SELECT j.id,j.jenis,p.nama,j.payload,j.percobaan,j.galat,j.dibuat_at FROM cetak_job j JOIN printer p ON p.id=j.printer_id
			WHERE j.klien_id=? AND j.status='antri' AND j.dibuat_at>? AND (j.dibuat_at<? OR j.galat<>'') ORDER BY j.id LIMIT ?`, kid, batasAktif(), batasMacet, maksDaftarMacet)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var m dto.CetakMacet
			var payload string
			if err := rows.Scan(&m.ID, &m.Jenis, &m.Printer, &payload, &m.Percobaan, &m.Galat, &m.DibuatAt); err != nil {
				return nil, err
			}
			var p dto.TiketPayload
			if json.Unmarshal([]byte(payload), &p) == nil {
				m.Judul, m.Tenant, m.MejaNama = p.Judul, p.Tenant, p.MejaNama
			}
			// hanya tiket dapur/batal yang bisa dicetak ulang di browser; struk dicetak lagi dari dialog struk
			if m.Jenis == jenisDapur || m.Jenis == jenisBatal {
				m.Payload = json.RawMessage(payload)
			}
			st.Daftar = append(st.Daftar, m)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	st.StasiunAktif = time.Since(s.terakhir[kid]) < stasiunHidupSetelah
	s.mu.Unlock()
	return &st, nil
}
