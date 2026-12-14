package agregacion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// El proveedor de métricas global solo se fija una vez (el instrumento de canal.go
// se creó en init), así que todas las pruebas comparten un lector y comparan deltas.
var (
	lectorCanal     = sdkmetric.NewManualReader()
	unaVezMetricas  sync.Once
	errPruebaTiempo = platformerrors.NewDegradado("prueba: sincronía no alcanzada")
)

// fallosCanalPorMotivo devuelve el acumulado de bff.canal_senal.fallos por motivo.
func fallosCanalPorMotivo(t *testing.T) map[string]int64 {
	t.Helper()
	unaVezMetricas.Do(func() { otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(lectorCanal))) })
	var rm metricdata.ResourceMetrics
	if err := lectorCanal.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "bff.canal_senal.fallos" {
				continue
			}
			for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
				motivo, _ := dp.Attributes.Value("motivo")
				out[motivo.AsString()] += dp.Value
			}
		}
	}
	return out
}

// delta de fallos por motivo causado por f.
func conDeltaFallos(t *testing.T, f func()) map[string]int64 {
	t.Helper()
	antes := fallosCanalPorMotivo(t)
	f()
	d := map[string]int64{}
	for k, v := range fallosCanalPorMotivo(t) {
		if v != antes[k] {
			d[k] = v - antes[k]
		}
	}
	return d
}

// esperar bloquea hasta que ch se cierre (true) o pasan 2 s (false). Una lectura
// que dependa de que el canal arranque no avanza si el canal corre en serie.
func esperar(ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

// operacionSincronizada es operacion.ObtenerViaje que no regresa hasta que el
// canal arrancó: prueba determinista de que ambas lecturas corren en paralelo.
type operacionSincronizada struct {
	*fakeOperacion
	canalIniciado chan struct{}
	antesDeVolver func() // opcional: p. ej. cancelar la petición del cliente
}

func (o *operacionSincronizada) ObtenerViaje(ctx context.Context, id opclient.Id) (*opclient.ViajeDetalle, error) {
	if !esperar(o.canalIniciado) {
		return nil, errPruebaTiempo
	}
	if o.antesDeVolver != nil {
		o.antesDeVolver()
	}
	return o.fakeOperacion.ObtenerViaje(ctx, id)
}

func hSincronizado(estado opclient.EstadoViaje, pr *fakeProcesamiento, err error) *Handlers {
	pr.iniciadoCanal = make(chan struct{})
	pr.esperaCanalEnPosiciones = true
	pr.resp = &procclient.PosicionesViaje{ViajeId: uuid.MustParse(viajeID)}
	op := viajeEn(estado)
	op.err = err
	return NewHandlers(Deps{Operacion: &operacionSincronizada{fakeOperacion: op, canalIniciado: pr.iniciadoCanal}, Procesamiento: pr})
}

// La lectura del canal arranca sin esperar a operacion ni a posiciones: ambas
// necesitan que el canal ya haya arrancado para responder.
func TestCanalCorreEnParaleloConLasDemasLecturas(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido}}
			_, m := canalDe(t, ruta, hSincronizado(opclient.ENTRANSITO, pr, nil), "jefe_operativo")
			if string(m["canal"]) != `{"estado":"caido"}` {
				t.Errorf("canal = %s (¿corrió en serie?)", m["canal"])
			}
		})
	}
}

// Un fallo del canal en paralelo no rompe el detalle ni las posiciones.
func TestCanalFalloEnParaleloNoRompeLaRespuesta(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{errCanal: platformerrors.NewRoto("procesamiento: 500")}
			sinCanal(t, ruta, hSincronizado(opclient.ENTRANSITO, pr, nil))
		})
	}
}

// Si la lectura principal falla, el canal en vuelo se cancela y se espera: al
// regresar el handler la goroutine ya salió, sin esperar al plazo propio (10 s) y
// sin contar la cancelación como fallo.
func TestCanalSeCancelaYSeEsperaCuandoFallaOperacion(t *testing.T) {
	defer func(v time.Duration) { plazoCanal = v }(plazoCanal)
	plazoCanal = 10 * time.Second
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{bloqueaCanal: true}
			h := hSincronizado(opclient.ENTRANSITO, pr, platformerrors.NewNoEncontrado("operacion: fuera de alcance"))
			hecho := make(chan int, 1)
			delta := conDeltaFallos(t, func() {
				go func() { st, _ := canalDe(t, ruta, h, "jefe_operativo"); hecho <- st }()
				select {
				case st := <-hecho:
					if st != http.StatusNotFound {
						t.Errorf("status = %d, se esperaba 404 de operacion", st)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("el handler esperó el plazo del canal: no lo canceló")
				}
			})
			if !pr.salioCanal.Load() {
				t.Error("la lectura del canal sigue viva al regresar el handler (fuga)")
			}
			if len(delta) != 0 {
				t.Errorf("la cancelación propia contó como fallo: %v", delta)
			}
		})
	}
}

