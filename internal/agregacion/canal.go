package agregacion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/estados"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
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

// CodigoCanalSinJSON marca el error de un 200 sin JSON del canal, para que la
// métrica lo distinga de un 5xx (el adaptador HTTP lo pone en `Codigo`).
const CodigoCanalSinJSON = "canal_sin_json"

// lecturaCanal es la lectura del canal en vuelo. Corre en paralelo con las
// demás lecturas de la ruta, así que el estado del viaje aún no se conoce al
// lanzarla: resultado lo aplica después. Siempre se cierra con detener.
type lecturaCanal struct {
	cancel context.CancelFunc
	hecho  chan struct{}
	id     uuid.UUID
	canal  *procclient.CanalSenal // válido tras <-hecho; nil si 204 o fallo
	// Fallo a registrar, válido tras <-hecho. No se registra en la goroutine: solo
	// cuenta si el viaje resulta en curso (un 404 de procesamiento por un viaje
	// aprobado o asignado, o la cancelación por carrera, no son fallos).
	motivo string
	err    error
	pila   []byte // solo con motivo "panico"
}

// iniciarCanal lanza la lectura del canal para los roles internos que leen
// posiciones (DEC-170 #13). Devuelve nil, sin llamar a procesamiento, si el rol
// no tiene acceso o procesamiento no está configurado. El plazo propio cuelga
// del contexto de la petición; no cachea.
func (h *Handlers) iniciarCanal(r *http.Request, id uuid.UUID) *lecturaCanal {
	c := autorizacion.ClaimsDe(r.Context())
	if h.deps.Procesamiento == nil || c == nil || !rolesLecturaPosiciones[roles.Rol(c.Rol)] {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), plazoCanal)
	ctx = tokenctx.Con(ctx, r.Header.Get("Authorization"))
	l := &lecturaCanal{cancel: cancel, hecho: make(chan struct{}), id: id}
	go func() {
		defer close(l.hecho)
		defer func() { // el aviso es degradable: un pánico aquí no debe tumbar el proceso
			if p := recover(); p != nil {
				l.canal = nil
				l.motivo, l.err, l.pila = "panico", fmt.Errorf("pánico: %v", p), debug.Stack()
			}
		}()
		canal, err := h.deps.Procesamiento.ObtenerCanalViaje(ctx, r.Header.Get("Authorization"), id)
		if err != nil {
			if motivo, cuenta := motivoFalloCanal(err); cuenta {
				l.motivo, l.err = motivo, err
			}
			return
		}
		l.canal = canal
	}()
	return l
}

// detener cancela la lectura y espera a que termine, para no dejar goroutines
// colgadas. Seguro con nil y repetido.
func (l *lecturaCanal) detener() {
	if l == nil {
		return
	}
	l.cancel()
	<-l.hecho
}

// resultado espera la lectura y devuelve el `canal`, o nil cuando no hay aviso
// que dar: viaje no en curso (con el estado leído en la misma petición), rol sin
// acceso, 204/404, fallo (200 del bff sin canal) o un `estado` que el bff no conoce.
// El fallo de la lectura se registra aquí y solo si el viaje está en curso.
func (l *lecturaCanal) resultado(ctx context.Context, estado opclient.EstadoViaje) *bffclient.CanalSenal {
	if l == nil || !enCurso(estados.EstadoViaje(estado)) {
		return nil
	}
	<-l.hecho
	if l.err != nil {
		registrarFalloCanal(ctx, l.id, l.motivo, l.err, l.pila)
		return nil
	}
	if l.canal == nil { // 204: viaje no afectado, o fallo
		return nil
	}
	return aCanal(l.canal)
}

// aCanal traduce el canal de procesamiento; un `estado` que el bff no conoce es
// «sin aviso» (nil).
func aCanal(c *procclient.CanalSenal) *bffclient.CanalSenal {
	if c == nil {
		return nil
	}
	switch c.Estado {
	case procclient.EstadoCanalSenalNormal, procclient.EstadoCanalSenalCaido:
		return &bffclient.CanalSenal{Estado: bffclient.EstadoCanalSenal(c.Estado), Desde: c.Desde}
	}
	return nil
}

// motivoFalloCanal clasifica el error para el atributo `motivo` de la métrica.
// context.Canceled no cuenta: es el cliente que se fue o la cancelación propia
// tras un fallo de otra lectura, no un fallo de procesamiento.
func motivoFalloCanal(err error) (string, bool) {
	switch {
	case errors.Is(err, context.Canceled):
		return "", false
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", true
	}
	switch platformerrors.AsCategory(err) {
	case platformerrors.CategoryNoEncontrado:
		return "404", true
	case platformerrors.CategoryProhibido:
		return "403", true
	case platformerrors.CategoryRoto:
		if platformerrors.CodigoDe(err) == CodigoCanalSinJSON {
			return "sin_json", true
		}
		return "5xx", true
	case platformerrors.CategoryDegradado:
		return "red", true
	}
	return "otro", true
}

func registrarFalloCanal(ctx context.Context, id uuid.UUID, motivo string, err error, pila []byte) {
	fallosCanal.Add(ctx, 1, metric.WithAttributes(attribute.String("motivo", motivo)))
	if pila != nil { // un pánico es un defecto de programación, no un aviso de procesamiento
		slog.ErrorContext(ctx, "bff: pánico al leer el canal", slog.String("viaje_id", id.String()), slog.Any("error", err), slog.String("pila", string(pila)))
		return
	}
	slog.WarnContext(ctx, "bff: viaje sin canal, procesamiento no respondió", slog.String("viaje_id", id.String()), slog.String("motivo", motivo), slog.Any("error", err))
}
