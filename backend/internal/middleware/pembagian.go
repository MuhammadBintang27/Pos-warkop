package middleware

import (
	"regexp"
	"strconv"
	"strings"

	"warkop/internal/config"
	"warkop/internal/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog/log"
)

// reMaster: rute yang mengubah data master (menu, harga, tenant, meja, printer, pengguna, pengaturan, bahan, karyawan).
// Data master milik cloud; transaksi, stok, dan ketersediaan milik server lokal di PC kasir.
var reMaster = regexp.MustCompile(`^/api/(pengaturan(/logo)?|tenant(/\d+)?|users(/\d+)?|menu(/\d+)?|kategori(/\d+)?|` +
	`meja(/\d+|/generate|/posisi)?|area(/\d+)?|printer(/\d+)?|bahan(/\d+)?|karyawan(/.*)?|gaji(/.*)?|admin/.*)$`)

// reAdminKlien: rute superadmin untuk satu klien; versi masternya ikut naik supaya perubahan akun sampai ke PC kasir.
var reAdminKlien = regexp.MustCompile(`^/api/admin/klien/(\d+)(/|$)`)

func bebasPembagian(path string) bool {
	for _, p := range []string{"/api/auth/", "/api/sinkron/", "/api/lokal/", "/api/tenant-saya/perangkat"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// PembagianData menjaga satu pemilik untuk setiap data. Server lokal menolak ubah master (diubah di dashboard cloud,
// lalu ditarik otomatis). Cloud menolak transaksi klien yang sudah memakai server lokal, dan menaikkan versi master
// klien itu setiap kali masternya berubah supaya PC kasir tahu harus menarik ulang.
func PembagianData(c *fiber.Ctx) error {
	if c.Method() == fiber.MethodGet || bebasPembagian(c.Path()) {
		return c.Next()
	}
	master := reMaster.MatchString(c.Path())
	if config.Get().IsLokal() {
		if master {
			return utils.SendError(c, fiber.StatusForbidden, "Data master diubah lewat dashboard online, lalu otomatis terkirim ke PC kasir")
		}
		return c.Next()
	}
	kid := klienPermintaan(c)
	if kid == 0 || !utils.ModeLokal(kid) {
		return c.Next()
	}
	if !master {
		return utils.SendError(c, fiber.StatusConflict, "Usaha ini memakai server lokal di PC kasir. Transaksi dicatat di sana")
	}
	if err := c.Next(); err != nil {
		return err
	}
	if c.Response().StatusCode() < 400 {
		if _, err := config.DB.Exec("UPDATE klien SET versi_master=versi_master+1 WHERE id=?", kid); err != nil {
			log.Error().Err(err).Int64("klien", kid).Msg("versi master gagal dinaikkan")
		}
	}
	return nil
}

// CatatPerangkat (server lokal): siapa yang memanggil API, untuk daftar tablet tersambung di halaman pemantauan PC kasir.
func CatatPerangkat(c *fiber.Ctx) error {
	nama, role := "", ""
	token := strings.TrimPrefix(c.Get("Authorization"), "Bearer ")
	if token == "" {
		token = c.Query("token") // stream events
	}
	if p, err := utils.VerifyToken(token); err == nil {
		nama, role = p.Nama, string(p.Role)
	}
	utils.CatatPerangkat(c.IP(), nama, role)
	return c.Next()
}

// klienPermintaan: klien dari alamat rute superadmin, atau dari token login. 0 bila tidak diketahui (rutenya menolak sendiri).
func klienPermintaan(c *fiber.Ctx) int64 {
	if m := reAdminKlien.FindStringSubmatch(c.Path()); m != nil {
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return id
	}
	p, err := utils.VerifyToken(strings.TrimPrefix(c.Get("Authorization"), "Bearer "))
	if err != nil {
		return 0
	}
	return p.KlienID
}
