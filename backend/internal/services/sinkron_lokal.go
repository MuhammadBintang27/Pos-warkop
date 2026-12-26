package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"warkop/internal/config"
	"warkop/internal/dto"
	"warkop/internal/types"
	"warkop/internal/utils"

	"github.com/rs/zerolog/log"
)

const (
	jedaSinkron = 15 * time.Second
	batasKirim  = 500 // perubahan per kiriman, supaya badan permintaan tetap di bawah batas 4 MB server
)

// SinkronLokal: sisi PC kasir. Transaksi dicatat di sini dulu (trigger mengisi outbox), lalu dikirim ke cloud setiap ada
// internet; perubahan master di cloud ditarik ke sini. Gagal di tengah jalan aman: outbox baru dihapus setelah cloud
// menerima, dan kiriman ulang ditimpa (bukan ditambah) di cloud.
type SinkronLokal struct {
	db        *sql.DB
	hub       *EventHub
	klien     *KlienService
	cloud     string
	uploadDir string
	port      string
	http      *http.Client

	mu          sync.Mutex // satu daftar/sinkron pada satu waktu
	st          sync.Mutex
	terakhir    *time.Time
	galat       string
	riwayat     []dto.RiwayatSinkron // terbaru dulu, untuk halaman pemantauan
	aksesDimuat time.Time
}

const batasRiwayat = 30

func NewSinkronLokal(db *sql.DB, hub *EventHub, klien *KlienService, cfg *config.Config) *SinkronLokal {
	return &SinkronLokal{db: db, hub: hub, klien: klien, cloud: cfg.CloudURL, uploadDir: cfg.UploadDir, port: cfg.Port,
		http: &http.Client{Timeout: 5 * time.Minute}}
}

type kredensial struct {
	token, asal string
	batas       map[string]int64
	versi       int64
}

func (s *SinkronLokal) kredensial() (*kredensial, error) {
	var k kredensial
	var batas string
	err := s.db.QueryRow("SELECT token,asal,batas,versi_master FROM sinkron WHERE id=1").Scan(&k.token, &k.asal, &batas, &k.versi)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(batas), &k.batas); err != nil {
		return nil, err
	}
	return &k, nil
}

