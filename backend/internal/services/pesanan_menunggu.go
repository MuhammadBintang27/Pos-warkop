package services

import (
	"warkop/internal/dto"
)

// Menunggu: semua item yang sudah dikirim ke tenant tapi belum ditandai sampai, tertua dulu.
// shortcut: hanya bill terbuka; item di bill yang sudah dibayar tanpa ditandai tidak tampil (lihat Laporan Tenant › Kecepatan).
func (s *PesananService) Menunggu(kid int64) ([]dto.ItemMenunggu, error) {
	rows, err := s.db.Query(`SELECT i.id,i.pesanan_id,COALESCE(m.nama,''),p.atas_nama,COALESCE(i.tenant_id,0),COALESCE(t.nama,''),
			i.nama,i.opsi,i.catatan,i.qty,COALESCE(i.dikirim_at,p.dibuat_at),i.diproses_at
		FROM pesanan_item i JOIN pesanan p ON p.id=i.pesanan_id LEFT JOIN meja m ON m.id=p.meja_id LEFT JOIN tenant t ON t.id=i.tenant_id
		WHERE i.klien_id=? AND i.dikirim=1 AND i.siap_at IS NULL AND p.status='open'
		ORDER BY COALESCE(i.dikirim_at,p.dibuat_at),i.id LIMIT 500`, kid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dto.ItemMenunggu{}
	for rows.Next() {
		var it dto.ItemMenunggu
		if err := rows.Scan(&it.ID, &it.PesananID, &it.MejaNama, &it.AtasNama, &it.TenantID, &it.Tenant, &it.Nama, &it.Opsi, &it.Catatan, &it.Qty, &it.DikirimAt, &it.DiprosesAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
