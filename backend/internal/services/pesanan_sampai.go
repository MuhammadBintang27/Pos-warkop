package services

import (
	"strings"
	"time"

	"warkop/internal/types"
)

// SetSampai: staf warkop menandai item sudah sampai di meja. Memakai siap_at yang sama dengan tombol Selesai tenant,
// jadi item juga keluar dari antrean tenant. itemIDs kosong = semua item bill yang sudah dikirim ke tenant.
// shortcut: bila tenant juga menekan Selesai, siap_at berarti "selesai dibuat", bukan "sampai"; pisahkan kolom bila tenant mulai memakainya.
func (s *PesananService) SetSampai(kid, pesananID int64, itemIDs []int64, sampai bool) error {
	var ada int
	if s.db.QueryRow("SELECT 1 FROM pesanan WHERE id=? AND klien_id=?", pesananID, kid).Scan(&ada) != nil {
		return types.NotFound("Pesanan")
	}
	q := "UPDATE pesanan_item SET siap_at=NULL WHERE klien_id=? AND pesanan_id=? AND dikirim=1"
	args := []any{kid, pesananID}
	if sampai {
		now := time.Now()
		q = "UPDATE pesanan_item SET siap_at=COALESCE(siap_at,?), diproses_at=COALESCE(diproses_at,?) WHERE klien_id=? AND pesanan_id=? AND dikirim=1"
		args = []any{now, now, kid, pesananID}
	}
	if len(itemIDs) > 0 {
		q += " AND id IN (?" + strings.Repeat(",?", len(itemIDs)-1) + ")"
		for _, id := range itemIDs {
			args = append(args, id)
		}
	}
	if _, err := s.db.Exec(q, args...); err != nil {
		return err
	}
	s.hub.Publish(kid, "pesanan", "dapur")
	return nil
}
