package config

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/rs/zerolog/log"
)

//go:embed schema.sql
var schemaSQL string

// KunciShift: baris di tabel pengaturan yang dikunci saat membuka shift supaya tidak pernah ada dua shift terbuka.
const KunciShift = "kunci_shift"

var DB *sql.DB

func ConnectDB() error {
	c := Get()
	dsn, err := mysql.ParseDSN(c.DBDSN)
	if err != nil {
		return fmt.Errorf("DB_DSN tidak valid: %w", err)
	}
	dsn.ParseTime, dsn.Loc = true, time.Local

	db, err := sql.Open("mysql", dsn.FormatDSN())
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(20)
	db.SetConnMaxLifetime(5 * time.Minute)
	err = db.Ping()
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1049 { // database belum ada: server lokal di PC kasir yang baru dipasang
		if err = buatDatabase(*dsn); err == nil {
			err = db.Ping()
		}
	}
	if err != nil {
		return fmt.Errorf("gagal ping mysql: %w", err)
	}

	// Skema dijalankan apa adanya (CREATE TABLE IF NOT EXISTS), lalu kolom baru ditambahkan lewat tambahKolom.
	// multiStatements hanya dipakai di sini.
	migrate := *dsn
	migrate.MultiStatements = true
	mdb, err := sql.Open("mysql", migrate.FormatDSN())
	if err != nil {
		return err
	}
	defer mdb.Close()
	if _, err := mdb.Exec(schemaSQL); err != nil {
		return fmt.Errorf("migrasi gagal: %w", err)
	}
	if err := tambahKolom(db); err != nil {
		return fmt.Errorf("migrasi gagal: %w", err)
	}
	if c.IsLokal() {
		if err := pasangSkemaLokal(mdb, db); err != nil {
			return fmt.Errorf("skema lokal gagal: %w", err)
		}
	}

	DB = db
	log.Info().Str("database", dsn.DBName).Msg("MySQL connection established")
	return nil
}

// buatDatabase hanya dipanggil bila databasenya belum ada; user DB cloud mungkin tidak punya hak CREATE.
func buatDatabase(dsn mysql.Config) error {
	nama := dsn.DBName
	dsn.DBName = ""
	db, err := sql.Open("mysql", dsn.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("CREATE DATABASE `" + strings.ReplaceAll(nama, "`", "``") + "` CHARACTER SET utf8mb4")
	return err
}
