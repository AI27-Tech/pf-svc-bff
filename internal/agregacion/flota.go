package agregacion

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/AI27-Tech/pf-svc-bff/internal/autorizacion"
)

// maxClientesFlota es el tope de clientes por lectura de flota (DEC-179): la
// lista viaja en la URL hacia procesamiento y el bff no parte el alcance en
// varias llamadas, que rompería el orden y el cursor por `viaje_id`.
const maxClientesFlota = 150

// CodigoAlcanceExcedeLimite es el `codigo` del 409 de un usuario con más de
// maxClientesFlota clientes efectivos. No es reintentable.
const CodigoAlcanceExcedeLimite = "alcance_excede_limite"

// rolesAlcanceGlobal leen la flota de todos los clientes (`alcance=todos`). Es
// una lista propia y cerrada: un rol que se sume a rolesLecturaPosiciones NO
// hereda el alcance global, queda con «mis clientes».
var rolesAlcanceGlobal = map[roles.Rol]bool{
	roles.RolJefeOperativo: true,
	roles.RolAdministrador: true,
}

var (
	// alcanceExcedido cuenta el 409 por más de maxClientesFlota clientes: una
	// condición permanente del usuario, aparte de la caída de procesamiento.
	alcanceExcedido metric.Int64Counter
	// fallosFlota cuenta las lecturas de flota a procesamiento que acabaron en 503.
	fallosFlota metric.Int64Counter
)

func init() {
	m := otel.Meter("pf-svc-bff")
	alcanceExcedido, _ = m.Int64Counter("bff.flota.alcance_excede_limite",
		metric.WithDescription("Lecturas de flota rechazadas con 409 por más de 150 clientes efectivos"))
	fallosFlota, _ = m.Int64Counter("bff.flota.procesamiento.fallos",
		metric.WithDescription("Lecturas de flota que fallaron en procesamiento (503)"))
}

// ListarEstadoVivoFlota reenvía a procesamiento.listarEstadoVivoFlota (DEC-179).
// Orden: audiencia Interna y rol (403); alcance UNA vez por petición, desde el
// token (nunca del query: solo se lee `cursor`); usuario sin clientes responde
// sin llamar a procesamiento; más de 150 clientes, 409; la lectura. Si
// procesamiento falla, 503 sin reutilizar un corte anterior. `movimiento` se
// calcula aquí con el umbral que se lee una vez. `direccion` nunca se registra.
func (h *Handlers) ListarEstadoVivoFlota(w http.ResponseWriter, r *http.Request) {
	const op = "listarEstadoVivoFlota"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesLecturaPosiciones) {
		return
	}
	if h.deps.Procesamiento == nil {
		escribirError(w, platformerrors.NewDegradado("bff: %s: procesamiento no está configurado", op))
		return
	}
	ctx, bearer := conToken(r)
	var params procclient.ListarEstadoVivoFlotaParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	if rolesAlcanceGlobal[roles.Rol(rolDe(r))] {
		params.Alcance = procclient.AlcanceFlotaTodos
	} else {
		mi, err := h.deps.Identidad.ObtenerMiAlcance(ctx)
		if err != nil {
			escribirError(w, err)
			return
		}
		ids := unicos(mi.ClientesEfectivosIds)
		switch {
		case len(ids) == 0: // nunca se lee como «todos»
			escribirJSON(w, http.StatusOK, bffclient.EstadoVivoFlota{
				GeneradoEn: h.deps.Reloj().UTC(), Viajes: []bffclient.ViajeEstadoVivo{},
			})
			return
		case len(ids) > maxClientesFlota:
			alcanceExcedido.Add(r.Context(), 1)
			slog.WarnContext(r.Context(), "bff: lectura de flota rechazada, alcance mayor al tope",
				slog.Int("clientes", len(ids)), slog.Int("tope", maxClientesFlota))
			escribirError(w, platformerrors.NewConflictoCodigo(CodigoAlcanceExcedeLimite,
				"bff: %s: el alcance del usuario excede el máximo de %d clientes", op, maxClientesFlota))
			return
		}
		params.Alcance = procclient.AlcanceFlotaClientes
		params.ClienteId = &ids
	}

	pag, err := h.deps.Procesamiento.ListarEstadoVivoFlota(r.Context(), bearer, params)
	if err == nil && pag == nil {
		err = platformerrors.NewRoto("bff: %s: respuesta vacía aguas abajo", op)
	}
	if err != nil {
		// Un 400 aguas abajo solo puede ser el cursor (el bff nunca arma un alcance
		// inválido): es del usuario. Todo lo demás es que no hay lectura.
		if platformerrors.AsCategory(err) == platformerrors.CategoryValidacion {
			escribirError(w, platformerrors.NewValidacion("bff: %s: cursor inválido", op))
			return
		}
		registrarFalloFlota(r.Context(), err)
		escribirError(w, platformerrors.NewDegradadoErr(err, "bff: %s: procesamiento no respondió", op))
		return
	}
	escribirJSON(w, http.StatusOK, h.aEstadoVivoFlota(r.Context(), bearer, *pag))
}

