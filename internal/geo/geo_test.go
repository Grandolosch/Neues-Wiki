package geo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearch(t *testing.T) {
	calls, status := 0, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/search" || r.URL.Query().Get("q") != "Bad Ems" || r.UserAgent() == "" {
			t.Error(r.URL, r.UserAgent())
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`[{"lat":"50.33","lon":"7.71","display_name":"Bad Ems, Deutschland","address":{"state":"Rheinland-Pfalz","country":"Deutschland"}},{"lat":"x","lon":"1"}]`))
	}))
	defer srv.Close()
	s := New(srv.URL + "/")
	s.pause = 0
	for range 2 {
		list, err := s.Search(context.Background(), " Bad  Ems ")
		if err != nil || len(list) != 1 || list[0].Lat != 50.33 || len(list[0].Regions) != 2 || list[0].Regions[0] != "Rheinland-Pfalz" {
			t.Fatal(list, err)
		}
	}
	if calls != 1 {
		t.Error("die zweite Anfrage muss aus dem Speicher kommen")
	}
	status = 503
	clear(s.cache)
	if _, err := s.Search(context.Background(), "Bad Ems"); !errors.Is(err, ErrUnreachable) {
		t.Error(err)
	}
}
