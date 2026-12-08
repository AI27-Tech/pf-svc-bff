package agregacion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// umbralFake es el doble del umbral de frescura de catalogos: cuenta lecturas y
// guarda el Bearer y el cuerpo recibidos.
type umbralFake struct {
	umbral     *catclient.UmbralFrescura
	umbralErr  error
	lecturas   int
	escrituras int
	bearerUmb  string
	entrada    catclient.UmbralFrescuraEntrada
}

func (f *umbralFake) ObtenerUmbralFrescura(_ context.Context, bearer string) (*catclient.UmbralFrescura, error) {
	f.lecturas++
	f.bearerUmb = bearer
	return f.umbral, f.umbralErr
}

func (f *umbralFake) FijarUmbralFrescura(_ context.Context, bearer string, body catclient.UmbralFrescuraEntrada) (*catclient.UmbralFrescura, error) {
	f.escrituras++
	f.bearerUmb, f.entrada = bearer, body
	if f.umbralErr != nil {
		return nil, f.umbralErr
	}
	return &catclient.UmbralFrescura{UmbralSegundos: body.UmbralSegundos}, nil
}

// alertaFake es el doble del tiempo de alerta de pérdida de señal (DEC-166 #5).
type alertaFake struct {
	alerta      *catclient.UmbralAlertaSinSenal
	alertaErr   error
	lecturasA   int
	escriturasA int
	bearerA     string
	entradaA    catclient.UmbralAlertaSinSenalEntrada
}

func (f *alertaFake) ObtenerUmbralAlertaSinSenal(_ context.Context, bearer string) (*catclient.UmbralAlertaSinSenal, error) {
	f.lecturasA++
	f.bearerA = bearer
	return f.alerta, f.alertaErr
}

func (f *alertaFake) FijarUmbralAlertaSinSenal(_ context.Context, bearer string, body catclient.UmbralAlertaSinSenalEntrada) (*catclient.UmbralAlertaSinSenal, error) {
	f.escriturasA++
	f.bearerA, f.entradaA = bearer, body
	if f.alertaErr != nil {
		return nil, f.alertaErr
	}
	return &catclient.UmbralAlertaSinSenal{UmbralSegundos: body.UmbralSegundos}, nil
}

var ahoraFijo = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func relojFijo() time.Time { return ahoraFijo }

// posicionesAt arma una respuesta de procesamiento con una posición por cada
// antigüedad dada, en ese orden. La primera lleva rumbo y velocidad en 0.
func posicionesAt(edades ...time.Duration) *procclient.PosicionesViaje {
	cero := 0.0
	out := &procclient.PosicionesViaje{ViajeId: uuid.New()}
	for i, e := range edades {
		p := procclient.PosicionUnidad{
			UnidadId: uuid.New(), Fuente: "motive", Objeto: "unidad",
			Lat: 19.4 + float64(i), Lon: -99.1, LocatedAt: ahoraFijo.Add(-e), ReceivedAt: ahoraFijo,
		}
		if i == 0 {
			p.Rumbo, p.Velocidad = &cero, &cero
		}
		out.Posiciones = append(out.Posiciones, p)
	}
	return out
}

func seguir(t *testing.T, h *Handlers) (*httptest.ResponseRecorder, bffclient.ViajeSeguimiento) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer tok-cliente")
	req.SetPathValue("id", viajeID)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{SesionID: "s", Subject: "u", Rol: "cliente", Audiencia: auth.AudienciaCliente}))
	rec := httptest.NewRecorder()
	h.SeguirViaje(rec, req)
	var out bffclient.ViajeSeguimiento
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("respuesta inválida: %v", err)
		}
	}
	return rec, out
}

