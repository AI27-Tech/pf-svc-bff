package agregacion

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/estados"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"

	"github.com/google/uuid"

	"github.com/AI27-Tech/pf-svc-bff/internal/autorizacion"
	"github.com/AI27-Tech/pf-svc-bff/internal/tokenctx"
)

// plazoCanal es el timeout propio de la lectura del canal (DEC-170 #17d): el
// aviso es degradable y no debe retrasar el detalle ni las posiciones más que
// esto. Es var solo para que las pruebas lo acorten.
var plazoCanal = time.Second

// fallosCanal cuenta las lecturas del canal que no dieron respuesta útil (error,
// 404, 403 o timeout). Con el proveedor de métricas global sin configurar es un
// no-op.
var fallosCanal metric.Int64Counter

func init() {
	fallosCanal, _ = otel.Meter("pf-svc-bff").Int64Counter("bff.canal_senal.fallos",
		metric.WithDescription("Lecturas fallidas del estado del canal de GPS en procesamiento"))
}

// canalViaje devuelve el `canal` del viaje para los roles internos que leen
// posiciones (DEC-170 #13), o nil cuando no hay aviso que dar: rol sin acceso,
// procesamiento no configurado, viaje no en curso, 204/404, fallo (200 del bff
// sin canal) o un `estado` que el bff no conoce. Nunca cachea: cada llamada
// consulta procesamiento y un fallo no reutiliza un valor anterior.
func (h *Handlers) canalViaje(r *http.Request, id uuid.UUID, estado opclient.EstadoViaje) *bffclient.CanalSenal {
	c := autorizacion.ClaimsDe(r.Context())
	if h.deps.Procesamiento == nil || c == nil || !rolesLecturaPosiciones[roles.Rol(c.Rol)] || !enCurso(estados.EstadoViaje(estado)) {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), plazoCanal)
	defer cancel()
	ctx = tokenctx.Con(ctx, r.Header.Get("Authorization"))
	canal, err := h.deps.Procesamiento.ObtenerCanalViaje(ctx, r.Header.Get("Authorization"), id)
	if err != nil {
		fallosCanal.Add(r.Context(), 1)
		slog.WarnContext(r.Context(), "bff: viaje sin canal, procesamiento no respondió", slog.String("viaje_id", id.String()), slog.Any("error", err))
		return nil
	}
	if canal == nil { // 204: viaje no afectado
		return nil
	}
	switch canal.Estado {
	case procclient.EstadoCanalSenalNormal, procclient.EstadoCanalSenalCaido:
		return &bffclient.CanalSenal{Estado: bffclient.EstadoCanalSenal(canal.Estado), Desde: canal.Desde}
	}
	return nil
}
