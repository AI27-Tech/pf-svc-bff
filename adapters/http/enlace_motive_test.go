package http

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

const enlaceJSON = `{"id":"` + "11111111-1111-1111-1111-111111111111" + `","fuente":"motive","vehicle_id":"M-1","vehiculo_id":"22222222-2222-2222-2222-222222222222","vigente_desde":"2026-12-04T10:00:00Z","vigente_hasta":null,"causa_cierre":null}`

// TestCatalogosEnlaceMotive: método, ruta, Bearer y cuerpo llegan a catalogos;
// 201/200/204 son éxito y 400/404/409 se traducen con el código del 409.
func TestCatalogosEnlaceMotive(t *testing.T) {
	id := uuid.New()
	var metodo, ruta, cuerpo string
	status, resp := http.StatusOK, enlaceJSON
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		metodo, ruta, cuerpo = r.Method, r.URL.Path, string(b)
		if r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("Authorization %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status != http.StatusNoContent {
			_, _ = w.Write([]byte(resp))
		}
	}))
	defer srv.Close()
	a, err := NewCatalogosHTTP(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, in := context.Background(), catclient.EnlaceMotiveEntrada{VehicleId: "M-1"}
	rutaEsperada := "/api/v1/vehiculos/" + id.String() + "/enlace-motive"

	status = http.StatusCreated
	if e, err := a.CrearEnlaceMotive(ctx, "Bearer t", id, in); err != nil || e.VehicleId != "M-1" || metodo != http.MethodPost || ruta != rutaEsperada || cuerpo != `{"vehicle_id":"M-1"}` {
		t.Fatalf("crear: %+v %v %s %s %s", e, err, metodo, ruta, cuerpo)
	}
	status = http.StatusOK
	if e, err := a.CambiarEnlaceMotive(ctx, "Bearer t", id, in); err != nil || e.VigenteHasta != nil || metodo != http.MethodPut || ruta != rutaEsperada {
		t.Fatalf("cambiar: %+v %v %s", e, err, metodo)
	}
	resp = `{"vehiculo_id":"` + id.String() + `","vigente":null,"historia":[]}`
	if e, err := a.ObtenerEnlaceMotiveVehiculo(ctx, "Bearer t", id); err != nil || e.Vigente != nil || metodo != http.MethodGet || ruta != rutaEsperada {
		t.Fatalf("obtener: %+v %v %s", e, err, metodo)
	}
	status = http.StatusNoContent
	if err := a.QuitarEnlaceMotive(ctx, "Bearer t", id); err != nil || metodo != http.MethodDelete || ruta != rutaEsperada {
		t.Fatalf("quitar: %v %s", err, metodo)
	}
	resp, status = `{"items":[],"cursor_siguiente":null}`, http.StatusOK
	if p, err := a.ListarEnlacesMotive(ctx, "Bearer t", catclient.ListarEnlacesMotiveParams{}); err != nil || p.Items == nil || ruta != "/api/v1/enlaces-motive" {
		t.Fatalf("listar: %+v %v %s", p, err, ruta)
	}

	casos := []struct {
		status int
		cuerpo string
		quiere platformerrors.Category
		codigo string
	}{
		{http.StatusBadRequest, `{"codigo":"solicitud_invalida","mensaje":"x"}`, platformerrors.CategoryValidacion, ""},
		{http.StatusNotFound, `{"codigo":"no_encontrado","mensaje":"x"}`, platformerrors.CategoryNoEncontrado, ""},
		{http.StatusConflict, `{"codigo":"vehicle_id_ya_enlazado","mensaje":"x"}`, platformerrors.CategoryConflicto, "vehicle_id_ya_enlazado"},
	}
	for _, c := range casos {
		status, resp = c.status, c.cuerpo
		for nombre, err := range map[string]error{
			"crear":   func() error { _, e := a.CrearEnlaceMotive(ctx, "Bearer t", id, in); return e }(),
			"cambiar": func() error { _, e := a.CambiarEnlaceMotive(ctx, "Bearer t", id, in); return e }(),
			"quitar":  a.QuitarEnlaceMotive(ctx, "Bearer t", id),
		} {
			if nombre == "quitar" && c.status == http.StatusConflict {
				continue // el contrato de quitar no tiene 409
			}
			if got := platformerrors.AsCategory(err); got != c.quiere {
				t.Errorf("%s %d: categoría %v, quiere %v", nombre, c.status, got, c.quiere)
			}
			if nombre == "crear" && platformerrors.CodigoDe(err) != c.codigo && c.codigo != "" {
				t.Errorf("crear %d: código %q, quiere %q", c.status, platformerrors.CodigoDe(err), c.codigo)
			}
		}
	}
}

// TestProcesamientoSinEnlazar: ruta, Bearer y cursor llegan a procesamiento y el
// cuerpo se decodifica, con `number` nulo.
func TestProcesamientoSinEnlazar(t *testing.T) {
	var ruta, cursor string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ruta, cursor = r.URL.Path, r.URL.Query().Get("cursor")
		if r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("Authorization %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"fuente":"motive","vehicle_id":"v1","number":null,"vin":null,"primera_muestra_en":"2026-12-04T10:00:00Z","ultima_muestra_en":"2026-12-04T10:00:00Z"}],"cursor_siguiente":"sig"}`))
	}))
	defer srv.Close()
	a, _ := NewProcesamientoHTTP(srv.URL, nil)
	c := "c0"
	p, err := a.ListarVehiculosMotiveSinEnlazar(context.Background(), "Bearer t", procclient.ListarVehiculosMotiveSinEnlazarParams{Cursor: &c})
	if err != nil || ruta != "/api/v1/vehiculos-motive/sin-enlazar" || cursor != "c0" || len(p.Items) != 1 || p.Items[0].Number != nil || *p.CursorSiguiente != "sig" {
		t.Fatalf("got %+v err %v ruta %s cursor %s", p, err, ruta, cursor)
	}
}
