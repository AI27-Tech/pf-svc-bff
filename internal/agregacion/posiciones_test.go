package agregacion

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// fakeProcesamiento es el doble de procesamiento: registra las llamadas y el
// Bearer para afirmar que un 403 o un 404 nunca lo alcanzan.
type fakeProcesamiento struct {
	sinEnlazarFake
	resp     *procclient.PosicionesViaje
	err      error
	llamadas int
	viaje    uuid.UUID
	bearer   string

	// Canal (E2-T15): respuesta y error de ObtenerCanalViaje; bloquea simula un
	// procesamiento que no contesta hasta que vence el plazo del contexto.
	canal         *procclient.CanalSenal
	errCanal      error
	bloqueaCanal  bool
	llamadasCanal int

	// Paralelismo (fix canal en paralelo): retardoCanal alarga la lectura;
	// iniciadoCanal se cierra al arrancar la lectura; salioCanal marca que la
	// lectura ya regresó (la goroutine no quedó colgada).
	retardoCanal  time.Duration
	iniciadoCanal chan struct{}
	salioCanal    atomic.Bool
	unaVez        sync.Once

	// esperaCanalEnPosiciones: ListarPosicionesViaje no regresa hasta que el canal
	// arrancó; en serie nunca arrancaría y la lectura falla.
	esperaCanalEnPosiciones bool
}

func (f *fakeProcesamiento) ObtenerCanalViaje(ctx context.Context, _ string, _ procclient.Id) (*procclient.CanalSenal, error) {
	f.llamadasCanal++
	defer f.salioCanal.Store(true)
	if f.iniciadoCanal != nil {
		f.unaVez.Do(func() { close(f.iniciadoCanal) })
	}
	if f.retardoCanal > 0 {
		select {
		case <-time.After(f.retardoCanal):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.bloqueaCanal {
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond) // salida lenta: solo esperar a la lectura evita la fuga
		return nil, ctx.Err()
	}
	return f.canal, f.errCanal
}

func (f *fakeProcesamiento) ListarPosicionesViaje(_ context.Context, bearer string, id procclient.Id) (*procclient.PosicionesViaje, error) {
	if f.esperaCanalEnPosiciones && !esperar(f.iniciadoCanal) {
		return nil, platformerrors.NewDegradado("prueba: el canal no arrancó en paralelo")
	}
	f.llamadas++
	f.viaje, f.bearer = id, bearer
	return f.resp, f.err
}

func posicionesDe(viaje, unidad uuid.UUID) *procclient.PosicionesViaje {
	rumbo := 0.0 // 0 es un valor real (norte), no ausencia
	ahora := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	return &procclient.PosicionesViaje{ViajeId: viaje, Posiciones: []procclient.PosicionUnidad{{
		UnidadId: unidad, Fuente: "motive", Objeto: "unidad", Lat: 19.43, Lon: -99.13,
		LocatedAt: ahora, ReceivedAt: ahora, Rumbo: &rumbo,
	}}}
}

// TestListarPosicionesViajeGuardaDeRol: solo los cinco roles de la lectura pasan;
// reaccion, cotizacion, ejecutivo y el cliente reciben 403 sin tocar operacion ni
// procesamiento.
func TestListarPosicionesViajeGuardaDeRol(t *testing.T) {
	casos := map[string]int{
		"jefe_operativo": http.StatusOK, "administrador": http.StatusOK, "monitorista": http.StatusOK,
		"supervisor": http.StatusOK, "coordinador": http.StatusOK,
		"reaccion": http.StatusForbidden, "cotizacion": http.StatusForbidden,
		"ejecutivo": http.StatusForbidden, "cliente": http.StatusForbidden,
	}
	id := uuid.New()
	for rol, want := range casos {
		t.Run(rol, func(t *testing.T) {
			op, pr := viajeEn(opclient.ENTRANSITO), &fakeProcesamiento{resp: posicionesDe(id, uuid.New())}
			h := NewHandlers(Deps{Operacion: op, Procesamiento: pr})
			rec := peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", rol)
			if rec.Code != want {
				t.Fatalf("status = %d, se esperaba %d; cuerpo: %s", rec.Code, want, rec.Body)
			}
			if want == http.StatusForbidden && (pr.llamadas != 0 || op.obtenerRecibio != uuid.Nil) {
				t.Errorf("un 403 no debe llegar a operacion ni a procesamiento")
			}
		})
	}
}

// TestListarPosicionesViajeFueraDeAlcance: operacion responde 404 y el bff no
// llama a procesamiento.
func TestListarPosicionesViajeFueraDeAlcance(t *testing.T) {
	id := uuid.New()
	op := &fakeOperacion{err: platformerrors.NewNoEncontrado("operacion: viaje fuera de alcance")}
	pr := &fakeProcesamiento{resp: posicionesDe(id, uuid.New())}
	rec := peticionRol(t, NewHandlers(Deps{Operacion: op, Procesamiento: pr}).ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "monitorista")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, se esperaba 404", rec.Code)
	}
	if pr.llamadas != 0 {
		t.Errorf("procesamiento no debió invocarse fuera de alcance")
	}
}

