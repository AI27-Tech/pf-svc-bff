package agregacion

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/AI27-Tech/pf-svc-bff/internal/tokenctx"
	"github.com/google/uuid"
)

// --- Flujo interno del panel (bff como única puerta pública) ----------------
//
// Reenvíos a operacion con operationId homónimo (DEC-105): detalle interno, ETA,
// asignación, bitácora, incidencias y estadías. El bff solo exige audiencia
// Interna antes de reenviar (un Cliente recibe 403) y propaga el Bearer;
// operacion es la autoridad de rol, estado y conflictos, y su
// 400/401/403/404/409 (con codigo) se propaga tal cual. La vista NO se recorta:
// es la superficie interna. Las entradas se decodifican con el tipo de bff y se
// traducen al de operacion; las salidas de forma idéntica salen tal cual (como
// crearViaje/listarViajes).

// viajeInterno exige audiencia Interna y lee el {id} del viaje. Devuelve false y
// ya escribió el error cuando no procede.
func (h *Handlers) viajeInterno(w http.ResponseWriter, r *http.Request, op string) (opclient.Id, bool) {
	if !h.soloInterno(w, r, op) {
		return opclient.Id{}, false
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: %s: id invalido", op))
		return opclient.Id{}, false
	}
	return id, true
}

// ObtenerViajeInterno delega en operacion.obtenerViaje y devuelve el detalle
// interno (estado canónico + condiciones), no la vista de seguimiento del
// cliente. Ruta protegida, solo Interna. `ejecutivo` y `reaccion` reciben 403
// sin llegar a operacion (DEC-149 #16); fuera de alcance, el 404 de operacion
// se propaga.
func (h *Handlers) ObtenerViajeInterno(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "obtenerViajeInterno")
	if !ok || rechazarSinViajes(w, r, "obtenerViajeInterno") {
		return
	}
	lectura := h.iniciarCanal(r, id) // en paralelo con operacion; el estado se aplica al final
	defer lectura.detener()
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	out := aViajeDetalle(*detalle)
	out.Viaje.Cliente = h.clienteDeViaje(ctx, r.Header.Get("Authorization"), detalle.Viaje)
	out.Canal = lectura.resultado(r.Context(), detalle.Viaje.Estado)
	escribirJSON(w, http.StatusOK, out)
}

// registrarFalloClienteDetalle registra por qué el detalle salió sin cliente. Un 401/403
// de catalogos es configuración o permisos rotos, no una degradación pasajera: va a Error.
// No registra el error: un fallo de transporte de net/http trae la URL interna con el
// cliente_id. Solo categoría y status; sin token ni nombre.
func registrarFalloClienteDetalle(ctx context.Context, viaje uuid.UUID, err error) {
	cat := platformerrors.AsCategory(err)
	attrs := []any{slog.String("componente", "catalogos"), slog.String("viaje_id", viaje.String()), slog.String("categoria", cat.String()), slog.Int("status", cat.HTTPStatus())}
	if cat == platformerrors.CategoryNoAutorizado || cat == platformerrors.CategoryProhibido {
		slog.ErrorContext(ctx, "catalogos rechazó la lectura de clientes del detalle", attrs...)
		return
	}
	slog.WarnContext(ctx, "catalogos no respondió la lectura de clientes del detalle", attrs...)
}

// clienteDeViaje resuelve ViajeInterno.cliente (DEC-184) con la misma lectura de
// catalogos que la bandeja (clientesPorLote) y el mismo resultado: un cliente que
// ya no está sale solo con su id; un viaje sin cliente, sin campo. A diferencia de
// la bandeja, que falla la página si catalogos falla, aquí un fallo de catalogos
// omite el campo y registra el aviso: el nombre es decoración del detalle y no
// debe tumbarlo (el panel cae al id con `cliente_id`).
func (h *Handlers) clienteDeViaje(ctx context.Context, bearer string, v opclient.Viaje) *bffclient.ClienteViajeResumen {
	if v.ClienteId == nil || h.deps.Catalogos == nil { // cmd/api standalone no cablea catalogos (I5)
		return nil
	}
	clientes, err := h.clientesPorLote(ctx, bearer, []catclient.Id{*v.ClienteId})
	if err != nil {
		registrarFalloClienteDetalle(ctx, v.Id, err)
		return nil
	}
	c := bffclient.ClienteViajeResumen{Id: *v.ClienteId}
	// El contrato deja `nombre` ausente si no hay nombre; un string vacío no cae al id en el panel.
	if cl, ok := clientes[*v.ClienteId]; ok && cl.Nombre != "" {
		c.Nombre = &cl.Nombre
	}
	return &c
}

