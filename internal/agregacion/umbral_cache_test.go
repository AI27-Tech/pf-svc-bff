package agregacion

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
)

// Pruebas de la caché del umbral de frescura (TTLUmbralFrescura) por la ruta
// interna flota/estado-vivo, con Reloj controlable. La primera posición de
// paginaFlota (moving, 60 s de antigüedad) es en_marcha con umbral 300 s y
// sin_senal con umbral 30 s: así se ve qué umbral usó la petición.

// flotaConReloj arma los handlers con un reloj que mueve la prueba.
func flotaConReloj(cat *fakeCatalogos, ahora *time.Time) *Handlers {
	pr := &fakeProcesamiento{flota: flotaFake{resp: paginaFlota()}}
	id := &fakeIdentidad{}
	id.misClientes = idsN(1)
	return NewHandlers(Deps{Identidad: id, Procesamiento: pr, Catalogos: cat, Reloj: func() time.Time { return *ahora }})
}

// movimientoPrimeraPosicion hace GET flota/estado-vivo y devuelve el `movimiento`
// de la primera posición (nil si se omite).
func movimientoPrimeraPosicion(t *testing.T, h *Handlers) *bffclient.MovimientoEscolta {
	t.Helper()
	_, code, body := getFlota(t, h, "", "monitorista")
	var got bffclient.EstadoVivoFlota
	if err := json.Unmarshal(body, &got); err != nil || code != http.StatusOK {
		t.Fatalf("status %d err %v: %s", code, err, body)
	}
	return got.Viajes[0].Posiciones[0].Movimiento
}

// (a) dentro del TTL se sirve de la caché; (b) vencido el TTL se vuelve a leer.
func TestUmbralCacheTTL(t *testing.T) {
	ahora := ahoraFijo
	cat := catUmbral300()
	h := flotaConReloj(cat, &ahora)

	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoEnMarcha)
	ahora = ahora.Add(TTLUmbralFrescura - time.Second)
	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoEnMarcha)
	if cat.lecturas != 1 {
		t.Fatalf("lecturas dentro del TTL = %d, se esperaba 1", cat.lecturas)
	}

	ahora = ahora.Add(2 * time.Second) // vencido
	cat.umbral.UmbralSegundos = 30
	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoSinSenal)
	if cat.lecturas != 2 {
		t.Fatalf("lecturas tras vencer = %d, se esperaba 2", cat.lecturas)
	}
}

// (c) el PUT del umbral deja el valor nuevo en la caché: la siguiente lectura
// lo usa sin esperar el TTL ni leer catalogos.
func TestFijarUmbralActualizaLaCache(t *testing.T) {
	ahora := ahoraFijo
	cat := catUmbral300()
	h := flotaConReloj(cat, &ahora)

	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoEnMarcha) // siembra 300
	if rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":30}`, "administrador"); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d", rec.Code)
	}
	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoSinSenal)
	if cat.lecturas != 1 {
		t.Fatalf("lecturas = %d, la caché debía servir el valor del PUT", cat.lecturas)
	}
}

// (d) un error de catalogos degrada (200, movimiento omitido) y no se cachea:
// la siguiente petición reintenta y, si catalogos ya responde, usa su valor.
func TestUmbralErrorDeCatalogosNoSeCachea(t *testing.T) {
	ahora := ahoraFijo
	cat := &fakeCatalogos{umbralFake: umbralFake{umbralErr: errors.New("catalogos caído")}}
	h := flotaConReloj(cat, &ahora)

	for i := 1; i <= 2; i++ {
		if m := movimientoPrimeraPosicion(t, h); m != nil {
			t.Fatalf("petición %d: movimiento %q, se esperaba omitido", i, *m)
		}
		if cat.lecturas != i {
			t.Fatalf("petición %d: lecturas %d, el error no debe cachearse", i, cat.lecturas)
		}
	}
	cat.umbralErr, cat.umbral = nil, &catclient.UmbralFrescura{UmbralSegundos: 300}
	verificarMovimiento(t, movimientoPrimeraPosicion(t, h), bffclient.MovimientoEnMarcha)
	if cat.lecturas != 3 {
		t.Fatalf("lecturas = %d, se esperaba el reintento", cat.lecturas)
	}
}
