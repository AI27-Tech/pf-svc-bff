package agregacion

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/estados"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	"github.com/AI27-Tech/pf-svc-bff/internal/tracking"
)

// TTLUmbralFrescura es cuánto vive el umbral de frescura en la caché del
// proceso. El bff no consume catalogo.actualizado (no está declarado en su
// registro de eventos), así que la caché solo se apoya en el vencimiento: un
// cambio del umbral tarda como máximo este tiempo en verse en otra réplica. La
// réplica que atiende el PUT actualiza su caché al instante.
const TTLUmbralFrescura = 30 * time.Second

// rolesEscrituraUmbral fijan el umbral de frescura (DEC-159 #16.12, DEC-152).
// catalogos no revisa rol: la guarda es del bff.
var rolesEscrituraUmbral = map[roles.Rol]bool{
	roles.RolAdministrador: true,
	roles.RolCoordinador:   true,
}

// umbralCache guarda el último umbral leído hasta su vencimiento. El valor cero
// es útil: sin lectura previa se considera vencido.
// shortcut: sin singleflight, varias lecturas concurrentes tras el vencimiento
// llaman a catalogos a la vez; pasar a singleflight si el volumen lo justifica.
type umbralCache struct {
	mu      sync.Mutex
	valor   time.Duration
	vence   time.Time
	vigente bool
}

func (c *umbralCache) leer(ahora time.Time) (time.Duration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.vigente || !ahora.Before(c.vence) {
		return 0, false
	}
	return c.valor, true
}

func (c *umbralCache) guardar(valor time.Duration, ahora time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.valor, c.vence, c.vigente = valor, ahora.Add(TTLUmbralFrescura), true
}

// umbralFrescura devuelve el umbral vigente: de la caché si no venció, y si no
// de catalogos con el Bearer de quien consulta. ok es false si no se pudo
// obtener; el llamador no debe declarar ninguna posición en vivo (DEC-159 #11).
func (h *Handlers) umbralFrescura(ctx context.Context, bearer string) (time.Duration, bool) {
	if v, ok := h.umbral.leer(h.deps.Reloj()); ok {
		return v, true
	}
	if h.deps.Catalogos == nil {
		return 0, false
	}
	u, err := h.deps.Catalogos.ObtenerUmbralFrescura(ctx, bearer)
	if err != nil || u == nil || u.UmbralSegundos < 1 {
		// Solo el motivo: el error del adaptador no debe llegar al log tal cual.
		motivo, _ := motivoFalloCanal(err)
		slog.WarnContext(ctx, "bff: umbral de frescura no disponible, las posiciones se marcan stale", slog.String("motivo", motivo))
		return 0, false
	}
	v := time.Duration(u.UmbralSegundos) * time.Second
	h.umbral.guardar(v, h.deps.Reloj())
	return v, true
}

// enCurso dice si el viaje está en curso (DEC-159 #16.6); lo usa la lectura del canal interno.
func enCurso(e estados.EstadoViaje) bool {
	switch e {
	case estados.EstadoEnEmbarque, estados.EstadoEnTransito, estados.EstadoEnDestino, estados.EstadoEnDescarga:
		return true
	}
	return false
}

// vistaSeguimiento compone la vista del cliente. No lleva posición de la
// escolta, ni frescura, movimiento o dirección derivados de ella (DEC-172 #5):
// el bff no llama a procesamiento para esta audiencia. `posicion` y `posiciones`
// quedan ausentes.
func vistaSeguimiento(d opclient.ViajeDetalle) bffclient.ViajeSeguimiento {
	return tracking.Componer(d)
}

// ObtenerUmbralFrescura reenvía a catalogos.obtenerUmbralFrescura. Solo
// audiencia Interna; el Cliente nunca recibe el umbral, solo la frescura ya
// calculada. De paso refresca la caché.
func (h *Handlers) ObtenerUmbralFrescura(w http.ResponseWriter, r *http.Request) {
	const op = "obtenerUmbralFrescura"
	if !h.soloInterno(w, r, op) {
		return
	}
	u, err := h.deps.Catalogos.ObtenerUmbralFrescura(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		escribirError(w, err)
		return
	}
	h.cachearUmbral(u)
	escribirJSON(w, http.StatusOK, u)
}

// FijarUmbralFrescura reenvía a catalogos.fijarUmbralFrescura. Solo
// administrador y coordinador; el rol se evalúa antes de llamar a catalogos. La
// validación del valor (entero >= 1) es de catalogos y su 400 se propaga.
func (h *Handlers) FijarUmbralFrescura(w http.ResponseWriter, r *http.Request) {
	const op = "fijarUmbralFrescura"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesEscrituraUmbral) {
		return
	}
	var cuerpo catclient.UmbralFrescuraEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	u, err := h.deps.Catalogos.FijarUmbralFrescura(r.Context(), r.Header.Get("Authorization"), cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	h.cachearUmbral(u)
	escribirJSON(w, http.StatusOK, u)
}

// ObtenerUmbralAlertaSinSenal reenvía a catalogos.obtenerUmbralAlertaSinSenal
// (DEC-166 #5). Solo audiencia Interna; el Cliente nunca lo recibe. Sin caché:
// el bff no usa este valor, solo lo reenvía.
func (h *Handlers) ObtenerUmbralAlertaSinSenal(w http.ResponseWriter, r *http.Request) {
	const op = "obtenerUmbralAlertaSinSenal"
	if !h.soloInterno(w, r, op) {
		return
	}
	u, err := h.deps.Catalogos.ObtenerUmbralAlertaSinSenal(r.Context(), r.Header.Get("Authorization"))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, u)
}

// FijarUmbralAlertaSinSenal reenvía a catalogos.fijarUmbralAlertaSinSenal. Solo
// administrador y coordinador, evaluado antes de llamar a catalogos. La
// validación del valor es de catalogos y su 400 se propaga.
func (h *Handlers) FijarUmbralAlertaSinSenal(w http.ResponseWriter, r *http.Request) {
	const op = "fijarUmbralAlertaSinSenal"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesEscrituraUmbral) {
		return
	}
	var cuerpo catclient.UmbralAlertaSinSenalEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	u, err := h.deps.Catalogos.FijarUmbralAlertaSinSenal(r.Context(), r.Header.Get("Authorization"), cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, u)
}

func (h *Handlers) cachearUmbral(u *catclient.UmbralFrescura) {
	if u != nil && u.UmbralSegundos >= 1 {
		h.umbral.guardar(time.Duration(u.UmbralSegundos)*time.Second, h.deps.Reloj())
	}
}