// FijarEta delega en operacion.fijarEta y, como transicionarViaje, recompone el
// detalle interno con ObtenerViaje (operacion responde el Viaje plano).
func (h *Handlers) FijarEta(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "fijarEta")
	if !ok {
		return
	}
	var cuerpo bffclient.EtaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	if _, err := h.deps.Operacion.FijarEta(ctx, id, opclient.EtaEntrada(cuerpo)); err != nil {
		escribirError(w, err)
		return
	}
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aViajeDetalle(*detalle))
}

// AsignarRecursos delega en operacion.asignarRecursos (reserva atómica + APROBADO
// → ASIGNADO, ADR 31).
func (h *Handlers) AsignarRecursos(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "asignarRecursos")
	if !ok {
		return
	}
	var cuerpo bffclient.AsignacionEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	asignacion, err := h.deps.Operacion.AsignarRecursos(ctx, id, opclient.AsignacionEntrada(cuerpo))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, asignacion)
}

// ListarBitacora delega en operacion.listarBitacora: UNA página, con el cursor
// opcional del query.
func (h *Handlers) ListarBitacora(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "listarBitacora")
	if !ok {
		return
	}
	var params opclient.ListarBitacoraParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	pagina, err := h.deps.Operacion.ListarBitacora(ctx, id, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, pagina)
}

// RegistrarEntradaBitacora delega en operacion.registrarEntradaBitacora
// (append-only; el autor sale del token aguas abajo). 201.
func (h *Handlers) RegistrarEntradaBitacora(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "registrarEntradaBitacora")
	if !ok {
		return
	}
	var cuerpo bffclient.EntradaBitacoraEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	entrada, err := h.deps.Operacion.RegistrarEntradaBitacora(ctx, id, opclient.EntradaBitacoraEntrada(cuerpo))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, entrada)
}

// AbrirIncidencia delega en operacion.abrirIncidencia (el rol del token decide
// la facultad). 201.
func (h *Handlers) AbrirIncidencia(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "abrirIncidencia")
	if !ok {
		return
	}
	var cuerpo bffclient.IncidenciaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	inc, err := h.deps.Operacion.AbrirIncidencia(ctx, id, opclient.IncidenciaEntrada(cuerpo))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, inc)
}

// ResolverIncidencia delega en operacion.resolverIncidencia (solo supervisor o
// administrador, lo impone operacion).
func (h *Handlers) ResolverIncidencia(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "resolverIncidencia")
	if !ok {
		return
	}
	iid, err := uuidDe(r.PathValue("iid"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: resolverIncidencia: id de incidencia invalido"))
		return
	}
	var cuerpo bffclient.ResolucionIncidenciaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	inc, err := h.deps.Operacion.ResolverIncidencia(ctx, id, iid, opclient.ResolucionIncidenciaEntrada(cuerpo))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, inc)
}

// ListarEstadias delega en operacion.listarEstadias: UNA página, con el cursor
// opcional del query.
func (h *Handlers) ListarEstadias(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "listarEstadias")
	if !ok {
		return
	}
	var params opclient.ListarEstadiasParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	pagina, err := h.deps.Operacion.ListarEstadias(ctx, id, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, pagina)
}

// AbrirEstadia delega en operacion.abrirEstadia. Los enums de motivo y eje son
// tipos distintos en cada paquete generado; operacion valida sus valores. 201.
func (h *Handlers) AbrirEstadia(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "abrirEstadia")
	if !ok {
		return
	}
	var cuerpo bffclient.EstadiaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	est, err := h.deps.Operacion.AbrirEstadia(ctx, id, opclient.EstadiaEntrada{
		Motivo:          opclient.MotivoEstadia(cuerpo.Motivo),
		EjeAutorizacion: opclient.EjeAutorizacionEstadia(cuerpo.EjeAutorizacion),
	})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, est)
}

