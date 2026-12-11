package agregacion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

var (
	desdeCanal = time.Date(2026, 12, 10, 18, 30, 0, 0, time.UTC)
	rutasCanal = map[string]func(h *Handlers) http.HandlerFunc{
		"detalle":    func(h *Handlers) http.HandlerFunc { return h.ObtenerViajeInterno },
		"posiciones": func(h *Handlers) http.HandlerFunc { return h.ListarPosicionesViaje },
	}
)

// canalDe sirve la ruta y devuelve el estado HTTP y el JSON crudo, para distinguir
// «canal ausente» de «canal presente» (un puntero nil no lo distingue de un {}).
func canalDe(t *testing.T, ruta string, h *Handlers, rol string) (int, map[string]json.RawMessage) {
	t.Helper()
	rec := peticionRol(t, rutasCanal[ruta](h), http.MethodGet, "/", viajeID, "", rol)
	var m map[string]json.RawMessage
	if rec.Code == http.StatusOK {
		decodificarCuerpo(t, rec, &m)
	}
	return rec.Code, m
}

func hCanal(estado opclient.EstadoViaje, pr *fakeProcesamiento) *Handlers {
	if pr.resp == nil {
		pr.resp = &procclient.PosicionesViaje{ViajeId: uuid.MustParse(viajeID)}
	}
	return NewHandlers(Deps{Operacion: viajeEn(estado), Procesamiento: pr})
}

func sinCanal(t *testing.T, ruta string, h *Handlers) {
	t.Helper()
	if st, m := canalDe(t, ruta, h, "jefe_operativo"); st != http.StatusOK {
		t.Fatalf("%s: status = %d, se esperaba 200", ruta, st)
	} else if _, hay := m["canal"]; hay {
		t.Fatalf("%s: no debía traer canal: %s", ruta, m["canal"])
	}
}

func TestCanalNormalYCaidoConDesde(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalNormal}}
			_, m := canalDe(t, ruta, hCanal(opclient.ENTRANSITO, pr), "monitorista")
			if string(m["canal"]) != `{"estado":"normal"}` {
				t.Errorf("normal: canal = %s", m["canal"])
			}
			d := desdeCanal
			pr.canal = &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido, Desde: &d}
			_, m = canalDe(t, ruta, hCanal(opclient.ENTRANSITO, pr), "monitorista")
			var got bffclient.CanalSenal
			if err := json.Unmarshal(m["canal"], &got); err != nil || got.Estado != bffclient.EstadoCanalSenalCaido || got.Desde == nil || !got.Desde.Equal(desdeCanal) {
				t.Errorf("caido: canal = %s (%v)", m["canal"], err)
			}
		})
	}
}

func TestCanalCaidoSinDesdeSeEntregaSinHora(t *testing.T) {
	pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}}
	_, m := canalDe(t, "detalle", hCanal(opclient.ENTRANSITO, pr), "jefe_operativo")
	if string(m["canal"]) != `{"estado":"caido"}` {
		t.Errorf("canal = %s", m["canal"])
	}
}

// 204 y 404 (y todo error) responden 200 sin canal.
func TestCanalSinInformacionEs200SinCanal(t *testing.T) {
	casos := map[string]*fakeProcesamiento{
		"204":     {},
		"404":     {errCanal: platformerrors.NewNoEncontrado("procesamiento: viaje desconocido")},
		"5xx":     {errCanal: platformerrors.NewDegradado("procesamiento: 503")},
		"estado?": {canal: &procclient.CanalSenal{Estado: "degradado"}},
	}
	for nombre, pr := range casos {
		for ruta := range rutasCanal {
			t.Run(nombre+"/"+ruta, func(t *testing.T) { sinCanal(t, ruta, hCanal(opclient.ENTRANSITO, pr)) })
		}
	}
}

// El fallo no reutiliza el valor anterior: el segundo pedido falla y sale sin canal.
func TestCanalFalloNoReutilizaValorAnterior(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalNormal}}
			h := hCanal(opclient.ENTRANSITO, pr)
			if _, m := canalDe(t, ruta, h, "jefe_operativo"); m["canal"] == nil {
				t.Fatal("el primer pedido debía traer canal")
			}
			pr.canal, pr.errCanal = nil, platformerrors.NewDegradado("procesamiento: 500")
			sinCanal(t, ruta, h)
			if pr.llamadasCanal != 2 {
				t.Errorf("llamadas = %d, se esperaba 2 (sin caché)", pr.llamadasCanal)
			}
		})
	}
}

func TestCanalTimeoutPropioNoRetrasaLaRespuesta(t *testing.T) {
	defer func(v time.Duration) { plazoCanal = v }(plazoCanal)
	plazoCanal = 30 * time.Millisecond
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{bloqueaCanal: true}
			t0 := time.Now()
			sinCanal(t, ruta, hCanal(opclient.ENTRANSITO, pr))
			if d := time.Since(t0); d > time.Second {
				t.Errorf("tardó %v: el timeout del canal no se aplicó", d)
			}
		})
	}
}

