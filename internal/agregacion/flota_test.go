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
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	idclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/identidad"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// flotaFake registra la lectura de flota que recibe procesamiento.
type flotaFake struct {
	resp     *procclient.EstadoVivoFlota
	err      error
	llamadas int
	params   procclient.ListarEstadoVivoFlotaParams
	bearer   string
}

func (f *fakeProcesamiento) ListarEstadoVivoFlota(_ context.Context, bearer string, p procclient.ListarEstadoVivoFlotaParams) (*procclient.EstadoVivoFlota, error) {
	f.flota.llamadas++
	f.flota.params, f.flota.bearer = p, bearer
	return f.flota.resp, f.flota.err
}

func idsN(n int) []idclient.Id {
	out := make([]idclient.Id, n)
	for i := range out {
		out[i] = uuid.New()
	}
	return out
}

func hFlota(pr *fakeProcesamiento, mis []idclient.Id, cat CatalogosPort) (*Handlers, *fakeIdentidad) {
	id := &fakeIdentidad{}
	id.misClientes = mis
	return NewHandlers(Deps{Identidad: id, Procesamiento: pr, Catalogos: cat, Reloj: relojFijo}), id
}

func paginaFlota() *procclient.EstadoVivoFlota {
	sig := "opaco-2"
	return &procclient.EstadoVivoFlota{
		GeneradoEn: ahoraFijo.Add(-time.Second), CursorSiguiente: &sig,
		Canal: &procclient.CanalSenal{Estado: procclient.EstadoCanalSenalCaido, Desde: &ahoraFijo},
		Viajes: []procclient.ViajeEstadoVivo{
			{ViajeId: uuid.New(), ClienteId: uuid.New(), Estado: "EN_TRANSITO", CanalAfectado: true, Posiciones: []procclient.PosicionUnidad{
				posMov("moving", vel(40), time.Minute, direccionSecreta), posMov("off", vel(0), time.Hour, direccionSecreta)}},
			{ViajeId: uuid.New(), ClienteId: uuid.New(), Estado: "EN_DESTINO", Posiciones: nil},
		},
	}
}

func getFlota(t *testing.T, h *Handlers, query, rol string) (rec *httptest.ResponseRecorder, code int, body []byte) {
	t.Helper()
	r := peticionRol(t, h.ListarEstadoVivoFlota, http.MethodGet, "/api/v1/flota/estado-vivo"+query, "", "", rol)
	return r, r.Code, r.Body.Bytes()
}

// Solo los cinco roles de lectura pasan; los demás reciben 403 sin tocar identidad ni procesamiento.
func TestFlotaGuardaDeRol(t *testing.T) {
	casos := map[string]int{
		"jefe_operativo": 200, "administrador": 200, "monitorista": 200, "supervisor": 200, "coordinador": 200,
		"reaccion": 403, "ejecutivo": 403, "cotizacion": 403, "cliente": 403,
	}
	for rol, want := range casos {
		t.Run(rol, func(t *testing.T) {
			pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
			h, id := hFlota(pr, idsN(1), nil)
			_, code, _ := getFlota(t, h, "", rol)
			if code != want {
				t.Fatalf("status %d, se esperaba %d", code, want)
			}
			if want == 403 && (pr.flota.llamadas != 0 || len(id.llamadas) != 0) {
				t.Errorf("un 403 no debe llegar a procesamiento ni a identidad")
			}
		})
	}
}

// El alcance sale del token; lo que venga en el query público NUNCA se reenvía.
func TestFlotaNuncaReenviaAlcanceDeLaPeticion(t *testing.T) {
	ajeno := uuid.New()
	q := "?alcance=todos&cliente_id=" + ajeno.String() + "&cursor=c1"
	t.Run("monitorista", func(t *testing.T) {
		mis := idsN(2)
		pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
		h, _ := hFlota(pr, mis, nil)
		if _, code, _ := getFlota(t, h, q, "monitorista"); code != 200 {
			t.Fatalf("status %d", code)
		}
		p := pr.flota.params
		if p.Alcance != procclient.AlcanceFlotaClientes || p.ClienteId == nil || len(*p.ClienteId) != 2 ||
			(*p.ClienteId)[0] != mis[0] || (*p.ClienteId)[1] != mis[1] {
			t.Errorf("alcance reenviado = %+v, solo debían ir los clientes del token", p)
		}
		if p.Cursor == nil || *p.Cursor != "c1" || pr.flota.bearer != "Bearer tok-roster" {
			t.Errorf("cursor %v bearer %q", p.Cursor, pr.flota.bearer)
		}
	})
	t.Run("global", func(t *testing.T) {
		for _, rol := range []string{"jefe_operativo", "administrador"} {
			pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
			h, id := hFlota(pr, idsN(3), nil) // sus «mis clientes» no cuentan
			getFlota(t, h, "?alcance=clientes&cliente_id="+ajeno.String(), rol)
			if pr.flota.params.Alcance != procclient.AlcanceFlotaTodos || pr.flota.params.ClienteId != nil || len(id.llamadas) != 0 {
				t.Errorf("%s: %+v, identidad %v", rol, pr.flota.params, id.llamadas)
			}
		}
	})
}

