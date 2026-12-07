package http

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
)

// TestCatalogosUmbralFrescura: GET y PUT llegan a la ruta del contrato con el
// Bearer del usuario, el PUT lleva el cuerpo y un 403 aguas abajo es Prohibido.
func TestCatalogosUmbralFrescura(t *testing.T) {
	var metodo, cuerpo string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		metodo, cuerpo = r.Method, string(b)
		if r.URL.Path != "/api/v1/parametros/frescura-posicion" || r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("ruta %q, Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"umbral_segundos":120}`))
	}))
	defer srv.Close()
	a, err := NewCatalogosHTTP(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.ObtenerUmbralFrescura(context.Background(), "Bearer t")
	if err != nil || metodo != http.MethodGet || u.UmbralSegundos != 120 {
		t.Fatalf("GET: %+v %v método %s", u, err, metodo)
	}
	u, err = a.FijarUmbralFrescura(context.Background(), "Bearer t", catclient.UmbralFrescuraEntrada{UmbralSegundos: 120})
	if err != nil || metodo != http.MethodPut || cuerpo != `{"umbral_segundos":120}` || u.UmbralSegundos != 120 {
		t.Fatalf("PUT: %+v %v método %s cuerpo %s", u, err, metodo, cuerpo)
	}
	status = http.StatusForbidden
	if _, err = a.ObtenerUmbralFrescura(context.Background(), "Bearer t"); platformerrors.AsCategory(err) != platformerrors.CategoryProhibido {
		t.Errorf("403: categoría %v", platformerrors.AsCategory(err))
	}
}

// TestCatalogosUmbralAlertaSinSenal: GET y PUT llegan a la ruta del contrato con
// el Bearer del usuario y el PUT lleva el cuerpo.
func TestCatalogosUmbralAlertaSinSenal(t *testing.T) {
	var metodo, cuerpo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		metodo, cuerpo = r.Method, string(b)
		if r.URL.Path != "/api/v1/parametros/alerta-sin-senal" || r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("ruta %q, Authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"umbral_segundos":90}`))
	}))
	defer srv.Close()
	a, err := NewCatalogosHTTP(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.ObtenerUmbralAlertaSinSenal(context.Background(), "Bearer t")
	if err != nil || metodo != http.MethodGet || u.UmbralSegundos != 90 {
		t.Fatalf("GET: %+v %v método %s", u, err, metodo)
	}
	u, err = a.FijarUmbralAlertaSinSenal(context.Background(), "Bearer t", catclient.UmbralAlertaSinSenalEntrada{UmbralSegundos: 90})
	if err != nil || metodo != http.MethodPut || cuerpo != `{"umbral_segundos":90}` || u.UmbralSegundos != 90 {
		t.Fatalf("PUT: %+v %v método %s cuerpo %s", u, err, metodo, cuerpo)
	}
}