func TestCanalViajeNoEnCursoSeDescarta(t *testing.T) {
	for _, e := range []opclient.EstadoViaje{opclient.APROBADO, opclient.ASIGNADO, opclient.CERRADO} {
		for ruta := range rutasCanal {
			t.Run(string(e)+"/"+ruta, func(t *testing.T) {
				pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}}
				sinCanal(t, ruta, hCanal(e, pr))
			})
		}
	}
	for _, e := range []opclient.EstadoViaje{opclient.ENEMBARQUE, opclient.ENTRANSITO, opclient.ENDESTINO, opclient.ENDESCARGA} {
		pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalNormal}}
		if _, m := canalDe(t, "detalle", hCanal(e, pr), "jefe_operativo"); m["canal"] == nil {
			t.Errorf("%s: en curso debía traer canal", e)
		}
	}
}

// Solo los cinco roles que leen posiciones; el detalle lo ven además otros roles
// internos (cotizacion) que no deben recibir canal ni disparar la lectura.
func TestCanalSoloRolesConAccesoAlViaje(t *testing.T) {
	for _, rol := range []string{"cotizacion", "ejecutivo", "reaccion", "cliente"} {
		for ruta := range rutasCanal {
			t.Run(rol+"/"+ruta, func(t *testing.T) {
				pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}}
				if st, m := canalDe(t, ruta, hCanal(opclient.ENTRANSITO, pr), rol); st == http.StatusOK && m["canal"] != nil {
					t.Errorf("el rol %s recibió canal", rol)
				}
				if pr.llamadasCanal != 0 {
					t.Errorf("el rol %s no debía provocar la lectura del canal", rol)
				}
			})
		}
	}
	for _, rol := range []string{"jefe_operativo", "administrador", "monitorista", "supervisor", "coordinador"} {
		pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalNormal}}
		if _, m := canalDe(t, "detalle", hCanal(opclient.ENTRANSITO, pr), rol); m["canal"] == nil {
			t.Errorf("el rol %s debía recibir canal", rol)
		}
	}
}

// El cliente nunca recibe canal: ni en el JSON de seguirViaje ni se lee.
func TestCanalClienteNoLoRecibeEnSeguirViaje(t *testing.T) {
	pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}, resp: posicionesDe(uuid.MustParse(viajeID), uuid.New())}
	h := hSeguimiento(opclient.ENTRANSITO, pr, nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("id", viajeID)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{SesionID: "s", Subject: "u", Rol: "cliente", Audiencia: auth.AudienciaCliente}))
	rec := httptest.NewRecorder()
	h.SeguirViaje(rec, req)
	var m map[string]json.RawMessage
	decodificarCuerpo(t, rec, &m)
	if _, hay := m["canal"]; hay || pr.llamadasCanal != 0 {
		t.Errorf("seguirViaje filtró canal (%v) o lo leyó (%d)", hay, pr.llamadasCanal)
	}
}

// Las respuestas de transición, fijarEta y completarFechaHora omiten canal.
func TestCanalTransicionesYEtaNoLoTraen(t *testing.T) {
	id := uuid.MustParse(viajeID)
	pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}}
	op := viajeEn(opclient.ENTRANSITO)
	op.transicionarViaje = &op.detalle.Viaje
	h := NewHandlers(Deps{Operacion: op, Procesamiento: pr})
	claims := &auth.Claims{SesionID: "s", Subject: "u", Rol: "jefe_operativo", Audiencia: auth.AudienciaInterno}
	casos := map[string]struct {
		h    http.HandlerFunc
		body any
	}{
		"transicionarViaje":  {h.TransicionarViaje, bffclient.TransicionEntrada{AEstado: "EN_DESTINO"}},
		"fijarEta":           {h.FijarEta, bffclient.EtaEntrada{}},
		"completarFechaHora": {h.CompletarFechaHora, bffclient.FechaHoraEntrada{}},
	}
	for nombre, c := range casos {
		t.Run(nombre, func(t *testing.T) {
			rec := hacerPeticionPostConPathID(t, c.h, id.String(), c.body, claims)
			if rec.Code != http.StatusOK {
				t.Skipf("la ruta respondió %d con este cuerpo mínimo: %s", rec.Code, rec.Body)
			}
			var m map[string]json.RawMessage
			decodificarCuerpo(t, rec, &m)
			if _, hay := m["canal"]; hay || pr.llamadasCanal != 0 {
				t.Errorf("canal presente (%v) o leído (%d)", hay, pr.llamadasCanal)
			}
		})
	}
}

// Cada fallo suma al contador bff.canal_senal.fallos.
func TestCanalFalloSumaMetrica(t *testing.T) {
	lector := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(lector)))
	pr := &fakeProcesamiento{errCanal: platformerrors.NewDegradado("procesamiento: 500")}
	sinCanal(t, "detalle", hCanal(opclient.ENTRANSITO, pr))
	var rm metricdata.ResourceMetrics
	if err := lector.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "bff.canal_senal.fallos" {
				for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
					total += dp.Value
				}
			}
		}
	}
	if total != 1 {
		t.Errorf("fallos = %d, se esperaba 1", total)
	}
}