// Usuario sin clientes: 200 con viajes [] y generado_en del bff, sin llamar a procesamiento.
func TestFlotaUsuarioSinClientes(t *testing.T) {
	pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
	h, _ := hFlota(pr, nil, nil)
	_, code, body := getFlota(t, h, "", "supervisor")
	var got bffclient.EstadoVivoFlota
	if err := json.Unmarshal(body, &got); err != nil || code != 200 {
		t.Fatalf("status %d err %v", code, err)
	}
	if pr.flota.llamadas != 0 || got.Viajes == nil || len(got.Viajes) != 0 || !got.GeneradoEn.Equal(ahoraFijo) || got.CursorSiguiente != nil {
		t.Errorf("llamadas %d, cuerpo %s", pr.flota.llamadas, body)
	}
	if !strings.Contains(string(body), `"viajes":[]`) {
		t.Errorf("viajes debe serializar [], no null: %s", body)
	}
}

// 150 clientes pasan; 151 dan 409 alcance_excede_limite sin llamar a procesamiento; los repetidos cuentan una vez.
func TestFlotaTopeDeClientes(t *testing.T) {
	casos := []struct {
		nombre string
		mis    []idclient.Id
		want   int
		llama  int
	}{
		{"150", idsN(150), 200, 1},
		{"151", idsN(151), 409, 0},
		{"151 únicos (el 151.º es uuid.Nil, no un repetido)", append(idsN(150), uuid.Nil), 409, 0},
		{"151 crudos, 150 únicos", func() []idclient.Id { x := idsN(150); return append(x, x[0]) }(), 200, 1},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
			h, _ := hFlota(pr, c.mis, nil)
			rec, code, _ := getFlota(t, h, "", "coordinador")
			if code != c.want || pr.flota.llamadas != c.llama {
				t.Fatalf("status %d llamadas %d", code, pr.flota.llamadas)
			}
			if c.want == 409 {
				if got := codigoDe(t, rec); got != CodigoAlcanceExcedeLimite {
					t.Errorf("codigo %q", got)
				}
			}
		})
	}
}

// Procesamiento caído (transporte o 5xx) → 503; cursor inválido (400 aguas abajo) → 400; no configurado → 503.
func TestFlotaFallosDeProcesamiento(t *testing.T) {
	casos := map[string]struct {
		err  error
		want int
	}{
		"transporte": {platformerrors.NewDegradado("caído"), 503},
		"5xx":        {platformerrors.NewRoto("500"), 503},
		"403":        {platformerrors.NewProhibido("no"), 503},
		"plano":      {errors.New("boom"), 503},
		"cursor":     {platformerrors.NewValidacion("cursor"), 400},
	}
	for n, c := range casos {
		t.Run(n, func(t *testing.T) {
			pr := &fakeProcesamiento{flota: flotaFake{err: c.err}}
			h, _ := hFlota(pr, idsN(1), nil)
			if _, code, _ := getFlota(t, h, "?cursor=x", "monitorista"); code != c.want {
				t.Errorf("status %d, se esperaba %d", code, c.want)
			}
		})
	}
	t.Run("sin respuesta", func(t *testing.T) {
		h, _ := hFlota(&fakeProcesamiento{}, idsN(1), nil)
		if _, code, _ := getFlota(t, h, "", "monitorista"); code != 503 {
			t.Errorf("status %d", code)
		}
	})
	t.Run("no configurado", func(t *testing.T) {
		h := NewHandlers(Deps{Identidad: &fakeIdentidad{}, Reloj: relojFijo})
		if _, code, _ := getFlota(t, h, "", "administrador"); code != 503 {
			t.Errorf("status %d", code)
		}
	})
	t.Run("identidad caída", func(t *testing.T) {
		pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
		h, id := hFlota(pr, nil, nil)
		id.errGob = platformerrors.NewDegradado("identidad")
		if _, code, _ := getFlota(t, h, "", "monitorista"); code != 503 || pr.flota.llamadas != 0 {
			t.Errorf("status %d llamadas %d", code, pr.flota.llamadas)
		}
	})
}

