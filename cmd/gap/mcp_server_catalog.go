package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

const gapPublishedCatalog = "https://raw.githubusercontent.com/edheltzel/GAP/master/catalog.toml"

func gapCatalogClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: 5 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func gapCatalogHTTP(ctx context.Context, source string, client *http.Client) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if e != nil {
		return nil, e
	}
	res, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("catalog fetch failed")
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (2<<20)+1))
	if e != nil || len(b) > 2<<20 {
		return nil, errors.New("catalog exceeds the read limit")
	}
	return b, nil
}
func (a gapReadApp) catalogMatches(ctx context.Context, query string) ([]catalogEntry, map[string]bool, error) {
	read := a.catalog
	if read == nil {
		read = func(ctx context.Context) ([]byte, error) {
			return gapCatalogHTTP(ctx, gapPublishedCatalog, gapCatalogClient())
		}
	}
	b, e := read(ctx)
	if e != nil {
		return nil, nil, e
	}
	list, e := parseCatalog(string(b))
	if e != nil {
		return nil, nil, e
	}
	d, e := readDistro(a.Project.Source)
	if e != nil {
		return nil, nil, e
	}
	ids := map[string]bool{}
	for id := range d.Components {
		ids[id] = true
	}
	matches := searchCatalog(list, query)
	if len(matches) > 500 {
		return nil, nil, errors.New("too many catalog matches")
	}
	return matches, ids, nil
}