// CerrarEstadia delega en operacion.cerrarEstadia. El cuerpo es vacío por
// contrato (el servidor fija el cierre), así que no se lee.
func (h *Handlers) CerrarEstadia(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "cerrarEstadia")
	if !ok {
		return
	}
	eid, err := uuidDe(r.PathValue("eid"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: cerrarEstadia: id de estadia invalido"))
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	est, err := h.deps.Operacion.CerrarEstadia(ctx, id, eid)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, est)
}

// --- Flujo interno, grupo 2 (E8-T9/T10/T12/T13) ------------------------------
//
// Roster, fecha/hora del servicio, histórico de incidencias, ficha técnica y
// catálogo de GPS. Misma mecánica: audiencia Interna antes de reenviar, vista sin
// recortar, errores por escribirError (409 con codigo incluido).

// ListarUnidades delega en operacion.listarUnidades: UNA página del roster, con
// el cursor opcional del query. Solo jefe_operativo y administrador; el resto
// recibe el 403 de operacion. Agrega el vehículo y los custodios legibles desde
// catalogos (tracer.38, DT-19) para que el panel no muestre UUID.
func (h *Handlers) ListarUnidades(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "listarUnidades") {
		return
	}
	var params opclient.ListarUnidadesParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	bearer := r.Header.Get("Authorization")
	ctx := tokenctx.Con(r.Context(), bearer)
	pagina, err := h.deps.Operacion.ListarUnidades(ctx, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	out := bffclient.PaginaUnidades{CursorSiguiente: pagina.CursorSiguiente}
	if out.Items, err = h.unidadesLegibles(ctx, bearer, pagina.Items); err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, out)
}

// unidadesLegibles aplica unidadLegible a cada unidad. Nunca devuelve nil: una
// lista vacía sale como [] en el JSON.
func (h *Handlers) unidadesLegibles(ctx context.Context, bearer string, us []opclient.Unidad) ([]bffclient.Unidad, error) {
	out := make([]bffclient.Unidad, 0, len(us))
	for _, u := range us {
		legible, err := h.unidadLegible(ctx, bearer, u)
		if err != nil {
			return nil, err
		}
		out = append(out, legible)
	}
	return out, nil
}

// unidadLegible copia la unidad de operacion y le agrega el económico, las
// placas y el nombre de los custodios. Un vehículo o custodio que ya no está en
// el catálogo (404) se omite y el panel muestra su id; cualquier otro error
// hace fallar la lista.
//
// shortcut: una lectura a catalogos por vehículo y por custodio de la página
// (N+1, en proceso dentro de core); pasar a una lectura por lote si el roster
// crece más allá de unas decenas de unidades.
func (h *Handlers) unidadLegible(ctx context.Context, bearer string, u opclient.Unidad) (bffclient.Unidad, error) {
	out := bffclient.Unidad{
		Id:           u.Id,
		VehiculoId:   u.VehiculoId,
		CustodiosIds: u.CustodiosIds,
		Activa:       u.Activa,
		ClienteId:    u.ClienteId,
	}
	if u.Tipo != nil {
		t := bffclient.UnidadTipo(*u.Tipo)
		out.Tipo = &t
	}
	v, err := h.deps.Catalogos.ObtenerVehiculo(ctx, bearer, catclient.Id(u.VehiculoId))
	switch {
	case err == nil:
		out.Vehiculo = &bffclient.VehiculoUnidad{Economico: v.Economico, Placas: v.Placas}
	case platformerrors.AsCategory(err) != platformerrors.CategoryNoEncontrado:
		return out, err
	}
	custodios := make([]bffclient.CustodioUnidad, 0, len(u.CustodiosIds))
	for _, id := range u.CustodiosIds {
		c, err := h.deps.Catalogos.ObtenerCustodio(ctx, bearer, catclient.Id(id))
		switch {
		case err == nil:
			custodios = append(custodios, bffclient.CustodioUnidad{Id: id, Nombre: c.Nombre})
		case platformerrors.AsCategory(err) != platformerrors.CategoryNoEncontrado:
			return out, err
		}
	}
	out.Custodios = &custodios
	return out, nil
}