// Forma de la respuesta: cursor y canal pasan tal cual, `movimiento` lo calcula el bff,
// `direccion` viaja, y no salen identificadores de proveedor, económico ni placas.
func TestFlotaCuerpoYMovimiento(t *testing.T) {
	cat := catUmbral300()
	pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
	h, _ := hFlota(pr, idsN(1), cat)
	_, code, body := getFlota(t, h, "", "monitorista")
	var got bffclient.EstadoVivoFlota
	if err := json.Unmarshal(body, &got); err != nil || code != 200 {
		t.Fatalf("status %d err %v", code, err)
	}
	if got.CursorSiguiente == nil || *got.CursorSiguiente != "opaco-2" || got.Canal == nil || got.Canal.Estado != bffclient.EstadoCanalSenal("caido") ||
		len(got.Viajes) != 2 || !got.Viajes[0].CanalAfectado || got.Viajes[1].Posiciones == nil || len(got.Viajes[1].Posiciones) != 0 {
		t.Fatalf("cuerpo: %s", body)
	}
	p := got.Viajes[0].Posiciones
	verificarMovimiento(t, p[0].Movimiento, bffclient.MovimientoEnMarcha)
	verificarMovimiento(t, p[1].Movimiento, bffclient.MovimientoEstacionado)
	if p[0].Direccion == nil || *p[0].Direccion != direccionSecreta {
		t.Errorf("la dirección debe viajar a la audiencia interna")
	}
	if cat.lecturas != 1 {
		t.Errorf("el umbral se lee una vez por petición, lecturas %d", cat.lecturas)
	}
	for _, prohibido := range []string{"vehicle_id", "gps_id", "economico", "placas"} {
		if strings.Contains(string(body), prohibido) {
			t.Errorf("la respuesta no debe traer %q", prohibido)
		}
	}
}

// Sin umbral `movimiento` se omite (salvo estacionado), no es un error.
func TestFlotaSinUmbralOmiteMovimiento(t *testing.T) {
	cat := &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}}
	pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
	h, _ := hFlota(pr, idsN(1), cat)
	_, code, body := getFlota(t, h, "", "monitorista")
	var got bffclient.EstadoVivoFlota
	_ = json.Unmarshal(body, &got)
	if code != 200 || got.Viajes[0].Posiciones[0].Movimiento != nil {
		t.Errorf("status %d, movimiento %v", code, got.Viajes[0].Posiciones[0].Movimiento)
	}
}

// La dirección no aparece en los logs, ni con éxito ni con procesamiento caído.
func TestFlotaDireccionNoSeEscribeEnLogs(t *testing.T) {
	var buf bytes.Buffer
	previo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previo) })

	cat := &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}} // fuerza un WARN
	h, _ := hFlota(&fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}, idsN(1), cat)
	getFlota(t, h, "", "monitorista")
	h2, _ := hFlota(&fakeProcesamiento{flota: flotaFake{err: platformerrors.NewDegradado("caído")}}, idsN(1), cat)
	getFlota(t, h2, "", "monitorista")
	exceso := idsN(151)
	h3, _ := hFlota(&fakeProcesamiento{}, exceso, cat)
	getFlota(t, h3, "", "monitorista")
	if buf.Len() == 0 {
		t.Fatal("la prueba no capturó logs")
	}
	if l := buf.String(); strings.Contains(l, direccionSecreta) || strings.Contains(l, "direccion") {
		t.Errorf("la dirección aparece en logs: %s", l)
	}
	if strings.Contains(buf.String(), exceso[0].String()) {
		t.Errorf("no deben registrarse ids de clientes")
	}
}

func capturarLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previo) })
	return &buf
}

