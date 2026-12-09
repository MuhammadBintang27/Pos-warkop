package services

import (
	"time"

	"warkop/internal/dto"
)

const (
	batasTelatDefault = 10
	maksMacet         = 100
	maksMenu          = 100
)

// Kecepatan: lama item dari dikirim ke tenant sampai ditandai (siap_at) per tenant, plus item yang belum ditandai lewat batas.
// shortcut: item yang tidak pernah ditandai (tenant tak memakai aplikasi, staf lupa) dihitung telat, bukan dibuang; Ditandai/Item menunjukkan seberapa lengkap datanya.
func (s *LaporanTenantService) Kecepatan(kid int64, q dto.KecepatanQuery) (*dto.KecepatanResponse, error) {
	now := time.Now()
	from, to, err := parseRange(q.Dari, q.Sampai, now)
	if err != nil {
		return nil, err
	}
	batas := q.Batas
	if batas == 0 {
		batas = batasTelatDefault
	}
	out := &dto.KecepatanResponse{
		Dari: from.Format(dateLayout), Sampai: to.Add(-time.Second).Format(dateLayout), Batas: batas,
		Baris: []dto.KecepatanTenant{}, Menu: []dto.KecepatanMenu{}, Macet: []dto.KecepatanMacet{},
	}
	const kirim = "COALESCE(i.dikirim_at,p.dibuat_at)"
	rows, err := s.db.Query(`SELECT i.tenant_id,t.nama,COUNT(*),COUNT(i.siap_at),
			COALESCE(AVG(TIMESTAMPDIFF(SECOND,`+kirim+`,i.siap_at)),0)/60,
			COALESCE(MAX(TIMESTAMPDIFF(SECOND,`+kirim+`,i.siap_at)),0)/60,
			COALESCE(SUM(TIMESTAMPDIFF(SECOND,`+kirim+`,COALESCE(i.siap_at,?))>?),0)
		FROM pesanan_item i JOIN pesanan p ON p.id=i.pesanan_id JOIN tenant t ON t.id=i.tenant_id
		WHERE i.klien_id=? AND i.dikirim=1 AND p.status<>'batal' AND `+kirim+`>=? AND `+kirim+`<?
		GROUP BY i.tenant_id,t.nama ORDER BY t.nama`, now, batas*60, kid, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b dto.KecepatanTenant
		if err := rows.Scan(&b.TenantID, &b.Nama, &b.Item, &b.Ditandai, &b.RataMenit, &b.TerlamaMenit, &b.Telat); err != nil {
			return nil, err
		}
		out.Baris = append(out.Baris, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	rows, err = s.db.Query(`SELECT i.menu_id,MAX(i.nama),t.nama,COUNT(*),COUNT(i.siap_at),
			COALESCE(AVG(TIMESTAMPDIFF(SECOND,`+kirim+`,i.siap_at)),0)/60,
			COALESCE(MAX(TIMESTAMPDIFF(SECOND,`+kirim+`,i.siap_at)),0)/60,
			COALESCE(SUM(TIMESTAMPDIFF(SECOND,`+kirim+`,COALESCE(i.siap_at,?))>?),0)
		FROM pesanan_item i JOIN pesanan p ON p.id=i.pesanan_id JOIN tenant t ON t.id=i.tenant_id
		WHERE i.klien_id=? AND i.dikirim=1 AND p.status<>'batal' AND `+kirim+`>=? AND `+kirim+`<?
		GROUP BY i.menu_id,t.nama ORDER BY 6 DESC,4 DESC LIMIT ?`, now, batas*60, kid, from, to, maksMenu)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m dto.KecepatanMenu
		if err := rows.Scan(&m.MenuID, &m.Nama, &m.Tenant, &m.Item, &m.Ditandai, &m.RataMenit, &m.TerlamaMenit, &m.Telat); err != nil {
			return nil, err
		}
		out.Menu = append(out.Menu, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	rows, err = s.db.Query(`SELECT i.tenant_id,t.nama,p.id,COALESCE(m.nama,''),p.atas_nama,p.status,i.nama,i.qty,`+kirim+`
		FROM pesanan_item i JOIN pesanan p ON p.id=i.pesanan_id JOIN tenant t ON t.id=i.tenant_id LEFT JOIN meja m ON m.id=p.meja_id
		WHERE i.klien_id=? AND i.dikirim=1 AND i.siap_at IS NULL AND p.status<>'batal' AND `+kirim+`>=? AND `+kirim+`<?
			AND TIMESTAMPDIFF(SECOND,`+kirim+`,?)>?
		ORDER BY `+kirim+` DESC LIMIT ?`, kid, from, to, now, batas*60, maksMacet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m dto.KecepatanMacet
		if err := rows.Scan(&m.TenantID, &m.Tenant, &m.PesananID, &m.MejaNama, &m.AtasNama, &m.Status, &m.Nama, &m.Qty, &m.DikirimAt); err != nil {
			return nil, err
		}
		out.Macet = append(out.Macet, m)
	}
	return out, rows.Err()
}