// TestListarPosicionesViajeOK: 200 con la lista en la forma de bff, el viaje y el
// Bearer reenviados, y el 0 de rumbo conservado.
func TestListarPosicionesViajeOK(t *testing.T) {
	id, unidad := uuid.New(), uuid.New()
	op, pr := viajeEn(opclient.ENTRANSITO), &fakeProcesamiento{resp: posicionesDe(id, unidad)}
	rec := peticionRol(t, NewHandlers(Deps{Operacion: op, Procesamiento: pr}).ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "jefe_operativo")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; cuerpo: %s", rec.Code, rec.Body)
	}
	var got bffclient.PosicionesViaje
	decodificarCuerpo(t, rec, &got)
	if got.ViajeId != id || len(got.Posiciones) != 1 || got.Posiciones[0].UnidadId != unidad ||
		got.Posiciones[0].Fuente != "motive" || got.Posiciones[0].Rumbo == nil || *got.Posiciones[0].Rumbo != 0 {
		t.Errorf("cuerpo = %+v", got)
	}
	if op.obtenerRecibio != id || pr.viaje != id || pr.bearer != "Bearer tok-roster" || pr.llamadas != 1 {
		t.Errorf("operacion %v, procesamiento %v bearer %q llamadas %d", op.obtenerRecibio, pr.viaje, pr.bearer, pr.llamadas)
	}
}

// TestListarPosicionesViajeVacia: la lista vacía sale como [] y no como null.
func TestListarPosicionesViajeVacia(t *testing.T) {
	id := uuid.New()
	pr := &fakeProcesamiento{resp: &procclient.PosicionesViaje{ViajeId: id}}
	rec := peticionRol(t, NewHandlers(Deps{Operacion: viajeEn(opclient.APROBADO), Procesamiento: pr}).ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "administrador")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var got struct {
		Posiciones []any `json:"posiciones"`
	}
	decodificarCuerpo(t, rec, &got)
	if got.Posiciones == nil || len(got.Posiciones) != 0 {
		t.Errorf("posiciones = %#v, se esperaba []", got.Posiciones)
	}
}

// TestListarPosicionesViajeErrores: el error de procesamiento sale con su
// categoría; sin procesamiento cableado responde 503 y un id inválido, 400.
func TestListarPosicionesViajeErrores(t *testing.T) {
	id := uuid.New()
	casos := []struct {
		nombre string
		pr     ProcesamientoPort
		id     string
		want   int
	}{
		{"no encontrado", &fakeProcesamiento{err: platformerrors.NewNoEncontrado("x")}, id.String(), http.StatusNotFound},
		{"degradado", &fakeProcesamiento{err: platformerrors.NewDegradado("x")}, id.String(), http.StatusServiceUnavailable},
		{"prohibido", &fakeProcesamiento{err: platformerrors.NewProhibido("x")}, id.String(), http.StatusForbidden},
		{"sin procesamiento", nil, id.String(), http.StatusServiceUnavailable},
		{"id inválido", &fakeProcesamiento{}, "no-es-uuid", http.StatusBadRequest},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			rec := peticionRol(t, NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: c.pr}).ListarPosicionesViaje, http.MethodGet, "/", c.id, "", "supervisor")
			if rec.Code != c.want {
				t.Fatalf("status = %d, se esperaba %d", rec.Code, c.want)
			}
		})
	}
}
