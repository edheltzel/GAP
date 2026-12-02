package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestMCPServerCatalogDoesNotRedirectOrForwardBearer(t *testing.T) {
	a, _ := mcpReadFixture(t)
	var contacts atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { contacts.Add(1) }))
	defer other.Close()
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("forwarded bearer")
		}
		http.Redirect(w, r, other.URL, 302)
	}))
	defer catalog.Close()
	a.catalog = func(ctx context.Context) ([]byte, error) { return gapCatalogHTTP(ctx, catalog.URL, gapCatalogClient()) }
	t.Setenv("GAP_MCP_TOKEN", "private")
	if _, e := a.search(t.Context(), "fixture"); e == nil || contacts.Load() != 0 {
		t.Fatal(e, contacts.Load())
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("forwarded bearer")
		}
		b, _ := os.ReadFile(filepath.Join(a.Project.Source, "catalog.toml"))
		w.Write(b)
	}))
	defer plain.Close()
	a.catalog = func(ctx context.Context) ([]byte, error) { return gapCatalogHTTP(ctx, plain.URL, gapCatalogClient()) }
	res, e := a.search(t.Context(), "fixture")
	if e != nil || len(res.Matches) != 1 {
		t.Fatal(res, e)
	}
}