func hSeguimiento(estado opclient.EstadoViaje, pr ProcesamientoPort, cat CatalogosPort) *Handlers {
	return NewHandlers(Deps{Operacion: viajeEn(estado), Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
}

// TestSeguirViajeFrescuraYOrden: en_vivo si la edad es <= umbral (borde
// incluido), stale si lo excede; orden 1..n en el orden de procesamiento; 0 de
// rumbo y velocidad se conserva; el Bearer del cliente viaja a procesamiento y
// al umbral.
func TestSeguirViajeFrescuraYOrden(t *testing.T) {
	pr := &fakeProcesamiento{resp: posicionesAt(60*time.Second, 300*time.Second, 301*time.Second)}
	cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
	rec, v := seguir(t, hSeguimiento(opclient.ENTRANSITO, pr, cat))
	if rec.Code != http.StatusOK || v.Posiciones == nil || len(*v.Posiciones) != 3 {
		t.Fatalf("status %d, posiciones %+v", rec.Code, v.Posiciones)
	}
	want := []bffclient.PosicionClienteFrescura{bffclient.EnVivo, bffclient.EnVivo, bffclient.Stale}
	for i, p := range *v.Posiciones {
		if p.Orden != i+1 || p.Frescura != want[i] {
			t.Errorf("posición %d: orden %d frescura %s, se esperaba %d %s", i, p.Orden, p.Frescura, i+1, want[i])
		}
	}
	p0 := (*v.Posiciones)[0]
	if p0.Rumbo == nil || *p0.Rumbo != 0 || p0.Velocidad == nil || *p0.Velocidad != 0 {
		t.Errorf("rumbo/velocidad 0 no se conservaron: %+v", p0)
	}
	if (*v.Posiciones)[1].Rumbo != nil {
		t.Error("rumbo ausente debe seguir ausente")
	}
	if pr.bearer != "Bearer tok-cliente" || cat.bearerUmb != "Bearer tok-cliente" {
		t.Errorf("bearer a procesamiento %q, a catalogos %q", pr.bearer, cat.bearerUmb)
	}
	if v.Posicion != nil {
		t.Error("`posicion` (obsoleta) no se llena")
	}
}

// TestSeguirViajeUmbralNoDisponibleEsStale: sin umbral (error o catalogos nil)
// ninguna posición es en_vivo (DEC-159 #11), aunque sea de hace un segundo.
func TestSeguirViajeUmbralNoDisponibleEsStale(t *testing.T) {
	casos := map[string]CatalogosPort{
		"error":      &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}},
		"valor 0":    &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{}}},
		"sin puerto": nil,
	}
	for nombre, cat := range casos {
		t.Run(nombre, func(t *testing.T) {
			pr := &fakeProcesamiento{resp: posicionesAt(time.Second)}
			rec, v := seguir(t, hSeguimiento(opclient.ENTRANSITO, pr, cat))
			if rec.Code != http.StatusOK || v.Posiciones == nil || (*v.Posiciones)[0].Frescura != bffclient.Stale {
				t.Fatalf("status %d, posiciones %+v", rec.Code, v.Posiciones)
			}
		})
	}
}

// TestSeguirViajeCacheDelUmbral: dentro del TTL no se vuelve a leer catalogos;
// vencido el TTL sí; y si falla tras vencer no se reutiliza el valor viejo.
func TestSeguirViajeCacheDelUmbral(t *testing.T) {
	ahora := ahoraFijo
	pr := &fakeProcesamiento{resp: posicionesAt(time.Second)}
	cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
	h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: pr, Catalogos: cat, Reloj: func() time.Time { return ahora }})

	seguir(t, h)
	ahora = ahora.Add(TTLUmbralFrescura - time.Second)
	seguir(t, h)
	if cat.lecturas != 1 {
		t.Fatalf("lecturas dentro del TTL = %d, se esperaba 1", cat.lecturas)
	}
	ahora = ahora.Add(2 * time.Second)
	cat.umbralErr = errors.New("caído")
	_, v := seguir(t, h)
	if cat.lecturas != 2 || (*v.Posiciones)[0].Frescura != bffclient.Stale {
		t.Fatalf("tras vencer: lecturas %d, frescura %s", cat.lecturas, (*v.Posiciones)[0].Frescura)
	}
}

// TestSeguirViajeNoExponeCamposInternos: el JSON del cliente no trae unidad_id,
// vehicle_id, payload ni identificadores de la unidad.
func TestSeguirViajeNoExponeCamposInternos(t *testing.T) {
	resp := posicionesAt(time.Second)
	pr := &fakeProcesamiento{resp: resp}
	cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
	rec, _ := seguir(t, hSeguimiento(opclient.ENTRANSITO, pr, cat))
	cuerpo := rec.Body.String()
	for _, prohibido := range []string{"unidad_id", "vehicle_id", "payload", "received_at", "fuente", "estado_vehiculo", resp.Posiciones[0].UnidadId.String()} {
		if strings.Contains(cuerpo, prohibido) {
			t.Errorf("el JSON del cliente contiene %q: %s", prohibido, cuerpo)
		}
	}
}

// TestSeguirViajeDegradaSinPosiciones: procesamiento caído o ausente no tumba el
// seguimiento; sale con hito y sin `posiciones`.
func TestSeguirViajeDegradaSinPosiciones(t *testing.T) {
	cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
	casos := map[string]ProcesamientoPort{
		"error":      &fakeProcesamiento{err: errors.New("tracking caído")},
		"resp nil":   &fakeProcesamiento{},
		"puerto nil": nil,
	}
	for nombre, pr := range casos {
		t.Run(nombre, func(t *testing.T) {
			rec, v := seguir(t, hSeguimiento(opclient.ENTRANSITO, pr, cat))
			if rec.Code != http.StatusOK || v.Posiciones != nil || v.Hito.Estado == "" {
				t.Fatalf("status %d, posiciones %v, hito %q", rec.Code, v.Posiciones, v.Hito.Estado)
			}
			if strings.Contains(rec.Body.String(), `"posiciones"`) {
				t.Error("`posiciones` debe omitirse al degradar")
			}
		})
	}
}

