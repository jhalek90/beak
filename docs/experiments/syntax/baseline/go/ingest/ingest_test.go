package ingest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type memStore map[string]Reading

func (m memStore) Has(key string) (bool, error) { _, ok := m[key]; return ok, nil }

func (m memStore) Insert(key string, r Reading) error { m[key] = r; return nil }

func post(store Store, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	Handler(store)(rec, httptest.NewRequest(http.MethodPost, "/readings", strings.NewReader(body)))
	return rec
}

func TestWritesNewKeys(t *testing.T) {
	rec := post(memStore{}, `[{"key":"k1","sensor":"s-a","value":1.5,"at":10},
		{"key":"k2","sensor":"s-a","value":2.5,"at":20}]`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"skipped":0,"written":2}` {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestSkipsKnownKeys(t *testing.T) {
	store := memStore{"k1": {Key: "k1", Sensor: "s-a", Value: 1.5, At: 10}}
	rec := post(store, `[{"key":"k1","sensor":"s-a","value":1.5,"at":10},
		{"key":"k3","sensor":"s-b","value":0.5,"at":30}]`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"skipped":1,"written":1}` {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}
