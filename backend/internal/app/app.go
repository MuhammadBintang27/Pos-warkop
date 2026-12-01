package app

import (
	"database/sql"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"warkop/internal/config"
	"warkop/internal/controllers"
	"warkop/internal/middleware"
	"warkop/internal/routes"
	"warkop/internal/services"
	"warkop/internal/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

type App struct {
	Fiber *fiber.App
	DB    *sql.DB
}

func New(db *sql.DB) *App {
	cfg := config.Get()

	fcfg := fiber.Config{ErrorHandler: errorHandler}
	if cfg.IsProduction() {
		fcfg.ProxyHeader = fiber.HeaderXForwardedFor // di belakang Caddy/nginx
	}
	f := fiber.New(fcfg)

	// panic di satu request jangan sampai mematikan server untuk semua klien
	f.Use(recover.New(recover.Config{EnableStackTrace: true}))
	f.Use(middleware.RequestLogger)
	if !cfg.IsProduction() {
		f.Use(cors.New(cors.Config{AllowOrigins: "*"}))
	}
	// CSP dimatikan karena PrimeVue menyuntikkan style inline saat runtime.
	f.Use(helmet.New(helmet.Config{ContentSecurityPolicy: ""}))

	f.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{"status": "ok", "versi": os.Getenv("VERSI")}) // commit yang sedang jalan, untuk cek hasil deploy
	})

	loginLimiter := limiter.New(limiter.Config{
		Max:        10,
		Expiration: 5 * time.Minute,
		LimitReached: func(c *fiber.Ctx) error {
			return utils.SendError(c, fiber.StatusTooManyRequests, "Terlalu banyak percobaan login. Coba lagi nanti.")
		},
	})

	hub := services.NewEventHub()
	klienSvc := services.NewKlienService(db)
	if err := klienSvc.MuatAkses(); err != nil {
		panic(err)
	}
	authSvc := services.NewAuthService(db)
	pengaturanSvc := services.NewPengaturanService(db, hub, cfg.UploadDir)
	cetakSvc := services.NewCetakService(db, hub, pengaturanSvc)
	pusher := services.NewPusher(db, cfg.FCMServiceAccount)
	pesananSvc := services.NewPesananService(db, hub, cetakSvc, pusher)
	kasirCtrl := controllers.NewKasirController(
		services.NewPembayaranService(db, hub, cetakSvc, pusher),
		services.NewShiftService(db, hub),
		services.NewKasbonService(db),
		services.NewLaporanService(db),
	)

	api := f.Group("/api")
	api.Use(middleware.PembagianData) // master milik cloud, transaksi milik server lokal (bila klien memakainya)
	if cfg.IsLokal() {
		api.Use(middleware.CatatPerangkat)
	}
	routes.RegisterAuthRoutes(api, controllers.NewAuthController(authSvc), loginLimiter)
	if cfg.IsLokal() {
		lokal := services.NewSinkronLokal(db, hub, klienSvc, cfg)
		routes.RegisterLokalRoutes(api, controllers.NewSinkronController(nil, lokal), loginLimiter)
		go lokal.Jalan()
	} else {
		cloud := services.NewSinkronCloud(db, hub, authSvc)
		routes.RegisterSinkronRoutes(api, controllers.NewSinkronController(cloud, nil), loginLimiter, middleware.Sinkron(cloud.VerifyToken))
	}
	routes.RegisterPengaturanRoutes(api, controllers.NewPengaturanController(pengaturanSvc))
	routes.RegisterTenantRoutes(api, controllers.NewTenantController(services.NewTenantService(db, hub)))
	routes.RegisterUserRoutes(api, controllers.NewUserController(services.NewUserService(db)))
	menuSvc := services.NewMenuService(db, hub)
	routes.RegisterMenuRoutes(api, controllers.NewMenuController(menuSvc))
	routes.RegisterMenuPublikRoutes(api, controllers.NewMenuPublikController(menuSvc, pengaturanSvc))
	routes.RegisterMejaRoutes(api, controllers.NewMejaController(services.NewMejaService(db, hub)))
	routes.RegisterPesananRoutes(api, controllers.NewPesananController(pesananSvc), kasirCtrl)
	routes.RegisterKasirRoutes(api, kasirCtrl)
	routes.RegisterLaporanTenantRoutes(api, controllers.NewLaporanTenantController(services.NewLaporanTenantService(db)))
	routes.RegisterCetakRoutes(api, controllers.NewCetakController(cetakSvc), middleware.Stasiun(cetakSvc.VerifyToken))
	routes.RegisterRiwayatRoutes(api, controllers.NewRiwayatController(services.NewRiwayatService(db)))
	routes.RegisterBahanRoutes(api, controllers.NewBahanController(services.NewBahanService(db, hub)))
	routes.RegisterKaryawanRoutes(api, controllers.NewKaryawanController(services.NewKaryawanService(db), services.NewLabaService(db)))
	routes.RegisterAdminRoutes(api, controllers.NewKlienController(klienSvc, services.NewUserService(db)))
	routes.RegisterAuditRoutes(api, controllers.NewAuditController(services.NewAuditService(db)))
	routes.RegisterEventRoutes(api, controllers.NewEventController(hub))
	routes.RegisterPerangkatRoutes(api, controllers.NewPerangkatController(pusher))
	api.Use(func(c *fiber.Ctx) error {
		return utils.SendError(c, fiber.StatusNotFound, "Endpoint tidak ditemukan")
	})

	f.Static("/uploads", cfg.UploadDir, fiber.Static{MaxAge: 31536000}) // nama file unik per unggahan, aman di-cache lama
	f.Use(halamanAplikasi(cfg.StaticDir))
	f.Static("/", cfg.StaticDir)

	return &App{Fiber: f, DB: db}
}

// halamanAplikasi menjawab rute aplikasi Vue (/denah, /panduan) dengan index.html sebelum sampai ke Static. Urutannya
// penting: di Windows (server lokal PC kasir) Static menjawab 403 "Directory index is forbidden", bukan 404, untuk
// alamat yang bukan berkas, jadi fallback sesudah Static tidak pernah tercapai. Alamat berekstensi (.js, .png) tetap
// ke Static, supaya berkas yang hilang tidak dijawab dengan HTML.
// Dibaca langsung, bukan SendFile: folder instalasi dari Tauri berawalan \\?\ dan SendFile salah membacanya (403).
func halamanAplikasi(dir string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		p := c.Path()
		if strings.HasPrefix(p, "/api") || strings.HasPrefix(p, "/uploads/") || path.Ext(p) != "" {
			return c.Next()
		}
		html, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			return err
		}
		c.Type("html")
		return c.Send(html)
	}
}

func errorHandler(c *fiber.Ctx, err error) error {
	if c.Response().StatusCode() != fiber.StatusOK || len(c.Response().Body()) > 0 {
		return nil
	}
	if he, ok := utils.AsHTTPError(err); ok {
		return utils.SendError(c, he.Status, he.Message)
	}
	if fe, ok := err.(*fiber.Error); ok {
		return utils.SendError(c, fe.Code, fe.Message)
	}
	return utils.SendError(c, fiber.StatusInternalServerError, "Internal server error")
}
