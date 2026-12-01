package middleware

import (
	"warkop/internal/utils"

	"github.com/gofiber/fiber/v2"
)

const tokenKlienKey = "token_klien"

// StasiunKlien: klien pemilik token stasiun atau token sinkron yang sedang memanggil.
func StasiunKlien(c *fiber.Ctx) int64 {
	kid, _ := c.Locals(tokenKlienKey).(int64)
	return kid
}

// Stasiun memeriksa token stasiun cetak (header X-Stasiun-Token). Stasiun bukan pengguna, jadi tidak memakai JWT login.
func Stasiun(verify func(token string) (int64, bool)) fiber.Handler {
	return tokenKlien("X-Stasiun-Token", "Token stasiun tidak valid", verify)
}

// Sinkron memeriksa token server lokal di PC kasir (header X-Sinkron-Token).
func Sinkron(verify func(token string) (int64, bool)) fiber.Handler {
	return tokenKlien("X-Sinkron-Token", "Token sinkron tidak valid, daftarkan ulang PC kasir", verify)
}

func tokenKlien(header, pesan string, verify func(token string) (int64, bool)) fiber.Handler {
	return func(c *fiber.Ctx) error {
		kid, ok := verify(c.Get(header))
		if !ok {
			return utils.SendError(c, fiber.StatusUnauthorized, pesan)
		}
		c.Locals(tokenKlienKey, kid)
		return c.Next()
	}
}