// Si el cliente cancela la petición, la lectura termina y no cuenta como fallo.
func TestCanalCancelacionDelClienteNoCuentaComoFallo(t *testing.T) {
	defer func(v time.Duration) { plazoCanal = v }(plazoCanal)
	plazoCanal = 10 * time.Second
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{bloqueaCanal: true}
			h := hSincronizado(opclient.ENTRANSITO, pr, nil)
			ctx, cancelar := context.WithCancel(context.Background())
			defer cancelar()
			h.deps.Operacion.(*operacionSincronizada).antesDeVolver = cancelar
			req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
			req.SetPathValue("id", viajeID)
			req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{SesionID: "s", Subject: "u", Rol: "jefe_operativo", Audiencia: auth.AudienciaInterno}))
			delta := conDeltaFallos(t, func() { rutasCanal[ruta](h)(httptest.NewRecorder(), req) })
			if !pr.salioCanal.Load() {
				t.Error("la lectura del canal sigue viva (fuga)")
			}
			if len(delta) != 0 {
				t.Errorf("la cancelación del cliente contó como fallo: %v", delta)
			}
		})
	}
}

// El 403 de procesamiento (config) responde 200 sin canal y cuenta con motivo 403.
func TestCanal403DeLaRutaSinCanalYConMotivo(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{errCanal: platformerrors.NewProhibido("procesamiento: 403")}
			delta := conDeltaFallos(t, func() { sinCanal(t, ruta, hCanal(opclient.ENTRANSITO, pr)) })
			if len(delta) != 1 || delta["403"] != 1 {
				t.Errorf("delta = %v, se esperaba {403:1}", delta)
			}
		})
	}
}

// Cada causa de fallo suma con su motivo y sin ids ni datos del viaje.
func TestCanalFalloSumaMetricaConMotivo(t *testing.T) {
	sinJSON := platformerrors.NewRoto("200 sin JSON")
	sinJSON.Codigo = CodigoCanalSinJSON
	casos := map[string]error{
		"timeout":  context.DeadlineExceeded,
		"5xx":      platformerrors.NewRoto("503"),
		"404":      platformerrors.NewNoEncontrado("404"),
		"403":      platformerrors.NewProhibido("403"),
		"red":      platformerrors.NewDegradadoErr(errors.New("conexión rechazada"), "transporte"),
		"sin_json": sinJSON,
		"otro":     errors.New("inesperado"),
	}
	for motivo, err := range casos {
		t.Run(motivo, func(t *testing.T) {
			pr := &fakeProcesamiento{errCanal: err}
			delta := conDeltaFallos(t, func() { sinCanal(t, "detalle", hCanal(opclient.ENTRANSITO, pr)) })
			if len(delta) != 1 || delta[motivo] != 1 {
				t.Errorf("delta = %v, se esperaba {%s:1}", delta, motivo)
			}
		})
	}
}

func TestCanalTimeoutPropioCuentaConMotivoTimeout(t *testing.T) {
	defer func(v time.Duration) { plazoCanal = v }(plazoCanal)
	plazoCanal = 20 * time.Millisecond
	pr := &fakeProcesamiento{bloqueaCanal: true}
	delta := conDeltaFallos(t, func() { sinCanal(t, "detalle", hCanal(opclient.ENTRANSITO, pr)) })
	if delta["timeout"] != 1 || len(delta) != 1 {
		t.Errorf("delta = %v, se esperaba {timeout:1}", delta)
	}
}

// Un 404 de procesamiento por un viaje no en curso (aprobado, asignado) no es un
// fallo: ni cuenta ni deja aviso.
func TestCanalViajeNoEnCursoConFalloNoCuenta(t *testing.T) {
	for _, estado := range []opclient.EstadoViaje{opclient.APROBADO, opclient.ASIGNADO} {
		for ruta := range rutasCanal {
			t.Run(string(estado)+"/"+ruta, func(t *testing.T) {
				pr := &fakeProcesamiento{errCanal: platformerrors.NewNoEncontrado("404")}
				delta := conDeltaFallos(t, func() { sinCanal(t, ruta, hCanal(estado, pr)) })
				if len(delta) != 0 {
					t.Errorf("delta = %v, se esperaba vacío", delta)
				}
			})
		}
	}
}

// Si operacion falla, el fallo del canal (aquí un 404 que llega antes del cancel)
// no se cuenta: el conteo no depende de la carrera.
func TestCanalFalloDeOperacionNoCuentaElFalloDelCanal(t *testing.T) {
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{errCanal: platformerrors.NewNoEncontrado("404")}
			h := hSincronizado(opclient.ENTRANSITO, pr, platformerrors.NewNoEncontrado("operacion: fuera de alcance"))
			delta := conDeltaFallos(t, func() {
				if st, _ := canalDe(t, ruta, h, "jefe_operativo"); st != http.StatusNotFound {
					t.Errorf("status = %d, se esperaba 404", st)
				}
			})
			if len(delta) != 0 {
				t.Errorf("delta = %v, se esperaba vacío", delta)
			}
		})
	}
}

// Un pánico en la lectura se recupera: 200 sin canal, motivo propio y nivel Error con pila.
func TestCanalPanicoSeRecuperaYCuentaConMotivoPropio(t *testing.T) {
	var log bytes.Buffer
	defer func(d *slog.Logger) { slog.SetDefault(d) }(slog.Default())
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	for ruta := range rutasCanal {
		t.Run(ruta, func(t *testing.T) {
			pr := &fakeProcesamiento{panicCanal: true}
			delta := conDeltaFallos(t, func() { sinCanal(t, ruta, hCanal(opclient.ENTRANSITO, pr)) })
			if len(delta) != 1 || delta["panico"] != 1 {
				t.Errorf("delta = %v, se esperaba {panico:1}", delta)
			}
		})
	}
	if l := log.String(); !strings.Contains(l, "level=ERROR") || !strings.Contains(l, "goroutine") {
		t.Errorf("faltan nivel Error o pila en el log: %s", l)
	}
}
