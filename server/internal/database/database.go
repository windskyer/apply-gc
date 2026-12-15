package database

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

func value(k, fallback string) string {
	if s := strings.TrimSpace(os.Getenv(k)); s != "" {
		return s
	}
	return fallback
}

// Config uses the same MYSQL_* environment convention as novel-tts.
func Config() *mysql.Config {
	c := mysql.NewConfig()
	c.User = value("MYSQL_USER", "applygc")
	c.Passwd = os.Getenv("MYSQL_PASSWORD")
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(value("MYSQL_HOST", "127.0.0.1"), value("MYSQL_PORT", "3306"))
	c.DBName = value("MYSQL_DATABASE", "applygc")
	c.ParseTime = true
	c.Loc = time.UTC
	c.Timeout = 5 * time.Second
	c.ReadTimeout = 20 * time.Second
	c.WriteTimeout = 20 * time.Second
	c.Params = map[string]string{"charset": "utf8mb4", "time_zone": "'+00:00'"}
	if mode := value("MYSQL_TLS", ""); mode != "" {
		c.TLSConfig = mode
	}
	return c
}
func Open(ctx context.Context) (*sql.DB, error) {
	cfg := Config()
	if cfg.Passwd == "" {
		return nil, fmt.Errorf("MYSQL_PASSWORD is required")
	}
	db, e := sql.Open("mysql", cfg.FormatDSN())
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(3 * time.Minute)
	if e = db.PingContext(ctx); e != nil {
		db.Close()
		return nil, e
	}
	return db, nil
}
