package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

// newTestRouter migrates a throwaway schema, so existing data is never touched.
func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not set")
	}
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	schema := "test_" + generateShortName()

	admin := stdlib.OpenDB(*config)
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	config.RuntimeParams["search_path"] = schema
	conn := stdlib.OpenDB(*config)
	t.Cleanup(func() {
		_ = conn.Close()
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
		_ = admin.Close()
	})

	migrate(t, conn)
	return setupRouter(db.New(conn), "https://short.io/")
}

func migrate(t *testing.T, conn *sql.DB) {
	t.Helper()
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.Up(conn, "db/migrations"); err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, router *gin.Engine, method, path, body string, wantStatus int) string {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	if w.Code != wantStatus {
		t.Fatalf("%s %s: status = %d, want %d, body %s", method, path, w.Code, wantStatus, w.Body)
	}
	return w.Body.String()
}

func assertBody(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

const (
	exmplBody = `{"original_url":"https://example.com/long-url","short_name":"exmpl"}`
	exmplLink = `{"id":1,"original_url":"https://example.com/long-url","short_name":"exmpl","short_url":"https://short.io/r/exmpl"}`
)

func TestCreateLink(t *testing.T) {
	router := newTestRouter(t)
	assertBody(t, request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated), exmplLink)
}

func TestCreateLinkGeneratesShortName(t *testing.T) {
	router := newTestRouter(t)
	names := map[string]bool{}
	for range 2 {
		body := request(t, router, "POST", "/api/links", `{"original_url":"https://example.com"}`, http.StatusCreated)
		var link linkResponse
		if err := json.Unmarshal([]byte(body), &link); err != nil {
			t.Fatal(err)
		}
		if link.ShortName == "" || link.ShortURL != "https://short.io/r/"+link.ShortName {
			t.Errorf("unexpected link %+v", link)
		}
		names[link.ShortName] = true
	}
	if len(names) != 2 {
		t.Errorf("generated names are not unique: %v", names)
	}
}

func TestListLinks(t *testing.T) {
	router := newTestRouter(t)
	assertBody(t, request(t, router, "GET", "/api/links", "", http.StatusOK), "[]")
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "GET", "/api/links", "", http.StatusOK), "["+exmplLink+"]")
}

func TestGetLink(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "GET", "/api/links/1", "", http.StatusOK), exmplLink)
}

func TestUpdateLink(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)

	want := `{"id":1,"original_url":"https://example.org","short_name":"new","short_url":"https://short.io/r/new"}`
	got := request(t, router, "PUT", "/api/links/1", `{"original_url":"https://example.org","short_name":"new"}`, http.StatusOK)
	assertBody(t, got, want)
	assertBody(t, request(t, router, "GET", "/api/links/1", "", http.StatusOK), want)
}

func TestDeleteLink(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "DELETE", "/api/links/1", "", http.StatusNoContent), "")
	request(t, router, "GET", "/api/links/1", "", http.StatusNotFound)
}

func TestShortNameConflict(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusConflict)

	request(t, router, "POST", "/api/links", `{"original_url":"https://example.com","short_name":"other"}`, http.StatusCreated)
	request(t, router, "PUT", "/api/links/1", `{"original_url":"https://example.com","short_name":"other"}`, http.StatusConflict)
}

func TestNotFound(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "GET", "/api/links/999", "", http.StatusNotFound)
	request(t, router, "PUT", "/api/links/999", exmplBody, http.StatusNotFound)
	request(t, router, "DELETE", "/api/links/999", "", http.StatusNotFound)
	request(t, router, "GET", "/unknown", "", http.StatusNotFound)
}

func TestInvalidRequests(t *testing.T) {
	router := setupRouter(nil, "")
	request(t, router, "GET", "/api/links/abc", "", http.StatusBadRequest)
	request(t, router, "PUT", "/api/links/1", `{"original_url":"https://example.com"}`, http.StatusBadRequest)
	for _, body := range []string{`not json`, `{}`} {
		request(t, router, "POST", "/api/links", body, http.StatusBadRequest)
		request(t, router, "PUT", "/api/links/1", body, http.StatusBadRequest)
	}
}
