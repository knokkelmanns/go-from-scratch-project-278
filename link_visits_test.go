package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func visit(t *testing.T, router *gin.Engine, headers map[string]string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/r/exmpl", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d, body %s", w.Code, http.StatusFound, w.Body)
	}
	if got := w.Header().Get("Location"); got != "https://example.com/long-url" {
		t.Errorf("Location = %q", got)
	}
}

func listVisits(t *testing.T, router *gin.Engine, query, wantRange string) []linkVisitResponse {
	t.Helper()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/link_visits"+query, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Content-Range"); got != wantRange {
		t.Errorf("Content-Range = %q, want %q", got, wantRange)
	}
	var visits []linkVisitResponse
	if err := json.Unmarshal(w.Body.Bytes(), &visits); err != nil {
		t.Fatal(err)
	}
	return visits
}

func TestRedirectRecordsVisit(t *testing.T) {
	router, conn := newTestRouterWithDB(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)

	visit(t, router, map[string]string{
		"CF-Connecting-IP": "203.0.113.7",
		"X-Forwarded-For":  "198.51.100.1",
		"User-Agent":       "test-agent",
		"Referer":          "https://ref.example/",
	})

	visits := listVisits(t, router, "", "link_visits 0-0/1")
	if len(visits) != 1 {
		t.Fatalf("visits = %+v, want one", visits)
	}
	got := visits[0]
	if time.Since(got.CreatedAt).Abs() > time.Minute {
		t.Errorf("created_at = %v", got.CreatedAt)
	}
	got.CreatedAt = time.Time{}
	want := linkVisitResponse{ID: 1, LinkID: 1, IP: "203.0.113.7", UserAgent: "test-agent", Status: http.StatusFound}
	if got != want {
		t.Errorf("visit = %+v, want %+v", got, want)
	}

	var referer string
	if err := conn.QueryRow("SELECT referer FROM link_visits").Scan(&referer); err != nil {
		t.Fatal(err)
	}
	if referer != "https://ref.example/" {
		t.Errorf("referer = %q", referer)
	}
}

func TestVisitIPWithoutCloudflare(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	visit(t, router, map[string]string{"X-Forwarded-For": "198.51.100.1"})
	if visits := listVisits(t, router, "", "link_visits 0-0/1"); visits[0].IP != "198.51.100.1" {
		t.Errorf("ip = %q", visits[0].IP)
	}
}

func TestRedirectNotFound(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "GET", "/r/unknown", "", http.StatusNotFound)
	if visits := listVisits(t, router, "", "link_visits */0"); len(visits) != 0 {
		t.Errorf("visits = %+v, want none", visits)
	}
}

func TestListLinkVisitsPagination(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	for range 7 {
		visit(t, router, nil)
	}
	visits := listVisits(t, router, "?range=[2,4]", "link_visits 2-4/7")
	if len(visits) != 3 || visits[0].ID != 3 || visits[2].ID != 5 {
		t.Errorf("visits = %+v, want ids 3..5", visits)
	}
	request(t, router, "GET", "/api/link_visits?range=abc", "", http.StatusBadRequest)
}

func TestDeleteVisitedLink(t *testing.T) {
	router := newTestRouter(t)
	request(t, router, "POST", "/api/links", exmplBody, http.StatusCreated)
	visit(t, router, nil)
	request(t, router, "DELETE", "/api/links/1", "", http.StatusNoContent)
	listVisits(t, router, "", "link_visits */0")
}
