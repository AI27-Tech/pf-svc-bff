package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	msgclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/mensajeria"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	bff "github.com/AI27-Tech/pf-svc-bff"
	"github.com/AI27-Tech/pf-svc-bff/internal/errores"
)

// MensajeriaHTTP implementa bff.MensajeriaPort con el cliente generado de
// mensajeria. Primera arista bff→mensajeria (emergencia del portal cliente,
// E7/tracer.17). A diferencia de operacion/identidad, estos métodos reciben el
// Bearer del usuario y lo propagan aguas abajo: mensajeria autoriza por los
// claims del token (cliente_id == Subject, audiencia; ADR 21 §6), así que el
// token DEBE llegar. Se inyecta con un RequestEditorFn por llamada; no toca el
// middleware ni los adaptadores existentes.
type MensajeriaHTTP struct {
	cli         *msgclient.ClientWithResponses
	presupuesto time.Duration
}

var _ bff.MensajeriaPort = (*MensajeriaHTTP)(nil)

// NewMensajeriaHTTP crea el adaptador apuntando a la URL base de mensajeria.
func NewMensajeriaHTTP(baseURL string, doer msgclient.HttpRequestDoer) (*MensajeriaHTTP, error) {
	opts := []msgclient.ClientOption{}
	if doer != nil {
		opts = append(opts, msgclient.WithHTTPClient(doer))
	}
	cli, err := msgclient.NewClientWithResponses(baseURL, opts...)
	if err != nil {
		return nil, fmt.Errorf("bff: crear cliente de mensajeria: %w", err)
	}
	return &MensajeriaHTTP{cli: cli, presupuesto: bff.PresupuestoMensajeria}, nil
}

// conBearer devuelve un RequestEditorFn que propaga el Authorization del usuario
// aguas abajo. Bearer vacío no añade cabecera (mensajeria responderá 401).
func conBearer(bearer string) msgclient.RequestEditorFn {
	return func(ctx context.Context, req *http.Request) error {
		if bearer != "" {
			req.Header.Set("Authorization", bearer)
		}
		return nil
	}
}

// deMensajeria traduce el status de mensajeria y, en un 409, conserva el código
// de máquina del cuerpo Error (emergencia_cerrada, conflicto_version_reclamo,
// stream_resync_required, …), como DeRespuesta con operacion. Se lee del cuerpo
// porque no todas las respuestas generadas traen un JSON409 tipado; sin
// código en el cuerpo queda el conflicto genérico.
//
// Un 502/503/504 es mensajeria (o el balanceador / Service Connect delante de
// ella) sin tareas sanas: indisponibilidad transitoria, igual que una conexión
// rechazada, así que sale Degradado (ADR 17) y no Roto. Solo aplica a
// mensajeria: DeStatus, compartido con los demás adaptadores, no cambia.
func deMensajeria(op string, status int, cuerpo []byte) error {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return platformerrors.NewDegradado("bff: %s: mensajeria no disponible (status %d)", op, status)
	}
	var e msgclient.Error
	if status == http.StatusConflict {
		_ = json.Unmarshal(cuerpo, &e)
	}
	return errores.DeRespuesta(op, status, e.Codigo)
}

// ListarEmergencias reenvía a mensajeria.listarEmergencias. mensajeria proyecta
// por audiencia según el token (vista mínima para el cliente, ADR 21 §6).
func (a *MensajeriaHTTP) ListarEmergencias(ctx context.Context, bearer string, viajeID msgclient.Id) (*msgclient.PaginaEmergencias, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ListarEmergenciasWithResponse(ctx, viajeID, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarEmergencias", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("ListarEmergencias", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// ActivarEmergencia reenvía a mensajeria.activarEmergencia. Idempotente por
// activacion_id; 201 (nuevo) o 200 (reentrega, idempotente=true) traen el caso.
func (a *MensajeriaHTTP) ActivarEmergencia(ctx context.Context, bearer string, viajeID msgclient.Id, body msgclient.ActivarEmergenciaEntrada) (*msgclient.CasoEmergencia, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ActivarEmergenciaWithResponse(ctx, viajeID, body, conBearer(bearer))
	if err != nil {
		return nil, false, errores.DeTransporte("ActivarEmergencia", err)
	}
	if resp.JSON201 != nil {
		return resp.JSON201, false, nil
	}
	if resp.JSON200 != nil {
		return resp.JSON200, true, nil
	}
	return nil, false, deMensajeria("ActivarEmergencia", resp.StatusCode(), resp.Body)
}

// AgregarNotaEmergencia reenvía a mensajeria.agregarNotaEmergencia. La respuesta
// del portal cliente no lleva cuerpo; basta con el éxito (201).
func (a *MensajeriaHTTP) AgregarNotaEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID msgclient.Id, body msgclient.NotaEmergenciaEntrada) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.AgregarNotaEmergenciaWithResponse(ctx, viajeID, emergenciaID, body, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("AgregarNotaEmergencia", err)
	}
	if resp.JSON201 == nil {
		return deMensajeria("AgregarNotaEmergencia", resp.StatusCode(), resp.Body)
	}
	return nil
}