// TestSeguirViajeSoloEnCursoLlamaAProcesamiento: los cuatro estados en curso
// consultan; cualquier otro no toca procesamiento ni catalogos.
func TestSeguirViajeSoloEnCursoLlamaAProcesamiento(t *testing.T) {
	casos := map[opclient.EstadoViaje]int{
		opclient.ENEMBARQUE: 1, opclient.ENTRANSITO: 1, opclient.ENDESTINO: 1, opclient.ENDESCARGA: 1,
		opclient.ASIGNADO: 0, opclient.APTOPARASALIDA: 0, opclient.PATRULLAENCAMINO: 0, opclient.CERRADO: 0, opclient.CANCELADOPORCLIENTE: 0,
	}
	for estado, want := range casos {
		t.Run(string(estado), func(t *testing.T) {
			pr := &fakeProcesamiento{resp: posicionesAt(time.Second)}
			cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
			rec, v := seguir(t, hSeguimiento(estado, pr, cat))
			if rec.Code != http.StatusOK || pr.llamadas != want || (want == 0 && (v.Posiciones != nil || cat.lecturas != 0)) {
				t.Fatalf("status %d, llamadas %d (se esperaban %d), posiciones %v", rec.Code, pr.llamadas, want, v.Posiciones)
			}
		})
	}
}

// TestUmbralFrescuraRutas: lectura interna para todo rol interno, 403 al
// cliente; escritura solo administrador y coordinador.
func TestUmbralFrescuraRutas(t *testing.T) {
	nuevo := func() (*Handlers, *fakeCatalogos) {
		c := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
		return NewHandlers(Deps{Catalogos: c, Reloj: relojFijo}), c
	}
	lecturas := map[string]int{"monitorista": 200, "jefe_operativo": 200, "ejecutivo": 200, "administrador": 200, "reaccion": 200, "cliente": 403}
	for rol, want := range lecturas {
		t.Run("GET "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.ObtenerUmbralFrescura, http.MethodGet, "/", "", "", rol)
			if rec.Code != want || (want == 403 && c.lecturas != 0) {
				t.Fatalf("status %d, se esperaba %d", rec.Code, want)
			}
		})
	}
	escrituras := map[string]int{"administrador": 200, "coordinador": 200, "supervisor": 403, "monitorista": 403, "jefe_operativo": 403, "reaccion": 403, "cliente": 403}
	for rol, want := range escrituras {
		t.Run("PUT "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":120}`, rol)
			if rec.Code != want {
				t.Fatalf("status %d, se esperaba %d: %s", rec.Code, want, rec.Body)
			}
			if (want == 200) != (c.escrituras == 1) || (want == 200 && c.entrada.UmbralSegundos != 120) {
				t.Fatalf("escrituras %d, entrada %+v", c.escrituras, c.entrada)
			}
		})
	}
}

// TestFijarUmbralActualizaLaCache: tras el PUT, la frescura usa el valor nuevo
// sin esperar el TTL ni leer catalogos.
func TestFijarUmbralActualizaLaCache(t *testing.T) {
	pr := &fakeProcesamiento{resp: posicionesAt(200 * time.Second)}
	cat := &fakeCatalogos{}
	h := hSeguimiento(opclient.ENTRANSITO, pr, cat)
	if rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":60}`, "administrador"); rec.Code != 200 {
		t.Fatalf("PUT = %d", rec.Code)
	}
	_, v := seguir(t, h)
	if (*v.Posiciones)[0].Frescura != bffclient.Stale || cat.lecturas != 0 {
		t.Fatalf("frescura %s, lecturas %d", (*v.Posiciones)[0].Frescura, cat.lecturas)
	}
}

// TestSeguirViajeErrorDeCatalogosEsStaleSinCachearElError: un error de catalogos
// (p. ej. rechazo al Bearer del cliente) no tumba el seguimiento, deja todo
// stale y no se cachea: la siguiente petición vuelve a leer.
func TestSeguirViajeErrorDeCatalogosEsStaleSinCachearElError(t *testing.T) {
	pr := &fakeProcesamiento{resp: posicionesAt(time.Second, 2*time.Second)}
	cat := &fakeCatalogos{umbralFake: umbralFake{umbralErr: platformerrors.NewProhibido("sin permiso")}}
	h := hSeguimiento(opclient.ENTRANSITO, pr, cat)
	for i := 1; i <= 2; i++ {
		rec, v := seguir(t, h)
		if rec.Code != http.StatusOK || v.Posiciones == nil || len(*v.Posiciones) != 2 {
			t.Fatalf("petición %d: status %d, posiciones %+v", i, rec.Code, v.Posiciones)
		}
		for _, p := range *v.Posiciones {
			if p.Frescura != bffclient.Stale {
				t.Errorf("petición %d: frescura %s, se esperaba stale", i, p.Frescura)
			}
		}
		if cat.lecturas != i {
			t.Errorf("petición %d: lecturas %d, el error no debe cachearse", i, cat.lecturas)
		}
	}
}

