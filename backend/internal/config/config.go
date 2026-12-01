package config

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"
	"github.com/rs/zerolog/log"
)

type Config struct {
	Port           string
	AppEnv         string
	DBDSN          string
	JWTSecret      string
	JWTExpiryHours int
	TZName         string
	StaticDir      string
	UploadDir      string // file unggahan (logo); di Docker wajib volume agar tidak hilang saat redeploy
	// FCMServiceAccount: isi JSON service account Firebase; kosong = push notifikasi tenant mati.
	FCMServiceAccount string
	// StasiunToken: hanya untuk server lokal di PC kasir (APP_ENV=lokal); token stasiun cetak yang dibuat aplikasi desktop.
	StasiunToken string
	// CloudURL: hanya untuk server lokal; server pusat tempat data master ditarik dan transaksi dikirim.
	CloudURL string
}

var (
	cfg     *Config
	cfgOnce sync.Once
)

func (c *Config) IsProduction() bool { return c.AppEnv == "production" }

// IsLokal: server berjalan di PC kasir (aplikasi desktop), bukan server cloud.
func (c *Config) IsLokal() bool { return c.AppEnv == "lokal" }

func Load() *Config {
	cfgOnce.Do(func() {
		_ = godotenv.Load()
		cfg = &Config{
			Port:              getEnv("PORT", "8080"),
			AppEnv:            getEnv("APP_ENV", "development"),
			DBDSN:             os.Getenv("DB_DSN"),
			JWTSecret:         os.Getenv("JWT_SECRET"),
			JWTExpiryHours:    getEnvInt("JWT_EXPIRY_HOURS", 12),
			TZName:            getEnv("TZ_NAME", "Asia/Jakarta"),
			StaticDir:         getEnv("STATIC_DIR", "../frontend/dist"),
			UploadDir:         getEnv("UPLOAD_DIR", "uploads"),
			FCMServiceAccount: os.Getenv("FCM_SERVICE_ACCOUNT"),
		}
		if cfg.IsLokal() { // di cloud token ini tidak boleh berlaku, karena ia membuka stasiun klien pertama
			cfg.StasiunToken = os.Getenv("STASIUN_TOKEN")
			cfg.CloudURL = strings.TrimRight(os.Getenv("CLOUD_URL"), "/")
		}
		if cfg.DBDSN == "" || len(cfg.JWTSecret) < 16 {
			log.Fatal().Msg("DB_DSN wajib diisi dan JWT_SECRET minimal 16 karakter")
		}
		loc, err := time.LoadLocation(cfg.TZName)
		if err != nil {
			log.Fatal().Err(err).Msg("TZ_NAME tidak valid")
		}
		time.Local = loc
	})
	return cfg
}

func Get() *Config { return Load() }

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
