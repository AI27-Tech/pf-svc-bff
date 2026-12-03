package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// TestProcesamientoPropagaBearerYMapeaErrores: el Bearer del usuario viaja a
// procesamiento, la ruta lleva el id del viaje, y el status aguas abajo se
// traduce a la taxonomía de la plataforma.
func TestProcesamientoPropagaBearerYMapeaErrores(t *testing.T) {
	id := uuid.New()
	casos := []struct {
		status int
		cuerpo string
		quiere platformerrors.Category
	}{
		{http.StatusNotFound, `{}`, platformerrors.CategoryNoEncontrado},
		{http.StatusForbidden, `{}`, platformerrors.CategoryProhibido},
		{http.StatusUnauthorized, `{}`, platformerrors.CategoryNoAutorizado},
	}
	for _, c := range casos {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/viajes/"+id.String()+"/posiciones" || r.Header.Get("Authorization") != "Bearer t" {
				t.Errorf("ruta %q, Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.cuerpo))
		}))
		a, err := NewProcesamientoHTTP(srv.URL, nil)
		if err != nil {
			t.Fatalf("NewProcesamientoHTTP: %v", err)
		}
		_, err = a.ListarPosicionesViaje(context.Background(), "Bearer t", id)
		if got := platformerrors.AsCategory(err); got != c.quiere {
			t.Errorf("status %d: categoría %v, quiere %v", c.status, got, c.quiere)
		}
		srv.Close()
	}
}

// TestProcesamientoDevuelveLista: un 200 se decodifica tal cual.
func TestProcesamientoDevuelveLista(t *testing.T) {
	id := uuid.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"viaje_id":"` + id.String() + `","posiciones":[]}`))
	}))
	defer srv.Close()
	a, _ := NewProcesamientoHTTP(srv.URL, nil)
	got, err := a.ListarPosicionesViaje(context.Background(), "Bearer t", id)
	if err != nil || got.ViajeId != id || len(got.Posiciones) != 0 {
		t.Fatalf("got %+v err %v", got, err)
	}
}