// TestSeguirViajeSinPosicionesNoLlamaACatalogos: procesamiento responde vacío,
// no hay frescura que calcular y no se lee el umbral.
func TestSeguirViajeSinPosicionesNoLlamaACatalogos(t *testing.T) {
	pr := &fakeProcesamiento{resp: &procclient.PosicionesViaje{ViajeId: uuid.New()}}
	cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
	rec, v := seguir(t, hSeguimiento(opclient.ENTRANSITO, pr, cat))
	if rec.Code != http.StatusOK || v.Posiciones != nil || cat.lecturas != 0 {
		t.Fatalf("status %d, posiciones %v, lecturas %d", rec.Code, v.Posiciones, cat.lecturas)
	}
}

// TestFijarUmbralPropagaElRechazoDeCatalogos: la validación del valor es de
// catalogos; su 400 llega tal cual al llamador.
func TestFijarUmbralPropagaElRechazoDeCatalogos(t *testing.T) {
	c := &fakeCatalogos{umbralFake: umbralFake{umbralErr: platformerrors.NewValidacion("umbral_segundos debe ser >= 1")}}
	h := NewHandlers(Deps{Catalogos: c, Reloj: relojFijo})
	rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":0}`, "administrador")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, se esperaba 400: %s", rec.Code, rec.Body)
	}
}

// TestUmbralAlertaSinSenalRutas: lectura interna para todo rol interno, 403 al
// cliente; escritura solo administrador y coordinador, sin llamar a catalogos
// cuando el rol no alcanza, con Bearer y cuerpo reenviados.
func TestUmbralAlertaSinSenalRutas(t *testing.T) {
	nuevo := func() (*Handlers, *fakeCatalogos) {
		c := &fakeCatalogos{alertaFake: alertaFake{alerta: &catclient.UmbralAlertaSinSenal{UmbralSegundos: 60}}}
		return NewHandlers(Deps{Catalogos: c, Reloj: relojFijo}), c
	}
	lecturas := map[string]int{"monitorista": 200, "supervisor": 200, "coordinador": 200, "jefe_operativo": 200, "ejecutivo": 200, "administrador": 200, "reaccion": 200, "cliente": 403}
	for rol, want := range lecturas {
		t.Run("GET "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.ObtenerUmbralAlertaSinSenal, http.MethodGet, "/", "", "", rol)
			if rec.Code != want || (want == 403) != (c.lecturasA == 0) {
				t.Fatalf("status %d (se esperaba %d), lecturas %d", rec.Code, want, c.lecturasA)
			}
		})
	}
	escrituras := map[string]int{"administrador": 200, "coordinador": 200, "supervisor": 403, "ejecutivo": 403, "monitorista": 403, "jefe_operativo": 403, "reaccion": 403, "cliente": 403}
	for rol, want := range escrituras {
		t.Run("PUT "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.FijarUmbralAlertaSinSenal, http.MethodPut, "/", "", `{"umbral_segundos":90}`, rol)
			if rec.Code != want {
				t.Fatalf("status %d, se esperaba %d: %s", rec.Code, want, rec.Body)
			}
			if (want == 200) != (c.escriturasA == 1) || (want == 200 && c.entradaA.UmbralSegundos != 90) {
				t.Fatalf("escrituras %d, entrada %+v", c.escriturasA, c.entradaA)
			}
		})
	}
}

// TestFijarUmbralAlertaSinSenalPropagaElRechazoDeCatalogos: el 400 de
// catalogos llega tal cual al llamador.
func TestFijarUmbralAlertaSinSenalPropagaElRechazoDeCatalogos(t *testing.T) {
	c := &fakeCatalogos{alertaFake: alertaFake{alertaErr: platformerrors.NewValidacion("umbral_segundos debe ser >= 1")}}
	h := NewHandlers(Deps{Catalogos: c, Reloj: relojFijo})
	rec := peticionRol(t, h.FijarUmbralAlertaSinSenal, http.MethodPut, "/", "", `{"umbral_segundos":0}`, "administrador")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, se esperaba 400: %s", rec.Code, rec.Body)
	}
}
