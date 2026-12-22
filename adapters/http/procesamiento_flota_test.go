package http

import (
	"bytes"
	"context"
	"log/slog"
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

// Con el transporte caído el log (y el cuerpo) no llevan la URL de net/http: ni
// los 150 cliente_id, ni el cursor, ni el host. Usa el adaptador real contra un
// servidor cerrado, no un fake con un error ya limpio.
func TestFlotaTransporteCaidoNoFiltraAlcanceNiCursorEnLogs(t *testing.T) {
	var buf bytes.Buffer
	previo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previo) })

	srv := httptest.NewServer(http.NotFoundHandler())
	a, _ := NewProcesamientoHTTP(srv.URL, nil)
	host := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	ids := make([]idclient.Id, 150)
	for i := range ids {
		ids[i] = uuid.New()
	}
	const cursor = "CURSOR-SECRETO-xyz"
	h := agregacion.NewHandlers(agregacion.Deps{Identidad: misClientesFake{ids: ids}, Procesamiento: a})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/flota/estado-vivo?cursor="+cursor, nil)
	req.Header.Set("Authorization", "Bearer tok")
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{Subject: "u", Rol: "monitorista", Audiencia: auth.AudienciaInterno, SesionID: "s"}))
	rec := httptest.NewRecorder()
	h.ListarEstadoVivoFlota(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
	log := buf.String()
	if !strings.Contains(log, "motivo=red") {
		t.Fatalf("la prueba no capturó el WARN de caída: %q", log)
	}
	prohibidos := append([]string{cursor, host, "127.0.0.1", "cliente_id"}, func() []string {
		s := make([]string, len(ids))
		for i, id := range ids {
			s[i] = id.String()
		}
		return s
	}()...)
	for _, p := range prohibidos {
		if strings.Contains(log, p) || strings.Contains(rec.Body.String(), p) {
			t.Fatalf("%q aparece en el log o en la respuesta: %s", p, log)
		}
	}
}
