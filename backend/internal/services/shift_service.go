package services

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"warkop/internal/config"
	"warkop/internal/dto"
	"warkop/internal/types"
	"warkop/internal/utils"
)

type ShiftService struct {
	db  *sql.DB
	hub *EventHub
}

func NewShiftService(db *sql.DB, hub *EventHub) *ShiftService {
	return &ShiftService{db: db, hub: hub}
}

// activeShiftID: satu laci uang = satu shift terbuka, dipakai bersama semua kasir.
func activeShiftID(q querier, kid int64) (int64, error) {
	var id int64
	err := q.QueryRow("SELECT id FROM shift WHERE klien_id=? AND tutup_at IS NULL ORDER BY id DESC LIMIT 1", kid).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, types.BadRequest("Buka shift dulu sebelum menerima pembayaran")
	}
	return id, err
}

func loadShift(q querier, kid, id int64) (*dto.ShiftResponse, error) {
	var sh dto.ShiftResponse
	err := q.QueryRow(`SELECT s.id,u.nama,s.kasir_id,s.buka_at,s.tutup_at,s.kas_awal,s.kas_sistem,s.kas_hitung,COALESCE(ut.nama,'')
		FROM shift s JOIN users u ON u.id=s.kasir_id LEFT JOIN users ut ON ut.id=s.tutup_oleh WHERE s.id=? AND s.klien_id=?`, id, kid).
		Scan(&sh.ID, &sh.Kasir, &sh.KasirID, &sh.BukaAt, &sh.TutupAt, &sh.KasAwal, &sh.KasSistem, &sh.KasHitung, &sh.TutupOleh)
	if err == sql.ErrNoRows {
		return nil, types.NotFound("Shift")
	}
	if sh.KasSistem != nil && sh.KasHitung != nil {
		d := *sh.KasHitung - *sh.KasSistem
		sh.Selisih = &d
	}
	return &sh, err
}

// Aktif mengembalikan nil bila belum ada shift yang dibuka.
func (s *ShiftService) Aktif(kid int64) (*dto.ShiftResponse, error) {
	id, err := activeShiftID(s.db, kid)
	if err != nil {
		if _, ok := utils.AsHTTPError(err); ok {
			return nil, nil
		}
		return nil, err
	}
	return loadShift(s.db, kid, id)
}

func (s *ShiftService) Buka(kid, userID int64, req dto.BukaShiftRequest) (*dto.ShiftResponse, error) {
	var id int64
	err := utils.WithTx(s.db, func(tx *sql.Tx) error {
		// kunci satu baris tetap: dua orang yang menekan "Buka shift" bersamaan akan antre, bukan membuat dua shift
		if _, err := tx.Exec("SELECT nilai FROM pengaturan WHERE klien_id=? AND kunci=? FOR UPDATE", kid, config.KunciShift); err != nil {
			return err
		}
		aktif, err := activeShiftID(tx, kid)
		if err == nil {
			var oleh string
			var buka time.Time
			if err := tx.QueryRow("SELECT u.nama,s.buka_at FROM shift s JOIN users u ON u.id=s.kasir_id WHERE s.id=?", aktif).Scan(&oleh, &buka); err != nil {
				return err
			}
			return types.BadRequest(fmt.Sprintf("Shift sudah dibuka oleh %s pukul %s. Pakai shift itu, atau tutup dulu sebelum membuka yang baru", oleh, buka.Format("15:04")))
		}
		if _, ok := utils.AsHTTPError(err); !ok {
			return err
		}
		res, err := tx.Exec("INSERT INTO shift (klien_id,kasir_id,buka_at,kas_awal) VALUES (?,?,?,?)", kid, userID, time.Now(), req.KasAwal)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return nil, err
	}
	s.hub.Publish(kid, "shift")
	return loadShift(s.db, kid, id)
}

// bolehTutupShift: satu shift satu penanggung jawab laci; owner boleh menutup bila pembukanya berhalangan.
func bolehTutupShift(actor *utils.JWTPayload, pembuka int64) bool {
	return actor.UserID == pembuka || actor.Role == types.RoleOwner
}

// Tutup: kas sistem = kas awal + tunai masuk + pelunasan kasbon tunai - pengeluaran.
func (s *ShiftService) Tutup(actor *utils.JWTPayload, req dto.TutupShiftRequest) (*dto.ShiftResponse, error) {
	kid := actor.KlienID
	var id int64
	err := utils.WithTx(s.db, func(tx *sql.Tx) error {
		var err error
		if id, err = activeShiftID(tx, kid); err != nil {
			return err
		}
		var pembuka int64
		var nama string
		if err := tx.QueryRow("SELECT s.kasir_id,u.nama FROM shift s JOIN users u ON u.id=s.kasir_id WHERE s.id=?", id).Scan(&pembuka, &nama); err != nil {
			return err
		}
		if !bolehTutupShift(actor, pembuka) {
			return types.BadRequest(fmt.Sprintf("Shift ini dibuka oleh %s. Hanya %s atau owner yang bisa menutupnya", nama, nama))
		}
		_, err = tx.Exec(`UPDATE shift s SET tutup_at=?, tutup_oleh=?, kas_hitung=?, kas_sistem = s.kas_awal
			+ COALESCE((SELECT SUM(jumlah) FROM pembayaran WHERE shift_id=s.id AND metode='tunai'),0)
			+ COALESCE((SELECT SUM(jumlah) FROM kasbon_bayar WHERE shift_id=s.id AND metode='tunai'),0)
			- COALESCE((SELECT SUM(jumlah) FROM pengeluaran WHERE shift_id=s.id),0)
			WHERE s.id=? AND s.klien_id=?`, time.Now(), actor.UserID, req.KasHitung, id, kid)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.hub.Publish(kid, "shift")
	return loadShift(s.db, kid, id)
}

func (s *ShiftService) CreatePengeluaran(kid, userID int64, req dto.PengeluaranRequest) error {
	kategori := req.Kategori
	if kategori == "" {
		kategori = "lainnya"
	}
	shiftID, err := activeShiftID(s.db, kid)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT INTO pengeluaran (klien_id,shift_id,keterangan,jumlah,kategori,dicatat_oleh,at) VALUES (?,?,?,?,?,?,?)",
		kid, shiftID, req.Keterangan, req.Jumlah, kategori, userID, time.Now())
	return err
}

const pengeluaranPerHalaman = 50

// RiwayatPengeluaran: pengeluaran pada rentang tanggal per halaman, untuk halaman owner.
func (s *ShiftService) RiwayatPengeluaran(kid int64, q dto.PengeluaranQuery) (*dto.RiwayatPengeluaranResponse, error) {
	from, to, err := parseRange(q.Dari, q.Sampai, time.Now())
	if err != nil {
		return nil, err
	}
	where := " FROM pengeluaran p LEFT JOIN users u ON u.id=p.dicatat_oleh WHERE p.klien_id=? AND p.at>=? AND p.at<?"
	args := []any{kid, from, to}
	if q.Kategori != "" {
		where += " AND p.kategori=?"
		args = append(args, q.Kategori)
	}
	if c := strings.TrimSpace(q.Cari); c != "" {
		where += " AND p.keterangan LIKE ?"
		args = append(args, "%"+c+"%")
	}
	out := &dto.RiwayatPengeluaranResponse{Items: []dto.PengeluaranResponse{}}
	if err := s.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(p.jumlah),0)"+where, args...).Scan(&out.Total, &out.TotalJumlah); err != nil {
		return nil, err
	}
	sql := "SELECT p.id,p.keterangan,p.jumlah,p.kategori,p.at,COALESCE(u.nama,''),p.shift_id" + where + " ORDER BY p.at DESC, p.id DESC"
	if !q.Semua {
		sql += " LIMIT ? OFFSET ?"
		args = append(args, pengeluaranPerHalaman, q.Page*pengeluaranPerHalaman)
	}
	rows, err := s.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p dto.PengeluaranResponse
		if err := rows.Scan(&p.ID, &p.Keterangan, &p.Jumlah, &p.Kategori, &p.At, &p.Oleh, &p.ShiftID); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, p)
	}
	return out, rows.Err()
}