// Status sinkron. lengkap: ditambah perangkat yang tersambung, printer, dan riwayat sinkron (halaman pemantauan PC kasir).
func (s *SinkronLokal) Status(lengkap bool) (*dto.StatusLokal, error) {
	out := &dto.StatusLokal{Alamat: s.alamat()}
	if out.Alamat != "" {
		out.Alamat = "http://" + out.Alamat
	}
	if err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM klien), EXISTS(SELECT 1 FROM sinkron),
		EXISTS(SELECT 1 FROM sinkron WHERE token=''), (SELECT COUNT(*) FROM outbox)`).
		Scan(&out.Siap, &out.Terdaftar, &out.Dilepas, &out.Antrean); err != nil {
		return nil, err
	}
	s.st.Lock()
	out.Terakhir, out.Galat = s.terakhir, s.galat
	if lengkap {
		out.Riwayat = append([]dto.RiwayatSinkron{}, s.riwayat...)
	}
	s.st.Unlock()
	if !lengkap {
		return out, nil
	}
	out.Perangkat = utils.DaftarPerangkat(10 * time.Minute)
	var err error
	out.Printer, err = s.printer()
	return out, err
}

// printer: printer aktif beserta tiket yang masih antre. Terjangkau dicek dengan membuka koneksi lalu menutupnya
// tanpa mengirim data, jadi printer tidak mencetak apa pun.
func (s *SinkronLokal) printer() ([]dto.PrinterLokal, error) {
	rows, err := s.db.Query(`SELECT p.nama,p.ip,p.port,
		(SELECT COUNT(*) FROM cetak_job j WHERE j.printer_id=p.id AND j.status='antri'),
		COALESCE((SELECT j.galat FROM cetak_job j WHERE j.printer_id=p.id AND j.status='antri' ORDER BY j.id DESC LIMIT 1),'')
		FROM printer p WHERE p.aktif=1 ORDER BY p.nama`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dto.PrinterLokal{}
	for rows.Next() {
		var p dto.PrinterLokal
		var ip string
		var port int
		if err := rows.Scan(&p.Nama, &ip, &port, &p.Antri, &p.Galat); err != nil {
			return nil, err
		}
		p.Alamat = net.JoinHostPort(ip, fmt.Sprint(port))
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(p *dto.PrinterLokal) {
			defer wg.Done()
			if c, err := net.DialTimeout("tcp", p.Alamat, time.Second); err == nil {
				c.Close()
				p.Terjangkau = true
			}
		}(&out[i])
	}
	wg.Wait()
	return out, nil
}

// Daftar menyambungkan PC ini ke cloud dengan akun owner, lalu menyalin seluruh data usaha ke database PC ini.
func (s *SinkronLokal) Daftar(req dto.LoginRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cloud == "" {
		return types.BadRequest("Alamat cloud belum diatur di aplikasi desktop")
	}
	var ada bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM klien)").Scan(&ada); err != nil {
		return err
	}
	if ada { // data lama tidak boleh tercampur dengan salinan cloud yang id-nya sama
		return types.BadRequest("Database PC ini sudah berisi data usaha. Hapus folder data aplikasi bila ingin mendaftar ulang")
	}
	var tok dto.SinkronToken
	if err := s.panggil(http.MethodPost, "/api/sinkron/daftar", "", req, &tok); err != nil {
		return err
	}
	var data dto.SinkronData
	if err := s.panggil(http.MethodGet, "/api/sinkron/salin", tok.Token, nil, &data); err != nil {
		return err
	}
	batas := map[string]int64{}
	for _, t := range config.TabelDesktop {
		for _, row := range data.Tabel[t] {
			if id, ok := angka(row["id"]); ok && id > batas[t] {
				batas[t] = id
			}
		}
	}
	rawBatas, err := json.Marshal(batas)
	if err != nil {
		return err
	}
	urutan := append(append([]string{}, tabelMaster...), config.TabelDesktop...)
	if err := s.terapkan(data.Tabel, urutan, nil, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO sinkron (id,token,asal,batas,versi_master) VALUES (1,?,?,?,?)",
			tok.Token, uuidAcak(), string(rawBatas), data.Versi)
		return err
	}); err != nil {
		return err
	}
	s.unduhLogo()
	return s.klien.MuatAkses()
}

// Jalan: putaran sinkron di latar belakang selama server lokal hidup.
func (s *SinkronLokal) Jalan() {
	for {
		s.sekali()
		time.Sleep(jedaSinkron)
	}
}

func (s *SinkronLokal) sekali() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// langganan yang habis saat PC tidak pernah online tetap terkunci tepat waktu
	if time.Since(s.aksesDimuat) > time.Hour {
		if err := s.klien.MuatAkses(); err != nil {
			log.Error().Err(err).Msg("muat akses gagal")
		}
		s.aksesDimuat = time.Now()
	}
	k, err := s.kredensial()
	if k == nil { // belum didaftarkan ke cloud: server lokal tetap jalan sendiri
		if err != nil {
			s.catatHasil(0, false, err)
		}
		return
	}
	if k.token == "" { // sudah dilepas sebelumnya (token dikosongkan lepas): cloud tidak perlu dipanggil lagi
		s.tandaiLepas()
		s.catatHasil(0, false, errors.New(pesanDilepas))
		return
	}
	kirim, err := s.dorong(k) // transaksi dulu: itu yang ditunggu laporan owner
	tarik := false
	if err == nil {
		tarik, err = s.tarik(k)
	}
	if he, ok := utils.AsHTTPError(err); ok && he.Status == http.StatusUnauthorized {
		s.lepas()
		err = errors.New(pesanDilepas)
	}
	s.catatHasil(kirim, tarik, err)
}

// pesanDilepas: tampil saat login di PC kasir lama dan di halaman pemantauannya.
const pesanDilepas = "PC kasir ini sudah tidak dipakai: usaha dipindah ke PC kasir lain atau kembali ke mode online. " +
	"Pakai PC kasir yang baru atau aplikasi online"

// lepas mengunci PC ini setelah cloud mencabut tokennya (usaha dikembalikan ke mode online, atau PC lain didaftarkan).
// Transaksi di sini tidak akan pernah sampai ke cloud lagi, jadi lebih baik ditolak daripada diam-diam tertinggal.
// Token dikosongkan sebagai tanda, supaya alasannya tetap tampil setelah PC dinyalakan ulang.
func (s *SinkronLokal) lepas() {
	if _, err := s.db.Exec("UPDATE klien SET aktif=0"); err != nil {
		log.Error().Err(err).Msg("PC kasir gagal dikunci")
		return
	}
	if _, err := s.db.Exec("UPDATE sinkron SET token='' WHERE id=1"); err != nil {
		log.Error().Err(err).Msg("tanda PC dilepas gagal disimpan")
	}
	if err := s.klien.MuatAkses(); err != nil {
		log.Error().Err(err).Msg("muat akses gagal")
	}
	s.tandaiLepas()
}

func (s *SinkronLokal) tandaiLepas() {
	var kid int64
	if s.db.QueryRow("SELECT id FROM klien LIMIT 1").Scan(&kid) == nil {
		utils.SetPesanNonaktif(kid, pesanDilepas)
	}
}

// catatHasil menyimpan status dan riwayat. Riwayat hanya mencatat yang berarti: ada data berpindah, atau galat baru
// (galat yang sama berulang tiap 15 detik selama internet mati cukup tercatat sekali).
func (s *SinkronLokal) catatHasil(kirim int, tarik bool, err error) {
	s.st.Lock()
	defer s.st.Unlock()
	now := time.Now()
	r := dto.RiwayatSinkron{Waktu: now, Kirim: kirim, Tarik: tarik}
	if err != nil {
		r.Galat = err.Error()
		s.galat = r.Galat
	} else {
		s.terakhir, s.galat = &now, ""
	}
	ulang := err != nil && len(s.riwayat) > 0 && s.riwayat[0].Galat == r.Galat
	if (kirim > 0 || tarik || err != nil) && !ulang {
		s.riwayat = append([]dto.RiwayatSinkron{r}, s.riwayat...)
		s.riwayat = s.riwayat[:min(len(s.riwayat), batasRiwayat)]
	}
}

// dorong mengirim isi outbox ke cloud sampai habis dan mengembalikan jumlah perubahan yang terkirim.
// Satu (tabel, id) cukup dikirim sekali dengan isi terbarunya.
func (s *SinkronLokal) dorong(k *kredensial) (terkirim int, err error) {
	for {
		rows, err := s.db.Query("SELECT id,tabel,baris_id,hapus FROM outbox ORDER BY id LIMIT ?", batasKirim)
		if err != nil {
			return terkirim, err
		}
		var akhir int64
		n := 0
		ubah := map[string]map[int64]bool{} // tabel -> id -> dihapus
		for rows.Next() {
			var tabel string
			var id int64
			var hapus bool
			if err := rows.Scan(&akhir, &tabel, &id, &hapus); err != nil {
				rows.Close()
				return terkirim, err
			}
			if ubah[tabel] == nil {
				ubah[tabel] = map[int64]bool{}
			}
			ubah[tabel][id] = hapus
			n++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return terkirim, err
		}
		var total int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM outbox").Scan(&total); err != nil {
			return terkirim, err
		}
		req := dto.SinkronDorong{Asal: k.asal, Alamat: s.alamat(), Batas: k.batas, Sisa: total - n}
		data := map[string]*dto.SinkronTabel{}
		// induk yang ditunjuk isi terbaru baris ikut dikirim: outbox-nya bisa jauh di belakang kiriman ini (mis. item lama
		// dipindah ke bill hasil pisah), dan tanpa itu cloud menolak kiriman yang sama selamanya
		for antri := ubah; len(antri) > 0; {
			lanjut := map[string]map[int64]bool{}
			for tabel, ids := range antri {
				d, err := s.isiTabel(tabel, ids)
				if err != nil {
					return terkirim, err
				}
				if data[tabel] == nil {
					data[tabel] = &dto.SinkronTabel{Tabel: tabel}
				}
				data[tabel].Ubah = append(data[tabel].Ubah, d.Ubah...)
				data[tabel].Hapus = append(data[tabel].Hapus, d.Hapus...)
				tambahInduk(tabel, d.Ubah, k.batas, ubah, lanjut)
			}
			antri = lanjut
		}
		for _, d := range data {
			req.Data = append(req.Data, *d)
		}
		if err := s.panggil(http.MethodPost, "/api/sinkron/dorong", k.token, req, nil); err != nil {
			return terkirim, err
		}
		if n == 0 {
			return terkirim, nil
		}
		if _, err := s.db.Exec("DELETE FROM outbox WHERE id<=?", akhir); err != nil {
			return terkirim, err
		}
		terkirim += n
		if n < batasKirim {
			return terkirim, nil
		}
	}
}

// tambahInduk mencatat ke sudah dan baru induk baris (fkSinkron) yang belum ikut kiriman. Induk salinan awal
// (id <= batas) sudah pasti ada di cloud.
func tambahInduk(tabel string, rows []map[string]any, batas map[string]int64, sudah, baru map[string]map[int64]bool) {
	for _, row := range rows {
		for kol, induk := range fkSinkron[tabel] {
			id, ok := angka(row[kol])
			if !ok || id <= batas[induk] {
				continue
			}
			if _, ada := sudah[induk][id]; ada {
				continue
			}
			for _, m := range []map[string]map[int64]bool{sudah, baru} {
				if m[induk] == nil {
					m[induk] = map[int64]bool{}
				}
				m[induk][id] = false
			}
		}
	}
}

// isiTabel: isi terbaru baris yang berubah; baris yang sudah tidak ada dikirim sebagai hapus.
func (s *SinkronLokal) isiTabel(tabel string, ids map[int64]bool) (dto.SinkronTabel, error) {
	out := dto.SinkronTabel{Tabel: tabel}
	if _, err := kolomTabel(s.db, tabel); err != nil { // nama tabel dari outbox masuk ke SQL: pastikan memang tabel
		return out, err
	}
	var cari []any
	for id, hapus := range ids {
		if hapus {
			out.Hapus = append(out.Hapus, id)
		} else {
			cari = append(cari, id)
		}
	}
	if len(cari) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(fmt.Sprintf("SELECT * FROM `%s` WHERE id IN (%s)", tabel, tanya(len(cari))), cari...)
	if err != nil {
		return out, err
	}
	if out.Ubah, err = barisDari(rows, tabel); err != nil {
		return out, err
	}
	if config.KolomDesktop[tabel] != nil {
		return out, nil
	}
	masih := map[int64]bool{}
	for _, row := range out.Ubah {
		id, _ := angka(row["id"])
		masih[id] = true
	}
	for _, id := range cari {
		if !masih[id.(int64)] {
			out.Hapus = append(out.Hapus, id.(int64))
		}
	}
	return out, nil
}

// tarik mengambil master terbaru bila versinya di cloud sudah berubah; true bila ada yang ditarik.
func (s *SinkronLokal) tarik(k *kredensial) (bool, error) {
	var data dto.SinkronData
	if err := s.panggil(http.MethodGet, fmt.Sprintf("/api/sinkron/master?versi=%d", k.versi), k.token, nil, &data); err != nil {
		return false, err
	}
	if data.Tabel == nil {
		return false, nil
	}
	if err := s.terapkan(data.Tabel, tabelMaster, config.KolomDesktop, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE sinkron SET versi_master=? WHERE id=1", data.Versi)
		return err
	}); err != nil {
		return false, err
	}
	s.unduhLogo()
	if err := s.klien.MuatAkses(); err != nil {
		return true, err
	}
	var kid int64
	if s.db.QueryRow("SELECT id FROM klien LIMIT 1").Scan(&kid) == nil {
		s.hub.Publish(kid, "menu", "meja", "pengaturan", "pesanan")
	}
	return true, nil
}

// terapkan menulis data dari cloud dalam satu transaksi. Trigger outbox dimatikan lewat @sinkron_tarik supaya tidak
// dikirim balik. lewati: kolom milik PC kasir yang tidak ditimpa (nil saat salin awal). Saat tarik master, baris yang
// sudah dihapus di cloud ikut dihapus; yang masih dipakai transaksi di PC ini ditolak FK dan dibiarkan.
func (s *SinkronLokal) terapkan(tabel map[string][]map[string]any, urutan []string, lewati map[string][]string, setelah func(*sql.Tx) error) error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=0, @sinkron_tarik=1"); err != nil {
		return err
	}
	// koneksi kembali ke pool: variabel sesinya wajib dikembalikan, kalau tidak trigger mati untuk transaksi kasir
	defer conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=1, @sinkron_tarik=NULL")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range urutan {
		ada, err := kolomTabel(s.db, t)
		if err != nil {
			return err
		}
		for _, row := range tabel[t] {
			if err := tulisBaris(tx, t, row, ada, lewati[t]); err != nil {
				return fmt.Errorf("tulis %s: %w", t, err)
			}
		}
	}
	if lewati != nil {
		if _, err := tx.Exec("SET FOREIGN_KEY_CHECKS=1"); err != nil {
			return err
		}
		for i := len(urutan) - 1; i >= 0; i-- {
			if t := urutan[i]; t != "klien" && t != "pengaturan" {
				hapusYangHilang(tx, t, tabel[t])
			}
		}
	}
	if err := setelah(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func hapusYangHilang(tx *sql.Tx, tabel string, baris []map[string]any) {
	ada := map[int64]bool{}
	for _, row := range baris {
		id, _ := angka(row["id"])
		ada[id] = true
	}
	rows, err := tx.Query(fmt.Sprintf("SELECT id FROM `%s`", tabel))
	if err != nil {
		return
	}
	var hilang []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil && !ada[id] {
			hilang = append(hilang, id)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return
	}
	for _, id := range hilang {
		_, _ = tx.Exec(fmt.Sprintf("DELETE FROM `%s` WHERE id=?", tabel), id) // FK menolak bila masih dipakai: dibiarkan
	}
}

// unduhLogo menyalin file logo dari cloud; struk yang dicetak saat offline tetap berlogo.
func (s *SinkronLokal) unduhLogo() {
	var raw string
	if s.db.QueryRow("SELECT nilai FROM pengaturan WHERE kunci=?", kunciTampilan).Scan(&raw) != nil {
		return
	}
	var p struct {
		Logo string `json:"logo"`
	}
	if json.Unmarshal([]byte(raw), &p) != nil || !strings.HasPrefix(p.Logo, "/uploads/") {
		return
	}
	nama := strings.TrimPrefix(p.Logo, "/uploads/")
	berkas := filepath.Join(s.uploadDir, nama)
	if nama != filepath.Base(nama) {
		return
	}
	if _, err := os.Stat(berkas); err == nil {
		return
	}
	res, err := s.http.Get(s.cloud + p.Logo)
	if err != nil {
		log.Warn().Err(err).Msg("logo gagal diunduh")
		return
	}
	defer res.Body.Close()
	isi, err := io.ReadAll(io.LimitReader(res.Body, MaksLogo+1))
	if err != nil || res.StatusCode != http.StatusOK || len(isi) > MaksLogo {
		log.Warn().Int("status", res.StatusCode).Msg("logo gagal diunduh")
		return
	}
	if err := os.MkdirAll(s.uploadDir, 0o755); err == nil {
		_ = os.WriteFile(berkas, isi, 0o644)
	}
}

// panggil memanggil API cloud. Galat dari cloud diteruskan dengan pesan dan status aslinya.
func (s *SinkronLokal) panggil(method, path, token string, body, out any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, s.cloud+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Sinkron-Token", token)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return types.NewHTTPError(http.StatusBadGateway, "Tidak tersambung ke cloud: "+err.Error())
	}
	defer res.Body.Close()
	var amplop struct {
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	dec := json.NewDecoder(res.Body)
	dec.UseNumber()
	errJSON := dec.Decode(&amplop)
	if res.StatusCode >= 400 {
		if amplop.Message == "" {
			amplop.Message = fmt.Sprintf("Cloud menjawab %d", res.StatusCode)
		}
		return types.NewHTTPError(res.StatusCode, amplop.Message)
	}
	if errJSON != nil {
		return fmt.Errorf("jawaban cloud tidak terbaca: %w", errJSON)
	}
	if out == nil || len(amplop.Data) == 0 {
		return nil
	}
	dec = json.NewDecoder(bytes.NewReader(amplop.Data))
	dec.UseNumber() // id dan angka tetap utuh, tidak lewat float
	return dec.Decode(out)
}

// alamat: ip:port PC ini di jaringan warkop. Dial UDP tidak mengirim paket, hanya memilih kartu jaringan yang dipakai.
func (s *SinkronLokal) alamat() string {
	c, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer c.Close()
	return net.JoinHostPort(c.LocalAddr().(*net.UDPAddr).IP.String(), s.port)
}

func uuidAcak() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
