package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/knokkelmanns/go-from-scratch-project-278/internal/db"
)

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router, _ := newTestRouterWithDB(t)
	return router
}

func newTestRouterWithDB(t *testing.T) (*gin.Engine, *sql.DB) {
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
	return setupRouter(db.New(conn), "https://short.io/"), conn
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

func TestOriginalURLWithoutScheme(t *testing.T) {
	router := newTestRouter(t)
	for i, tt := range []struct{ url, want string }{
		{"example.com", "https://example.com"},
		{"localhost:8080/ping", "https://localhost:8080/ping"},
		{"example.com/?next=http://a.b", "https://example.com/?next=http://a.b"},
		{"http://example.com", "http://example.com"},
	} {
		body := fmt.Sprintf(`{"original_url":%q,"short_name":"name%d"}`, tt.url, i)
		created := request(t, router, "POST", "/api/links", body, http.StatusCreated)
		updated := request(t, router, "PUT", fmt.Sprintf("/api/links/%d", i+1), body, http.StatusOK)
		for _, response := range []string{created, updated} {
			if !strings.Contains(response, fmt.Sprintf(`"original_url":%q`, tt.want)) {
				t.Errorf("%s: response %s, want original_url %s", tt.url, response, tt.want)
			}
		}
	}
}

func TestListLinks(t *testing.T) {
	router := newTestRouter(t)
	assertBody(t, request(t, router, "GET", "/api/links", "", http.StatusOK), "[]")
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "GET", "/api/links", "", http.StatusOK), "["+exmplLink+"]")
}

func TestListLinksPagination(t *testing.T) {
	router := newTestRouter(t)
	for i := 1; i <= 11; i++ {
		body := fmt.Sprintf(`{"original_url":"https://example.com","short_name":"link%d"}`, i)
		request(t, router, "POST", "/api/links", body, http.StatusCreated)
	}

	tests := []struct {
		query           string
		contentRange    string
		firstID, lastID int64
	}{
		{"", "links 0-10/11", 1, 11},
		{"?range=[0,4]", "links 0-4/11", 1, 5},
		{"?range=[0,10]", "links 0-10/11", 1, 11},
		{"?range=" + url.QueryEscape("[5, 9]"), "links 5-9/11", 6, 10},
		{"?range=[10,20]", "links 10-10/11", 11, 11},
		{"?range=[20,30]", "links */11", 0, 0},
		{"?range=[0,2147483647]", "links 0-10/11", 1, 11},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("GET", "/api/links"+tt.query, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, body %s", w.Code, w.Body)
			}
			if got := w.Header().Get("Content-Range"); got != tt.contentRange {
				t.Errorf("Content-Range = %q, want %q", got, tt.contentRange)
			}

			var links []linkResponse
			if err := json.Unmarshal(w.Body.Bytes(), &links); err != nil {
				t.Fatal(err)
			}
			wantLen := 0
			if tt.firstID != 0 {
				wantLen = int(tt.lastID - tt.firstID + 1)
			}
			if len(links) != wantLen {
				t.Fatalf("got %d links, want %d", len(links), wantLen)
			}
			if wantLen > 0 && (links[0].ID != tt.firstID || links[wantLen-1].ID != tt.lastID) {
				t.Errorf("ids = %d..%d, want %d..%d", links[0].ID, links[wantLen-1].ID, tt.firstID, tt.lastID)
			}
		})
	}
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

	got = request(t, router, "PUT", "/api/links/1", `{"original_url":"https://example.org"}`, http.StatusOK)
	assertBody(t, got, want)
}

func TestDeleteLink(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "DELETE", "/api/links/1", "", http.StatusNoContent), "")
	request(t, router, "GET", "/api/links/1", "", http.StatusNotFound)
}

func TestShortNameConflict(t *testing.T) {
	router := newTestRouter(t)
	const want = `{"errors":{"short_name":"short name already in use"}}`
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	assertBody(t, request(t, router, "POST", "/api/links", exmplBody, http.StatusUnprocessableEntity), want)

	other := `{"original_url":"https://example.com","short_name":"other"}`
	request(t, router, "POST", "/api/links", other, http.StatusCreated)
	assertBody(t, request(t, router, "PUT", "/api/links/1", other, http.StatusUnprocessableEntity), want)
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
	for _, r := range []string{"", "abc", "[1]", "[1,2,3]", "[-1,5]", "[10,5]"} {
		request(t, router, "GET", "/api/links?range="+r, "", http.StatusBadRequest)
	}
	for _, body := range []string{"", "not json", `{"original_url":1}`} {
		assertBody(t, request(t, router, "POST", "/api/links", body, http.StatusBadRequest), `{"error":"invalid request"}`)
		assertBody(t, request(t, router, "PUT", "/api/links/1", body, http.StatusBadRequest), `{"error":"invalid request"}`)
	}
}

func TestValidation(t *testing.T) {
	router := setupRouter(nil, "")
	message := func(field, tag string) string {
		return fmt.Sprintf("Key: 'createLinkPayload.%s' Error:Field validation for '%s' failed on the '%s' tag", field, field, tag)
	}
	tests := []struct {
		url, name string
		want      map[string]string
	}{
		{"", "", map[string]string{"original_url": message("original_url", "required")}},
		{"invalid-url", "", map[string]string{"original_url": message("original_url", "url")}},
		{"/path", "", map[string]string{"original_url": message("original_url", "url")}},
		{"https://", "", map[string]string{"original_url": message("original_url", "url")}},
		{"javascript:alert(1)", "", map[string]string{"original_url": message("original_url", "http_url")}},
		{"https://example.com", "ab", map[string]string{"short_name": message("short_name", "min")}},
		{"https://example.com", strings.Repeat("a", 33), map[string]string{"short_name": message("short_name", "max")}},
		{"", "ab", map[string]string{
			"original_url": message("original_url", "required"),
			"short_name":   message("short_name", "min"),
		}},
	}
	for _, tt := range tests {
		body := fmt.Sprintf(`{"original_url":%q,"short_name":%q}`, tt.url, tt.name)
		for method, path := range map[string]string{"POST": "/api/links", "PUT": "/api/links/1"} {
			var got struct{ Errors map[string]string }
			if err := json.Unmarshal([]byte(request(t, router, method, path, body, http.StatusUnprocessableEntity)), &got); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got.Errors, tt.want) {
				t.Errorf("%s %s: errors = %v, want %v", method, body, got.Errors, tt.want)
			}
		}
	}
}

func TestShortNameLengthBounds(t *testing.T) {
	router := newTestRouter(t)
	for _, name := range []string{"abc", strings.Repeat("a", 32)} {
		request(t, router, "POST", "/api/links", fmt.Sprintf(`{"original_url":"https://example.com","short_name":%q}`, name), http.StatusCreated)
	}
}