// pengeluaranBisaDiubah: refund dan setoran terikat ke bill atau closing-nya, jadi tidak boleh dikoreksi dari sini.
func (s *ShiftService) pengeluaranBisaDiubah(kid, id int64) error {
	var kategori string
	if s.db.QueryRow("SELECT kategori FROM pengeluaran WHERE id=? AND klien_id=?", id, kid).Scan(&kategori) != nil {
		return types.NotFound("Pengeluaran")
	}
	if kategori == "refund" || kategori == "setoran" {
		return types.BadRequest("Pengeluaran refund dan setoran tenant tercatat otomatis dan tidak bisa diubah")
	}
	return nil
}

func (s *ShiftService) UpdatePengeluaran(kid, id int64, req dto.PengeluaranRequest) error {
	if err := s.pengeluaranBisaDiubah(kid, id); err != nil {
		return err
	}
	kategori := req.Kategori
	if kategori == "" {
		kategori = "lainnya"
	}
	_, err := s.db.Exec("UPDATE pengeluaran SET keterangan=?, jumlah=?, kategori=? WHERE id=? AND klien_id=?", req.Keterangan, req.Jumlah, kategori, id, kid)
	return err
}

func (s *ShiftService) DeletePengeluaran(kid, id int64) error {
	if err := s.pengeluaranBisaDiubah(kid, id); err != nil {
		return err
	}
	_, err := s.db.Exec("DELETE FROM pengeluaran WHERE id=? AND klien_id=?", id, kid)
	return err
}

func (s *ShiftService) ListPengeluaran(kid int64) ([]dto.PengeluaranResponse, error) {
	out := []dto.PengeluaranResponse{}
	shiftID, err := activeShiftID(s.db, kid)
	if err != nil {
		if _, ok := utils.AsHTTPError(err); ok {
			return out, nil
		}
		return nil, err
	}
	rows, err := s.db.Query(`SELECT p.id,p.keterangan,p.jumlah,p.kategori,p.at,COALESCE(u.nama,'') FROM pengeluaran p
		LEFT JOIN users u ON u.id=p.dicatat_oleh WHERE p.klien_id=? AND p.shift_id=? ORDER BY p.id DESC`, kid, shiftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p dto.PengeluaranResponse
		if err := rows.Scan(&p.ID, &p.Keterangan, &p.Jumlah, &p.Kategori, &p.At, &p.Oleh); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
