package database

import (
	"github.com/go-sql-driver/mysql"
	"testing"
	"time"
)

func TestConfigRoundTrip(t *testing.T) {
	for k, v := range map[string]string{"MYSQL_HOST": "::1", "MYSQL_PORT": "3307", "MYSQL_DATABASE": "applygc_test", "MYSQL_USER": "gc", "MYSQL_PASSWORD": "p@ss:/?#& %=中文", "MYSQL_TLS": "true"} {
		t.Setenv(k, v)
	}
	c := Config()
	parsed, e := mysql.ParseDSN(c.FormatDSN())
	if e != nil {
		t.Fatal(e)
	}
	if parsed.Passwd != c.Passwd || parsed.DBName != "applygc_test" || parsed.Addr != "[::1]:3307" || !parsed.ParseTime || parsed.Loc != time.UTC || parsed.Params["time_zone"] != "'+00:00'" || parsed.TLSConfig != "true" {
		t.Fatal("MySQL configuration did not round-trip")
	}
}
func TestConfigDefaults(t *testing.T) {
	for _, k := range []string{"MYSQL_HOST", "MYSQL_PORT", "MYSQL_DATABASE", "MYSQL_USER", "MYSQL_TLS"} {
		t.Setenv(k, "")
	}
	c := Config()
	if c.Addr != "127.0.0.1:3306" || c.DBName != "applygc" || c.User != "applygc" {
		t.Fatal("unexpected defaults")
	}
}