// --- Atención interna del caso (panel de Reacción, E7/tracer.17) -----------
// Cinco acciones de escritura del operador interno. Misma mecánica que arriba:
// presupuesto, propagación del Bearer y traducción de error de transporte/status.
// mensajeria autoriza por los claims (ADR 21 §6).

// ReclamarEmergencia reenvía a mensajeria.reclamarEmergencia. Devuelve el reclamo
// abierto (201); un 409 lo traduce DeStatus a conflicto de versión.
func (a *MensajeriaHTTP) ReclamarEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID msgclient.Id, body msgclient.ReclamarEmergenciaJSONRequestBody) (*msgclient.Reclamo, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ReclamarEmergenciaWithResponse(ctx, viajeID, emergenciaID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ReclamarEmergencia", err)
	}
	if resp.JSON201 == nil {
		return nil, deMensajeria("ReclamarEmergencia", resp.StatusCode(), resp.Body)
	}
	return resp.JSON201, nil
}

// LiberarReclamoEmergencia reenvía a mensajeria.liberarReclamoEmergencia. La
// version_esperada viaja como query (params); la respuesta no lleva cuerpo, así
// que el éxito es un 2xx.
func (a *MensajeriaHTTP) LiberarReclamoEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID, reclamoID msgclient.Id, params msgclient.LiberarReclamoEmergenciaParams) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.LiberarReclamoEmergenciaWithResponse(ctx, viajeID, emergenciaID, reclamoID, &params, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("LiberarReclamoEmergencia", err)
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return deMensajeria("LiberarReclamoEmergencia", resp.StatusCode(), resp.Body)
	}
	return nil
}

// TransferirEmergencia reenvía a mensajeria.transferirEmergencia. Devuelve el
// reclamo resultante (201).
func (a *MensajeriaHTTP) TransferirEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID msgclient.Id, body msgclient.TransferirEmergenciaJSONRequestBody) (*msgclient.Reclamo, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.TransferirEmergenciaWithResponse(ctx, viajeID, emergenciaID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("TransferirEmergencia", err)
	}
	if resp.JSON201 == nil {
		return nil, deMensajeria("TransferirEmergencia", resp.StatusCode(), resp.Body)
	}
	return resp.JSON201, nil
}

