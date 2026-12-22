package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	idclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/identidad"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/AI27-Tech/pf-svc-bff/internal/agregacion"
	"github.com/google/uuid"
)

func procParams() procclient.ListarEstadoVivoFlotaParams {
	return procclient.ListarEstadoVivoFlotaParams{Alcance: procclient.AlcanceFlotaTodos}
}

// misClientesFake solo responde ObtenerMiAlcance; cualquier otro método del puerto
// (nil embebido) haría pánico y delataría una llamada inesperada.
type misClientesFake struct {
	agregacion.IdentidadPort
	ids []idclient.Id
}

func (f misClientesFake) ObtenerMiAlcance(context.Context) (*idclient.MiAlcance, error) {
	return &idclient.MiAlcance{ClientesEfectivosIds: f.ids}, nil
}

// Cadena completa con el adaptador HTTP real contra un procesamiento falso: a
// procesamiento llega SOLO el alcance del token, aunque la petición pública
// traiga `alcance=todos&cliente_id=...`; el cursor viaja opaco y el Bearer del
// usuario se propaga.
func TestFlotaDeExtremoAExtremoNoReenviaAlcanceDeLaPeticion(t *testing.T) {
	mio, ajeno := uuid.New(), uuid.New()
	var query url.Values
	var ruta, auth_ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ruta, query, auth_ = r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"generado_en":"2026-12-22T10:00:00Z","viajes":[],"cursor_siguiente":"sig/+=="}`))
	}))
	defer srv.Close()
	a, err := NewProcesamientoHTTP(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := agregacion.NewHandlers(agregacion.Deps{Identidad: misClientesFake{ids: []idclient.Id{mio}}, Procesamiento: a})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/flota/estado-vivo?alcance=todos&cliente_id="+ajeno.String()+"&cursor=c%2F1%3D", nil)
	req.Header.Set("Authorization", "Bearer tok")
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{Subject: "u", Rol: "monitorista", Audiencia: auth.AudienciaInterno, SesionID: "s"}))
	rec := httptest.NewRecorder()
	h.ListarEstadoVivoFlota(rec, req)

	if rec.Code != 200 || ruta != "/api/v1/flota/estado-vivo" || auth_ != "Bearer tok" {
		t.Fatalf("status %d ruta %q auth %q cuerpo %s", rec.Code, ruta, auth_, rec.Body)
	}
	if got := query["alcance"]; len(got) != 1 || got[0] != "clientes" {
		t.Errorf("alcance = %v, debía ser clientes (del token)", got)
	}
	if got := query["cliente_id"]; len(got) != 1 || got[0] != mio.String() {
		t.Errorf("cliente_id = %v, debía ser solo el del token %s", got, mio)
	}
	if got := query.Get("cursor"); got != "c/1=" {
		t.Errorf("cursor = %q, debía viajar tal cual", got)
	}
	if !strings.Contains(rec.Body.String(), `"cursor_siguiente":"sig/+=="`) {
		t.Errorf("el cursor de salida debe volver opaco: %s", rec.Body)
	}
}

// Mapeo del adaptador: un status que no es 200, o un 200 sin JSON, es error (nunca página vacía).
func TestProcesamientoFlotaMapeaErrores(t *testing.T) {
	casos := []struct {
		status int
		ct     string
		quiere platformerrors.Category
	}{
		{http.StatusBadRequest, "application/json", platformerrors.CategoryValidacion},
		{http.StatusForbidden, "application/json", platformerrors.CategoryProhibido},
		{http.StatusInternalServerError, "application/json", platformerrors.CategoryRoto},
		{http.StatusOK, "text/plain", platformerrors.CategoryRoto},
	}
	for _, c := range casos {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", c.ct)
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(`{}`))
		}))
		a, _ := NewProcesamientoHTTP(srv.URL, nil)
		_, err := a.ListarEstadoVivoFlota(context.Background(), "Bearer t", procParams())
		if got := platformerrors.AsCategory(err); got != c.quiere {
			t.Errorf("status %d: categoría %v, quiere %v", c.status, got, c.quiere)
		}
		srv.Close()
	}
	// Servidor caído: transporte → degradado.
	srv := httptest.NewServer(http.NotFoundHandler())
	a, _ := NewProcesamientoHTTP(srv.URL, nil)
	srv.Close()
	if _, err := a.ListarEstadoVivoFlota(context.Background(), "Bearer t", procParams()); platformerrors.AsCategory(err) != platformerrors.CategoryDegradado {
		t.Errorf("servidor caído: %v", err)
	}
}