// rolDe es el rol del token; la guarda de rol ya garantizó que hay claims.
func rolDe(r *http.Request) string {
	if c := autorizacion.ClaimsDe(r.Context()); c != nil {
		return c.Rol
	}
	return ""
}

// unicos quita los ids repetidos conservando el orden: un cliente repetido
// cuenta una vez, como en procesamiento.
func unicos(ids []bffclient.Id) []procclient.Id {
	vistos := make(map[procclient.Id]struct{}, len(ids))
	out := make([]procclient.Id, 0, len(ids))
	for _, id := range ids {
		if _, ok := vistos[id]; !ok {
			vistos[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// registrarFalloFlota cuenta y registra la caída de procesamiento. No registra
// la respuesta ni nada de ella: solo el motivo y el error del cliente.
func registrarFalloFlota(ctx context.Context, err error) {
	motivo, cuenta := motivoFalloCanal(err)
	if !cuenta { // el usuario se fue: no es un fallo de procesamiento
		return
	}
	fallosFlota.Add(ctx, 1, metric.WithAttributes(attribute.String("motivo", motivo)))
	slog.WarnContext(ctx, "bff: lectura de flota sin respuesta de procesamiento", slog.String("motivo", motivo), slog.Any("error", err))
}

// aEstadoVivoFlota traduce la página de procesamiento. El umbral de frescura se
// lee UNA vez, y solo si hay alguna posición; sin él `movimiento` se omite.
func (h *Handlers) aEstadoVivoFlota(ctx context.Context, bearer string, p procclient.EstadoVivoFlota) bffclient.EstadoVivoFlota {
	var umbral time.Duration
	var hayUmbral, leido bool
	ahora := h.deps.Reloj()
	out := bffclient.EstadoVivoFlota{
		Canal: aCanal(p.Canal), CursorSiguiente: p.CursorSiguiente, GeneradoEn: p.GeneradoEn,
		Viajes: make([]bffclient.ViajeEstadoVivo, 0, len(p.Viajes)),
	}
	for _, v := range p.Viajes {
		if len(v.Posiciones) > 0 && !leido {
			umbral, hayUmbral = h.umbralFrescura(ctx, bearer)
			leido = true
		}
		pos := make([]bffclient.PosicionUnidad, 0, len(v.Posiciones))
		for _, x := range v.Posiciones {
			pos = append(pos, aPosicionUnidad(x, ahora, umbral, hayUmbral))
		}
		out.Viajes = append(out.Viajes, bffclient.ViajeEstadoVivo{
			ViajeId: v.ViajeId, ClienteId: v.ClienteId, Estado: v.Estado,
			CanalAfectado: v.CanalAfectado, Posiciones: pos,
		})
	}
	return out
}