// ResolverEmergencia reenvía a mensajeria.resolverEmergencia. Devuelve el caso
// actualizado (200).
func (a *MensajeriaHTTP) ResolverEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID msgclient.Id, body msgclient.ResolverEmergenciaJSONRequestBody) (*msgclient.CasoEmergencia, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ResolverEmergenciaWithResponse(ctx, viajeID, emergenciaID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ResolverEmergencia", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("ResolverEmergencia", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// CerrarEmergencia reenvía a mensajeria.cerrarEmergencia (sin cuerpo). Devuelve
// el caso cerrado (200).
func (a *MensajeriaHTTP) CerrarEmergencia(ctx context.Context, bearer string, viajeID, emergenciaID msgclient.Id) (*msgclient.CasoEmergencia, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.CerrarEmergenciaWithResponse(ctx, viajeID, emergenciaID, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("CerrarEmergencia", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("CerrarEmergencia", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// --- Conversación del viaje para el portal cliente (E9-T8) -----------------
// La conversación se identifica por el viaje (DEC-029): el id de ruta del portal
// es el viaje_id y se resuelve a conversacion_id (conversacionID). Misma mecánica que emergencias: presupuesto, propagación del Bearer
// y traducción de error. mensajeria autoriza por los claims (ADR 21 §6).

// conversacionID traduce el id que entrega el handler al conversacion_id de
// mensajeria. Solo la audiencia Cliente llega con viaje_id (portal,
// /viajes/{id}/conversacion*): se resuelve con obtenerConversacionDeViaje. Con
// audiencia interna (o sin claims) el id ya es el conversacion_id y pasa sin
// cambio. Misma regla que tenía el adaptador en proceso de pf-svc-core.
// shortcut: el tipo de id se infiere de la audiencia, no del puerto; separar los
// métodos de viaje en MensajeriaPort y borrar este despacho cuando exista.
// El ctx ya trae el presupuesto de la operación que llama.
func (a *MensajeriaHTTP) conversacionID(ctx context.Context, op, bearer string, id msgclient.Id) (msgclient.Id, error) {
	if c := auth.ClaimsFromContext(ctx); c == nil || c.Audiencia != auth.AudienciaCliente {
		return id, nil
	}
	r, err := a.cli.ObtenerConversacionDeViajeWithResponse(ctx, id, conBearer(bearer))
	if err != nil {
		return msgclient.Id{}, errores.DeTransporte(op, err)
	}
	if r.JSON200 == nil {
		return msgclient.Id{}, deMensajeria(op, r.StatusCode(), r.Body)
	}
	return r.JSON200.Id, nil
}

// ObtenerConversacion reenvía a mensajeria.obtenerConversacion. Devuelve el
// Conversacion completo; el handler lo recorta a la vista de cliente. El id es
// viaje_id (Cliente) o conversacion_id (interno); ver conversacionID.
func (a *MensajeriaHTTP) ObtenerConversacion(ctx context.Context, bearer string, id msgclient.Id) (*msgclient.Conversacion, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	convID, err := a.conversacionID(ctx, "ObtenerConversacion", bearer, id)
	if err != nil {
		return nil, err
	}
	resp, err := a.cli.ObtenerConversacionWithResponse(ctx, convID, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ObtenerConversacion", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("ObtenerConversacion", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// ListarMensajes reenvía a mensajeria.listarMensajes. Pagina por secuencia
// (antes_de/despues_de/limite); la respuesta trae hay_mas, no cursor.
func (a *MensajeriaHTTP) ListarMensajes(ctx context.Context, bearer string, id msgclient.Id, params msgclient.ListarMensajesParams) (*msgclient.PaginaMensajes, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	convID, err := a.conversacionID(ctx, "ListarMensajes", bearer, id)
	if err != nil {
		return nil, err
	}
	resp, err := a.cli.ListarMensajesWithResponse(ctx, convID, &params, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarMensajes", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("ListarMensajes", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// EnviarMensaje reenvía a mensajeria.enviarMensaje (idempotente por
// client_message_id). 200 (reintento) o 201 (nuevo) traen el mensaje; el 409
// (solo lectura tras el cierre) lo traduce DeStatus a conflicto.
func (a *MensajeriaHTTP) EnviarMensaje(ctx context.Context, bearer string, id msgclient.Id, body msgclient.EnviarMensajeEntrada) (*msgclient.Mensaje, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	convID, err := a.conversacionID(ctx, "EnviarMensaje", bearer, id)
	if err != nil {
		return nil, err
	}
	resp, err := a.cli.EnviarMensajeWithResponse(ctx, convID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("EnviarMensaje", err)
	}
	if resp.JSON201 != nil {
		return resp.JSON201, nil
	}
	if resp.JSON200 != nil {
		return resp.JSON200, nil
	}
	// deMensajeria propaga el codigo del 409 (conversacion_solo_lectura tras el
	// cierre, DEC-030/DEC-041) y mapea 502/503/504 a Degradado.
	return nil, deMensajeria("EnviarMensaje", resp.StatusCode(), resp.Body)
}

// --- Bandeja y conversación interna del pool (E8-T15) ----------------------
// Misma mecánica que arriba: presupuesto, propagación del Bearer y traducción de
// error. mensajeria autoriza por los claims (membresía efectiva en el pool).
// ObtenerConversacion/ListarMensajes/EnviarMensaje NO se redefinen: la superficie
// interna reutiliza los de arriba (devuelven el tipo completo; el recorte a vista
// de cliente vive en el handler de cliente, no aquí).

// ListarTrabajoBandeja reenvía a mensajeria.listarTrabajoMiBandeja: la cola del
// pool del sujeto, SIN {id} (cola única, DEC-103). mensajeria resuelve la bandeja
// del sujeto por su membresía; el bff solo propaga el Bearer. El 409 fuera de
// ventana (stream_resync_required) lo traduce DeStatus.
func (a *MensajeriaHTTP) ListarTrabajoBandeja(ctx context.Context, bearer string, params msgclient.ListarTrabajoMiBandejaParams) (*msgclient.TrabajoBandeja, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ListarTrabajoMiBandejaWithResponse(ctx, &params, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarTrabajoBandeja", err)
	}
	if resp.JSON200 == nil {
		return nil, deMensajeria("ListarTrabajoBandeja", resp.StatusCode(), resp.Body)
	}
	return resp.JSON200, nil
}

// ReclamarConversacion reenvía a mensajeria.reclamarConversacion. Devuelve el
// reclamo abierto (201); un 409 es conflicto de versión (conflicto_version_reclamo).
func (a *MensajeriaHTTP) ReclamarConversacion(ctx context.Context, bearer string, conversacionID msgclient.Id, body msgclient.VersionEsperadaEntrada) (*msgclient.Reclamo, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ReclamarConversacionWithResponse(ctx, conversacionID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ReclamarConversacion", err)
	}
	if resp.JSON201 == nil {
		return nil, deMensajeria("ReclamarConversacion", resp.StatusCode(), resp.Body)
	}
	return resp.JSON201, nil
}

// LiberarReclamo reenvía a mensajeria.liberarReclamo. La version_esperada viaja
// como query; la respuesta no lleva cuerpo, así que el éxito es un 2xx.
func (a *MensajeriaHTTP) LiberarReclamo(ctx context.Context, bearer string, conversacionID, reclamoID msgclient.Id, params msgclient.LiberarReclamoParams) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.LiberarReclamoWithResponse(ctx, conversacionID, reclamoID, &params, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("LiberarReclamo", err)
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return deMensajeria("LiberarReclamo", resp.StatusCode(), resp.Body)
	}
	return nil
}

// TransferirConversacion reenvía a mensajeria.transferirConversacion. Devuelve el
// reclamo del responsable destino (201).
func (a *MensajeriaHTTP) TransferirConversacion(ctx context.Context, bearer string, conversacionID msgclient.Id, body msgclient.TransferenciaEntrada) (*msgclient.Reclamo, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.TransferirConversacionWithResponse(ctx, conversacionID, body, conBearer(bearer))
	if err != nil {
		return nil, errores.DeTransporte("TransferirConversacion", err)
	}
	if resp.JSON201 == nil {
		return nil, deMensajeria("TransferirConversacion", resp.StatusCode(), resp.Body)
	}
	return resp.JSON201, nil
}

// MarcarAtendida reenvía a mensajeria.marcarAtendida. Sin cuerpo de respuesta; el
// éxito es un 2xx (204). Un 409 es conflicto de versión.
func (a *MensajeriaHTTP) MarcarAtendida(ctx context.Context, bearer string, conversacionID msgclient.Id, body msgclient.VersionEsperadaEntrada) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.MarcarAtendidaWithResponse(ctx, conversacionID, body, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("MarcarAtendida", err)
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return deMensajeria("MarcarAtendida", resp.StatusCode(), resp.Body)
	}
	return nil
}

// RegistrarReciboEntregado reenvía a mensajeria.registrarReciboEntregado. Avanza
// el cursor de entrega del llamante; sin cuerpo (204).
func (a *MensajeriaHTTP) RegistrarReciboEntregado(ctx context.Context, bearer string, conversacionID msgclient.Id, body msgclient.ReciboEntrada) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.RegistrarReciboEntregadoWithResponse(ctx, conversacionID, body, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("RegistrarReciboEntregado", err)
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return deMensajeria("RegistrarReciboEntregado", resp.StatusCode(), resp.Body)
	}
	return nil
}

// RegistrarReciboLeido reenvía a mensajeria.registrarReciboLeido. Avanza el
// cursor de lectura del llamante; sin cuerpo (204).
func (a *MensajeriaHTTP) RegistrarReciboLeido(ctx context.Context, bearer string, conversacionID msgclient.Id, body msgclient.ReciboEntrada) error {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.RegistrarReciboLeidoWithResponse(ctx, conversacionID, body, conBearer(bearer))
	if err != nil {
		return errores.DeTransporte("RegistrarReciboLeido", err)
	}
	if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
		return deMensajeria("RegistrarReciboLeido", resp.StatusCode(), resp.Body)
	}
	return nil
}
