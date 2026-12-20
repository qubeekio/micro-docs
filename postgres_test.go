//go:build integration

package microdocs

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestSQLite(t *testing.T) { exercise(t, sqlite(t)) }

func TestPostgres(t *testing.T) {
	dsn := os.Getenv("MICRODOCS_TEST_POSTGRES_DSN")
	if dsn == "" {
		dsn = os.Getenv("MICRODOCS_TEST_DSN")
	}
	if dsn == "" {
		t.Skip("set MICRODOCS_TEST_POSTGRES_DSN to an isolated PostgreSQL test database")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || !strings.HasSuffix(u.Path, "_test") || u.Query().Has("dbname") || u.Query().Has("database") || u.Query().Has("service") {
		t.Fatal("expected PostgreSQL URL with a dedicated database ending in _test")
	}
	exerciseDriver(t, "postgres", dsn)
}

func TestMySQL(t *testing.T)   { exerciseMySQL(t, "mysql", "MICRODOCS_TEST_MYSQL_DSN") }
func TestMariaDB(t *testing.T) { exerciseMySQL(t, "mariadb", "MICRODOCS_TEST_MARIADB_DSN") }

func exerciseMySQL(t *testing.T, driver, env string) {
	t.Helper()
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Skip("set " + env + " to an isolated test database")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_test") {
		t.Fatal("expected a dedicated database ending in _test")
	}
	exerciseDriver(t, driver, dsn)
}

func exerciseDriver(t *testing.T, driver, dsn string) {
	t.Helper()
	exercise(t, func() *Store {
		s, err := open(t.Context(), driver, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	})
}
