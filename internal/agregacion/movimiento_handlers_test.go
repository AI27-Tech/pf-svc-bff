package agregacion

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/google/uuid"
)

const direccionSecreta = "Calle Falsa 123, Col. Centro, CDMX"

// posMov arma una posición de procesamiento con estado, velocidad, edad y
// dirección dados. Una dirección vacía deja `Direccion` en nil.
func posMov(estado string, velocidad *float64, edad time.Duration, direccion string) procclient.PosicionUnidad {
	p := procclient.PosicionUnidad{
		UnidadId: uuid.New(), Fuente: "motive", Objeto: "unidad", Lat: 19.4, Lon: -99.1,
		LocatedAt: ahoraFijo.Add(-edad), ReceivedAt: ahoraFijo, Velocidad: velocidad,
	}
	if estado != "" {
		p.EstadoVehiculo = &estado
	}
	if direccion != "" {
		p.Direccion = &direccion
	}
	return p
}

func catUmbral300() *fakeCatalogos {
	return &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
}

// Una posición por cada salida posible, más una omitida (on con velocidad nula).
func posicionesMov() *procclient.PosicionesViaje {
	return &procclient.PosicionesViaje{ViajeId: uuid.New(), Posiciones: []procclient.PosicionUnidad{
		posMov("moving", vel(40), time.Minute, direccionSecreta),
		posMov("on", vel(0), time.Minute, direccionSecreta),
		posMov("off", vel(0), time.Hour, direccionSecreta),
		posMov("on", vel(0), time.Hour, direccionSecreta),
		posMov("on", nil, time.Minute, direccionSecreta),
	}}
}

var movEsperado = []string{"en_marcha", "detenido", "estacionado", "sin_senal", ""} // "" = omitido

// TestMovimientoSinUmbralDegrada: si Catalogos falla (o no hay puerto) el panel
// recibe 200 y `movimiento` solo queda en `estacionado`.
func TestMovimientoSinUmbralDegrada(t *testing.T) {
	casos := map[string]CatalogosPort{
		"error":      &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}},
		"sin puerto": nil,
	}
	want := []string{"", "", "estacionado", "", ""}
	for nombre, cat := range casos {
		t.Run("panel/"+nombre, func(t *testing.T) {
			id := uuid.New()
			pr := &fakeProcesamiento{resp: posicionesMov()}
			h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
			rec := peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "monitorista")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; cuerpo: %s", rec.Code, rec.Body)
			}
			var got bffclient.PosicionesViaje
			decodificarCuerpo(t, rec, &got)
			for i, p := range got.Posiciones {
				verificarMovimiento(t, p.Movimiento, bffclient.MovimientoEscolta(want[i]))
			}
		})
	}
}

// TestListarPosicionesViajeMovimientoYDireccion: el panel recibe `movimiento`
// calculado y `direccion` tal como llega: con valor, o `null` cuando no viene.
func TestListarPosicionesViajeMovimientoYDireccion(t *testing.T) {
	id := uuid.New()
	pr := &fakeProcesamiento{resp: &procclient.PosicionesViaje{ViajeId: id, Posiciones: []procclient.PosicionUnidad{
		posMov("moving", vel(40), time.Minute, direccionSecreta),
		posMov("off", vel(0), time.Hour, ""),
	}}}
	cat := catUmbral300()
	h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
	rec := peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "jefe_operativo")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; cuerpo: %s", rec.Code, rec.Body)
	}
	var got bffclient.PosicionesViaje
	decodificarCuerpo(t, rec, &got)
	if len(got.Posiciones) != 2 {
		t.Fatalf("posiciones = %+v", got.Posiciones)
	}
	verificarMovimiento(t, got.Posiciones[0].Movimiento, enMarcha)
	verificarMovimiento(t, got.Posiciones[1].Movimiento, estacionado)
	if d := got.Posiciones[0].Direccion; d == nil || *d != direccionSecreta {
		t.Errorf("direccion = %v, se esperaba %q", d, direccionSecreta)
	}
	if got.Posiciones[1].Direccion != nil {
		t.Errorf("direccion = %v, se esperaba null", *got.Posiciones[1].Direccion)
	}
	if !strings.Contains(rec.Body.String(), `"direccion":null`) {
		t.Errorf("sin dirección debe salir `null`: %s", rec.Body)
	}
	if cat.bearerUmb != "Bearer tok-roster" {
		t.Errorf("el umbral se lee con el Bearer de quien consulta, no %q", cat.bearerUmb)
	}
}

// TestListarPosicionesViajeSinPosicionesNoLeeElUmbral: vacío => [] y sin llamar
// a catalogos.
func TestListarPosicionesViajeSinPosicionesNoLeeElUmbral(t *testing.T) {
	id := uuid.New()
	cat := catUmbral300()
	pr := &fakeProcesamiento{resp: &procclient.PosicionesViaje{ViajeId: id}}
	h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
	rec := peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "administrador")
	if rec.Code != http.StatusOK || cat.lecturas != 0 {
		t.Fatalf("status %d, lecturas del umbral %d", rec.Code, cat.lecturas)
	}
}

// TestListarPosicionesViajeRolesNoVenDireccion: los roles sin acceso reciben 403
// y su respuesta no contiene la dirección ni el movimiento.
func TestListarPosicionesViajeRolesNoVenDireccion(t *testing.T) {
	for _, rol := range []string{"reaccion", "cotizacion", "ejecutivo", "cliente"} {
		t.Run(rol, func(t *testing.T) {
			id := uuid.New()
			pr := &fakeProcesamiento{resp: posicionesMov()}
			h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: pr, Catalogos: catUmbral300(), Reloj: relojFijo})
			rec := peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", rol)
			if rec.Code != http.StatusForbidden || pr.llamadas != 0 {
				t.Fatalf("status %d, llamadas %d", rec.Code, pr.llamadas)
			}
			for _, prohibido := range []string{direccionSecreta, "direccion", "movimiento"} {
				if strings.Contains(rec.Body.String(), prohibido) {
					t.Errorf("el 403 contiene %q: %s", prohibido, rec.Body)
				}
			}
		})
	}
}

// TestDireccionNoSeEscribeEnLogs: ni con el umbral caído (WARN) ni con
// procesamiento fallando aparece la dirección en los logs.
func TestDireccionNoSeEscribeEnLogs(t *testing.T) {
	var buf bytes.Buffer
	previo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previo) })

	cat := &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}}
	id := uuid.New()
	h := NewHandlers(Deps{Operacion: viajeEn(opclient.ENTRANSITO), Procesamiento: &fakeProcesamiento{resp: posicionesMov()}, Catalogos: cat, Reloj: relojFijo})
	peticionRol(t, h.ListarPosicionesViaje, http.MethodGet, "/", id.String(), "", "monitorista")
	seguir(t, hSeguimiento(opclient.ENTRANSITO, &fakeProcesamiento{resp: posicionesMov()}, cat))
	if buf.Len() == 0 {
		t.Fatal("la prueba no capturó logs; el WARN del umbral debía salir")
	}
	if strings.Contains(buf.String(), direccionSecreta) || strings.Contains(buf.String(), "direccion") {
		t.Errorf("la dirección aparece en logs: %s", buf.String())
	}
}