// Un 400 aguas abajo sin cursor del usuario es defecto del bff: 503, Error y métrica
// (sin reflejar el texto interno). Con cursor del usuario sigue siendo 400 de cursor.
func TestFlota400AguasAbajoSegunCursor(t *testing.T) {
	interno := platformerrors.NewValidacion("TEXTO-INTERNO-DE-PROCESAMIENTO")
	t.Run("sin cursor", func(t *testing.T) {
		buf := capturarLogs(t)
		h, _ := hFlota(&fakeProcesamiento{flota: flotaFake{err: interno}}, idsN(1), nil)
		rec, code, body := getFlota(t, h, "", "monitorista")
		if code != 503 {
			t.Fatalf("status %d", code)
		}
		if l := buf.String(); !strings.Contains(l, "level=ERROR") || !strings.Contains(l, "status=400") || !strings.Contains(l, "componente=procesamiento") {
			t.Errorf("falta log Error con status: %s", l)
		}
		if strings.Contains(string(body), "TEXTO-INTERNO") || strings.Contains(buf.String(), "TEXTO-INTERNO") {
			t.Errorf("se reflejó el texto interno: %s %s", rec.Body, buf)
		}
	})
	t.Run("con cursor", func(t *testing.T) {
		buf := capturarLogs(t)
		h, _ := hFlota(&fakeProcesamiento{flota: flotaFake{err: interno}}, idsN(1), nil)
		_, code, body := getFlota(t, h, "?cursor=x", "monitorista")
		if code != 400 || strings.Contains(string(body), "TEXTO-INTERNO") {
			t.Errorf("status %d cuerpo %s", code, body)
		}
		if strings.Contains(buf.String(), "level=ERROR") {
			t.Errorf("un cursor inválido del usuario no es Error: %s", buf)
		}
	})
}

// 401/403 aguas abajo siguen siendo 503 (contrato), pero se registran en Error con
// clave estable: token o configuración rotos. Timeout y 5xx siguen en Warn.
func TestFlotaRechazoDeProcesamientoEsError(t *testing.T) {
	for n, c := range map[string]struct {
		err    error
		status string
	}{"401": {platformerrors.NewNoAutorizado("x"), "status=401"}, "403": {platformerrors.NewProhibido("x"), "status=403"}} {
		t.Run(n, func(t *testing.T) {
			buf := capturarLogs(t)
			h, _ := hFlota(&fakeProcesamiento{flota: flotaFake{err: c.err}}, idsN(1), nil)
			if _, code, _ := getFlota(t, h, "", "monitorista"); code != 503 {
				t.Fatalf("status %d", code)
			}
			l := buf.String()
			for _, w := range []string{"level=ERROR", `msg="procesamiento rechazó la lectura de flota"`, "componente=procesamiento", c.status} {
				if !strings.Contains(l, w) {
					t.Errorf("falta %q en %s", w, l)
				}
			}
		})
	}
	for n, err := range map[string]error{"5xx": platformerrors.NewRoto("500"), "timeout": context.DeadlineExceeded} {
		t.Run(n, func(t *testing.T) {
			buf := capturarLogs(t)
			h, _ := hFlota(&fakeProcesamiento{flota: flotaFake{err: err}}, idsN(1), nil)
			getFlota(t, h, "", "monitorista")
			if l := buf.String(); !strings.Contains(l, "level=WARN") || strings.Contains(l, "level=ERROR") {
				t.Errorf("debía ser Warn: %s", l)
			}
		})
	}
}

type alcanceLento struct {
	*fakeIdentidad
	espera time.Duration
}

func (a alcanceLento) ObtenerMiAlcance(ctx context.Context) (*idclient.MiAlcance, error) {
	select {
	case <-time.After(a.espera):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return a.fakeIdentidad.ObtenerMiAlcance(ctx)
}

type procesamientoColgado struct{ *fakeProcesamiento }

func (procesamientoColgado) ListarEstadoVivoFlota(ctx context.Context, _ string, _ procclient.ListarEstadoVivoFlotaParams) (*procclient.EstadoVivoFlota, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(2 * time.Second): // sin plazo total la prueba falla en vez de colgarse
		return nil, errors.New("sin plazo")
	}
}

// Dos dependencias lentas encadenadas no exceden el plazo total de la petición.
func TestFlotaPlazoTotal(t *testing.T) {
	previo := presupuestoFlota
	presupuestoFlota = 150 * time.Millisecond
	t.Cleanup(func() { presupuestoFlota = previo })

	id := &fakeIdentidad{}
	id.misClientes = idsN(1)
	h := NewHandlers(Deps{
		Identidad:     alcanceLento{id, 100 * time.Millisecond}, // consume parte del total
		Procesamiento: procesamientoColgado{&fakeProcesamiento{}},
		Reloj:         relojFijo,
	})
	t0 := time.Now()
	_, code, _ := getFlota(t, h, "", "monitorista")
	if d := time.Since(t0); d > 400*time.Millisecond || code != 503 {
		t.Errorf("status %d tardó %v; el total era %v", code, d, presupuestoFlota)
	}
}