// CompletarFechaHora delega en operacion.completarFechaHora y, como fijarEta,
// recompone el detalle interno con ObtenerViaje (el contrato devuelve
// ViajeDetalle). Un viaje terminal es 409 viaje_en_estado_terminal.
func (h *Handlers) CompletarFechaHora(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "completarFechaHora")
	if !ok {
		return
	}
	var cuerpo bffclient.FechaHoraEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	if _, err := h.deps.Operacion.CompletarFechaHora(ctx, id, opclient.FechaHoraEntrada(cuerpo)); err != nil {
		escribirError(w, err)
		return
	}
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aViajeDetalle(*detalle))
}

// ListarIncidencias delega en operacion.listarIncidencias: UNA página del
// histórico (en_atencion y resuelta), con tipo_interno crudo.
func (h *Handlers) ListarIncidencias(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "listarIncidencias")
	if !ok {
		return
	}
	var params opclient.ListarIncidenciasParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	pagina, err := h.deps.Operacion.ListarIncidencias(ctx, id, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, pagina)
}

// ObtenerFicha delega en operacion.obtenerFicha.
func (h *Handlers) ObtenerFicha(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "obtenerFicha")
	if !ok {
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	ficha, err := h.deps.Operacion.ObtenerFicha(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, ficha)
}

// GuardarFicha delega en operacion.guardarFicha. Replica el handler de
// operacion: un campo desconocido es 400 (additionalProperties: false) y, como el
// tipo generado no distingue `"tracto": null` de la propiedad ausente, el null se
// detecta en el JSON crudo y viaja como &Tracto{} (borrar); ausente queda nil (no
// tocar). Se decodifica directo al tipo de operacion: mismo schema, y así no hay
// que traducir las colecciones anidadas.
func (h *Handlers) GuardarFicha(w http.ResponseWriter, r *http.Request) {
	id, ok := h.viajeInterno(w, r, "guardarFicha")
	if !ok {
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: guardarFicha: cuerpo de la peticion invalido: %v", err))
		return
	}
	var cuerpo opclient.FichaTecnicaEntrada
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cuerpo); err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: guardarFicha: cuerpo de la peticion invalido: %v", err))
		return
	}
	if cuerpo.Tracto == nil && campoNulo(raw, "tracto") {
		cuerpo.Tracto = &opclient.Tracto{}
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	ficha, err := h.deps.Operacion.GuardarFicha(ctx, id, cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, ficha)
}

// rolesLecturaGps leen los GPS (DEC-158 #1). cotizacion y ejecutivo quedan
// fuera; catalogos no revisa rol, así que la guarda es del bff.
var rolesLecturaGps = map[roles.Rol]bool{
	roles.RolJefeOperativo: true,
	roles.RolMonitorista:   true,
	roles.RolSupervisor:    true,
	roles.RolCoordinador:   true,
	roles.RolAdministrador: true,
	roles.RolReaccion:      true,
}

// ListarGps delega en catalogos.listarGps: UNA página de dispositivos activos
// para el selector de la ficha, con el cursor opcional del query.
func (h *Handlers) ListarGps(w http.ResponseWriter, r *http.Request) {
	if !h.soloRoles(w, r, "listarGps", rolesLecturaGps) {
		return
	}
	var params catclient.ListarGpsParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		params.Cursor = &c
	}
	pagina, err := h.deps.Catalogos.ListarGps(r.Context(), r.Header.Get("Authorization"), params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, pagina)
}

// rolesLecturaPosiciones leen las posiciones de la escolta (DEC-158, DEC-159
// #16.9). reaccion, cotizacion y ejecutivo quedan fuera; la vista de Reacción se
// habilita después. procesamiento no revisa rol: la guarda es del bff.
var rolesLecturaPosiciones = map[roles.Rol]bool{
	roles.RolJefeOperativo: true,
	roles.RolAdministrador: true,
	roles.RolMonitorista:   true,
	roles.RolSupervisor:    true,
	roles.RolCoordinador:   true,
}

