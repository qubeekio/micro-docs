//go:build integration

package microdocs

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestPostgres(t *testing.T) {
	dsn := os.Getenv("MICRODOCS_TEST_DSN")
	if dsn == "" {
		t.Skip("set MICRODOCS_TEST_DSN to an isolated PostgreSQL test database")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || !strings.HasSuffix(u.Path, "_test") || u.Query().Has("dbname") || u.Query().Has("database") || u.Query().Has("service") {
		t.Fatal("expected PostgreSQL URL with a dedicated database ending in _test")
	}
	exercise(t, func() *Store {
		s, err := Open(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	})
}
