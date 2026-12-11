package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/AI27-Tech/pf-svc-bff/internal/agregacion"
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

// TestProcesamientoObtenerCanalViaje: decide por StatusCode. 200 devuelve el
// canal, 204 es (nil, nil) y todo lo demás (404, 5xx, 200 sin JSON) es error: un
// 5xx también deja JSON200 nulo y no debe leerse como «no afectado».
func TestProcesamientoObtenerCanalViaje(t *testing.T) {
	id := uuid.New()
	casos := []struct {
		nombre, tipo, cuerpo string
		status               int
		canal, falla         bool
	}{
		{"200", "application/json", `{"estado":"caido","desde":"2026-12-10T18:30:00Z"}`, 200, true, false},
		{"204", "", "", 204, false, false},
		{"404", "application/json", `{}`, 404, false, true},
		{"500", "application/json", `{}`, 500, false, true},
		{"503 sin cuerpo", "", "", 503, false, true},
		{"200 sin Content-Type JSON", "text/plain", `ok`, 200, false, true},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/viajes/"+id.String()+"/canal" || r.Header.Get("Authorization") != "Bearer t" {
					t.Errorf("ruta %q, Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
				}
				if c.tipo != "" {
					w.Header().Set("Content-Type", c.tipo)
				}
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.cuerpo))
			}))
			defer srv.Close()
			a, _ := NewProcesamientoHTTP(srv.URL, nil)
			got, err := a.ObtenerCanalViaje(context.Background(), "Bearer t", id)
			if (err != nil) != c.falla || (got != nil) != c.canal {
				t.Fatalf("got %+v err %v", got, err)
			}
			if sinJSON := c.nombre == "200 sin Content-Type JSON"; sinJSON != (platformerrors.CodigoDe(err) == agregacion.CodigoCanalSinJSON) {
				t.Errorf("código del error = %q (sin JSON esperado: %v)", platformerrors.CodigoDe(err), sinJSON)
			}
		})
	}
}