// ListarPosicionesViaje reenvía a procesamiento.listarPosicionesViaje. Orden de
// las guardas: audiencia Interna y rol (403), id (400), alcance vía operacion
// (404 si el viaje está fuera de alcance) y solo entonces las posiciones de
// procesamiento, que no conoce el alcance por cliente. La lectura del canal es
// la excepción: se lanza antes, en paralelo con operacion, y su resultado se
// descarta (sin registrar fallo) si operacion falla o el viaje no está en
// curso. La lectura de operacion es la misma del detalle interno, que ya aplica
// el alcance de monitorista, supervisor y coordinador.
func (h *Handlers) ListarPosicionesViaje(w http.ResponseWriter, r *http.Request) {
	const op = "listarPosicionesViaje"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesLecturaPosiciones) {
		return
	}
	if h.deps.Procesamiento == nil {
		escribirError(w, platformerrors.NewDegradado("bff: %s: procesamiento no está configurado", op))
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: %s: id invalido", op))
		return
	}
	lectura := h.iniciarCanal(r, id) // en paralelo con las demás lecturas; el estado se aplica al final
	defer lectura.detener()
	bearer := r.Header.Get("Authorization")
	viaje, err := h.deps.Operacion.ObtenerViaje(tokenctx.Con(r.Context(), bearer), id)
	if err != nil {
		escribirError(w, err)
		return
	}
	pos, err := h.deps.Procesamiento.ListarPosicionesViaje(r.Context(), bearer, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	var umbral time.Duration
	var hayUmbral bool
	if len(pos.Posiciones) > 0 { // sin posiciones no hay movimiento que calcular ni umbral que leer
		umbral, hayUmbral = h.umbralFrescura(r.Context(), bearer)
	}
	out := aPosicionesViaje(*pos, h.deps.Reloj(), umbral, hayUmbral)
	out.Canal = lectura.resultado(r.Context(), viaje.Viaje.Estado)
	escribirJSON(w, http.StatusOK, out)
}

// aPosicionesViaje traduce la respuesta de procesamiento a la forma del schema
// de bff. Los campos son los mismos; no se copia vehicle_id ni payload (el
// contrato de procesamiento ya no los trae). `direccion` se reenvía tal como
// llega (puede ser nil) y no se escribe en logs ni en errores (DEC-165 #5);
// `movimiento` lo calcula el bff.
func aPosicionesViaje(p procclient.PosicionesViaje, ahora time.Time, umbral time.Duration, hayUmbral bool) bffclient.PosicionesViaje {
	out := bffclient.PosicionesViaje{ViajeId: p.ViajeId, Posiciones: make([]bffclient.PosicionUnidad, 0, len(p.Posiciones))}
	for _, x := range p.Posiciones {
		out.Posiciones = append(out.Posiciones, aPosicionUnidad(x, ahora, umbral, hayUmbral))
	}
	return out
}

// aPosicionUnidad traduce una posición de procesamiento a la de bff y le calcula
// `movimiento`. La comparten listarPosicionesViaje y listarEstadoVivoFlota.
func aPosicionUnidad(x procclient.PosicionUnidad, ahora time.Time, umbral time.Duration, hayUmbral bool) bffclient.PosicionUnidad {
	return bffclient.PosicionUnidad{
		UnidadId:       x.UnidadId,
		Fuente:         bffclient.PosicionUnidadFuente(x.Fuente),
		Objeto:         bffclient.PosicionUnidadObjeto(x.Objeto),
		Lat:            x.Lat,
		Lon:            x.Lon,
		LocatedAt:      x.LocatedAt,
		ReceivedAt:     x.ReceivedAt,
		Rumbo:          x.Rumbo,
		Velocidad:      x.Velocidad,
		EstadoVehiculo: x.EstadoVehiculo,
		Direccion:      x.Direccion,
		Movimiento:     movimiento(x.EstadoVehiculo, x.Velocidad, ahora.Sub(x.LocatedAt), umbral, hayUmbral),
	}
}
