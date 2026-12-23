package agregacion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	idclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/identidad"
	msgclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/mensajeria"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/AI27-Tech/pf-svc-bff/internal/autorizacion"
	"github.com/AI27-Tech/pf-svc-bff/internal/descarga"
	"github.com/AI27-Tech/pf-svc-bff/internal/tokenctx"
	"github.com/AI27-Tech/pf-svc-bff/internal/tracking"
	"github.com/google/uuid"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

// ahora es la fuente de tiempo para el `generado_en` del expediente de descarga.
// Variable de paquete para que la prueba pueda sustituirla por un reloj fijo; en
// produccion es la hora real en UTC.
var ahora = func() time.Time { return time.Now().UTC() }

// Handlers implementa las seis operaciones de la fase (a) de bff.yaml. Cada
// handler usa SOLO tipos generados de pf-pkg-contracts para su cuerpo de
// entrada/salida (regla 6 de 00): bff no define formas de wire a mano.
//
// bff agrega, autoriza y adapta; no guarda (bff.md (a)). Ningun handler orquesta
// una escritura multi-servicio (bff.md (h) R5).
type Handlers struct {
	deps   Deps
	umbral umbralCache
}

// NewHandlers construye los handlers con los puertos ya resueltos.
func NewHandlers(d Deps) *Handlers {
	if d.Reloj == nil {
		d.Reloj = time.Now
	}
	return &Handlers{deps: d}
}

// IniciarSesion delega en identidad.emitirSesion. Ruta publica: bff NO valida
// credenciales, solo reenvia (bff.yaml).
func (h *Handlers) IniciarSesion(w http.ResponseWriter, r *http.Request) {
	var cuerpo bffclient.CredencialesEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	// El contrato de bff y el de identidad comparten la forma de credenciales;
	// se traduce explicitamente para no acoplar los dos paquetes generados.
	sesion, err := h.deps.Identidad.EmitirSesion(r.Context(), idclient.CredencialesEntrada{
		Usuario:       cuerpo.Usuario,
		Contrasena:    cuerpo.Contrasena,
		SegundoFactor: cuerpo.SegundoFactor,
	})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, aSesionBff(sesion))
}

// RefrescarSesion delega en identidad.refrescarSesion. Es el punto de
// reevaluacion de claims (ADR 26). Ruta publica (el refresh token es la prueba).
func (h *Handlers) RefrescarSesion(w http.ResponseWriter, r *http.Request) {
	var cuerpo bffclient.RefrescoEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	sesion, err := h.deps.Identidad.RefrescarSesion(r.Context(), idclient.RefrescoEntrada{
		RefreshToken: cuerpo.RefreshToken,
	})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aSesionBff(sesion))
}

// CerrarSesion delega en identidad.revocarSesion. Ruta protegida: el sesion_id a
// revocar sale de las claims verificadas, nunca de un parametro (P10). identidad
// publica sesion.revocada.
func (h *Handlers) CerrarSesion(w http.ResponseWriter, r *http.Request) {
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: cerrarSesion: sin claims"))
		return
	}
	id, err := uuidDe(claims.SesionID)
	if err != nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: cerrarSesion: sesion_id invalido en el token"))
		return
	}
	if err := h.deps.Identidad.RevocarSesion(tokenctx.Con(r.Context(), r.Header.Get("Authorization")), id); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// CrearViaje delega en operacion.crearViaje. El estado inicial lo fija el rol del
// token en operacion (DEC-026); bff reenvia, no decide. Solo Operacion
// (jefe_operativo y administrador): el cliente crea una solicitud y recibe 403
// aqui (ADR 38). Exige además audiencia Interno, como autorizarSolicitud: un rol
// de personal en un token de audiencia Cliente no basta. Ruta protegida.
func (h *Handlers) CrearViaje(w http.ResponseWriter, r *http.Request) {
	if !autorizarSolicitud(w, r, "crearViaje", false, rolesCreanViaje) {
		return
	}
	var cuerpo bffclient.CrearViajeEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	viaje, err := h.deps.Operacion.CrearViaje(ctx, aCrearViajeOperacion(cuerpo))
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, viaje)
}

// rolesSinViajes no listan viajes ni leen su detalle interno (DEC-149 #16):
// Reacción ve el viaje de su caso por obtenerEmergencia y el Ejecutivo pide lo
// operativo por el chat interno.
var rolesSinViajes = map[roles.Rol]bool{
	roles.RolEjecutivo: true,
	roles.RolReaccion:  true,
}

// rechazarSinViajes escribe 403 y devuelve true si el rol del token está en
// rolesSinViajes. Lo aplica el bff porque operacion deja a Reacción leer
// obtenerViaje para componer el detalle de su caso.
func rechazarSinViajes(w http.ResponseWriter, r *http.Request, op string) bool {
	c := autorizacion.ClaimsDe(r.Context())
	if c == nil || !rolesSinViajes[roles.Rol(c.Rol)] {
		return false
	}
	escribirError(w, platformerrors.NewProhibido("bff: %s: el rol %q no lee viajes", op, c.Rol))
	return true
}

// ListarViajes delega en operacion.listarViajes, que filtra por el alcance del
// llamante (DEC-149): fuera de alcance el viaje no aparece. El tenant y el rol
// salen del token y el alcance se resuelve en servidor (DEC-053). `ejecutivo` y
// `reaccion` reciben 403 sin llegar a operacion (DEC-149 #16). Cada fila sale
// como ViajeResumen; para la audiencia Interno lleva además el cliente y la
// escolta vigente (DEC-149 #11), y para el Cliente no (DEC-149 #14).
func (h *Handlers) ListarViajes(w http.ResponseWriter, r *http.Request) {
	if rechazarSinViajes(w, r, "listarViajes") {
		return
	}
	var params opclient.ListarViajesParams
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		c := opclient.Cursor(cursor)
		params.Cursor = &c
	}
	if estado := r.URL.Query().Get("estado"); estado != "" {
		e := opclient.EstadoViaje(estado)
		params.Estado = &e
	}
	bearer := r.Header.Get("Authorization")
	ctx := tokenctx.Con(r.Context(), bearer)
	pagina, err := h.deps.Operacion.ListarViajes(ctx, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	out := bffclient.PaginaViajesResumen{Items: make([]bffclient.ViajeResumen, 0, len(pagina.Items)), CursorSiguiente: pagina.CursorSiguiente}
	for _, v := range pagina.Items {
		// destinos sin arribo, fecha y tracto para ambas audiencias (DEC-167 #6 y #9, DEC-187).
		out.Items = append(out.Items, bffclient.ViajeResumen{
			Id: v.Id, Estado: string(v.Estado), Origen: v.Origen,
			Destinos: tracking.DestinosCliente(v.Destinos), FechaHoraServicio: v.FechaHoraServicio, Tracto: tracking.Tracto(v.Tracto),
		})
	}
	if c := autorizacion.ClaimsDe(r.Context()); c != nil && c.Audiencia == auth.AudienciaInterno {
		if err := h.componerResumenInterno(ctx, bearer, pagina.Items, out.Items); err != nil {
			escribirError(w, err)
			return
		}
	}
	escribirJSON(w, http.StatusOK, out)
}

// componerResumenInterno llena en items (la misma página, en el mismo orden que
// viajes) el cliente con su nombre y las unidades de la escolta vigente con su
// económico. Nombres y económicos salen de catalogos en una lectura por lote
// cada uno. Un cliente o vehículo que ya no está en el catálogo sale solo con su
// id; un viaje sin escolta, con unidades vacío.
//
// shortcut: una lectura de la escolta por viaje de la página (N+1 acotado a la
// página, en proceso dentro de core) porque operacion no expone la escolta por
// lote; pedirla por lote en el contrato si la página crece.
func (h *Handlers) componerResumenInterno(ctx context.Context, bearer string, viajes []opclient.Viaje, items []bffclient.ViajeResumen) error {
	escoltas := make([][]opclient.Unidad, len(viajes))
	var clientesIDs, vehiculosIDs []catclient.Id
	for i, v := range viajes {
		if v.ClienteId != nil && !slices.Contains(clientesIDs, *v.ClienteId) {
			clientesIDs = append(clientesIDs, *v.ClienteId)
		}
		e, err := h.deps.Operacion.ObtenerAsignacion(ctx, v.Id)
		// Un 404 es un viaje que salió del alcance entre la lista y esta lectura:
		// sale sin escolta en vez de tumbar la página.
		if platformerrors.AsCategory(err) == platformerrors.CategoryNoEncontrado {
			continue
		}
		if err != nil {
			return err
		}
		escoltas[i] = e.Unidades
		for _, u := range e.Unidades {
			if !slices.Contains(vehiculosIDs, u.VehiculoId) {
				vehiculosIDs = append(vehiculosIDs, u.VehiculoId)
			}
		}
	}
	clientes, err := h.clientesPorLote(ctx, bearer, clientesIDs)
	if err != nil {
		return err
	}
	economicos := map[catclient.Id]*string{}
	if len(vehiculosIDs) > 0 {
		p, err := h.deps.Catalogos.ListarVehiculos(ctx, bearer, catclient.ListarVehiculosParams{Ids: &vehiculosIDs})
		if err != nil {
			return err
		}
		for _, v := range p.Items {
			economicos[v.Id] = v.Economico
		}
	}
	for i, v := range viajes {
		if v.ClienteId != nil {
			c := bffclient.ClienteViajeResumen{Id: *v.ClienteId}
			if cl, ok := clientes[*v.ClienteId]; ok {
				c.Nombre = &cl.Nombre
			}
			items[i].Cliente = &c
		}
		unidades := make([]bffclient.UnidadViajeResumen, 0, len(escoltas[i]))
		for _, u := range escoltas[i] {
			unidades = append(unidades, bffclient.UnidadViajeResumen{Id: u.Id, Economico: economicos[u.VehiculoId]})
		}
		items[i].Unidades = &unidades
	}
	return nil
}

// ListarClientes delega en catalogos.listarClientes para poblar el selector de
// cliente al crear un viaje por Operación (E8-T11) y resolver nombres en la
// bandeja (DEC-118). Reenvía el cursor y propaga
// el Bearer; catalogos devuelve SOLO clientes activos (DEC-101 #1). El filtro de
// alcance del jefe_operativo (DEC-026 #3) todavía NO se aplica aquí (pendiente,
// DEC-101 #2). La respuesta se traduce al tipo de bff (espejo de catalogos,
// paquetes generados distintos). Solo audiencia Interna.
func (h *Handlers) ListarClientes(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "listarClientes") {
		return
	}
	var params catclient.ListarClientesParams
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		c := catclient.Cursor(cursor)
		params.Cursor = &c
	}
	pagina, err := h.deps.Catalogos.ListarClientes(r.Context(), r.Header.Get("Authorization"), params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aClientesBff(pagina))
}

// ListarTiposServicio delega en catalogos.listarValoresCatalogo (tipo fijo
// tipos_servicio) para poblar el selector del wizard de solicitud del cliente
// (E9-T4). Solo audiencia Cliente. Filtra a los valores activo y recorta a la
// vista mínima (codigo, etiqueta): un valor inactivo no es seleccionable y el
// cliente no ve estado/version. Ruta protegida.
func (h *Handlers) ListarTiposServicio(w http.ResponseWriter, r *http.Request) {
	if !h.soloCliente(w, r, "listarTiposServicio") {
		return
	}
	var params catclient.ListarValoresCatalogoParams
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		c := catclient.Cursor(cursor)
		params.Cursor = &c
	}
	pagina, err := h.deps.Catalogos.ListarTiposServicio(r.Context(), r.Header.Get("Authorization"), params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aTiposServicioCliente(pagina))
}

// SeguirViaje delega en operacion.obtenerViaje y compone los hitos V1 por
// polling (ADR 27). El cliente recibe el hito traducido, nunca el token tecnico
// (E2-T2). Ruta protegida.
func (h *Handlers) SeguirViaje(w http.ResponseWriter, r *http.Request) {
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: seguirViaje: id invalido"))
		return
	}
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	// Composicion pura de hitos (E2-T2/E2-T3). Traduce estado tecnico -> hito y
	// colapsa el bucle multi-parada; el cliente nunca ve el token tecnico.
	escribirJSON(w, http.StatusOK, vistaSeguimiento(*detalle))
}

// TransicionarViajeCliente delega en operacion.transicionarViaje la única acción
// de escritura del cliente sobre el ciclo de vida del viaje: cancelarlo
// (E9-T7 / DEC-111; ya no puede rechazar la escolta, DEC-148 #14). Solo audiencia Cliente: un actor interno recibe 403 antes de
// reenviar. operacion es la única autoridad de transición y aplica el aislamiento
// por tenant (el cliente solo su viaje, DEC-112; viaje ajeno -> 404) y la facultad
// (solo CANCELADO_POR_CLIENTE) más el motivo obligatorio (DEC-111). El
// bff solo filtra audiencia y reenvía; no replica el grafo. Devuelve la vista de
// seguimiento del cliente (como seguirViaje), nunca el detalle interno (DEC-006):
// operacion.transicionarViaje responde el Viaje plano, así que se recompone la
// vista leyendo el detalle con ObtenerViaje. Ruta protegida.
func (h *Handlers) TransicionarViajeCliente(w http.ResponseWriter, r *http.Request) {
	// Audiencia Cliente ANTES de reenviar: esta superficie es del portal cliente.
	// Un actor interno transiciona por la superficie interna, no por aquí.
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: transicionarViajeCliente: sin claims"))
		return
	}
	if claims.Audiencia != auth.AudienciaCliente {
		escribirError(w, platformerrors.NewProhibido("bff: transicionarViajeCliente: solo para el portal del cliente"))
		return
	}

	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: transicionarViajeCliente: id invalido"))
		return
	}

	var cuerpo bffclient.TransicionEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}

	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	// operacion valida arista, aislamiento, facultad y motivo. Su 400/401/403/404/
	// 409 se propaga tal cual. El Viaje devuelto se descarta: la respuesta al
	// cliente es la vista de seguimiento recompuesta.
	if _, err := h.deps.Operacion.TransicionarViaje(ctx, id, aTransicionOperacion(cuerpo)); err != nil {
		escribirError(w, err)
		return
	}
	// Recompone la vista de cliente tras aplicar la transición, sin exponer el
	// estado canónico ni las condiciones (DEC-006), igual que seguirViaje.
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, vistaSeguimiento(*detalle))
}

// TransicionarViaje registra una transición de estado validada desde la
// superficie interna (E8-T14, bff.yaml: transicionarViaje). Espejo de
// TransicionarViajeCliente con audiencia invertida: exige audiencia Interna (un
// actor Cliente recibe 403; los clientes transicionan por su propia ruta). Igual
// que la de cliente, operacion es la única autoridad: valida la arista, la
// facultad de cierre, el motivo_cierre (DEC-113) y los conflictos (409 con
// codigo); el bff no replica el grafo. A diferencia de la vista de cliente, la
// respuesta es el detalle interno (ViajeDetalle: estado canónico + condiciones),
// no la vista de seguimiento que oculta ambos (DEC-006). operacion.transicionarViaje
// responde el Viaje plano, así que se recompone el detalle leyendo ObtenerViaje.
// Ruta protegida.
func (h *Handlers) TransicionarViaje(w http.ResponseWriter, r *http.Request) {
	// Audiencia Interna ANTES de reenviar: esta superficie es del panel interno.
	// Un cliente transiciona por /transiciones-cliente, no por aquí.
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: transicionarViaje: sin claims"))
		return
	}
	if claims.Audiencia != auth.AudienciaInterno {
		escribirError(w, platformerrors.NewProhibido("bff: transicionarViaje: solo para la superficie interna"))
		return
	}

	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: transicionarViaje: id invalido"))
		return
	}

	var cuerpo bffclient.TransicionEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}

	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))
	// operacion valida arista, facultad, motivo de cierre y conflictos. Su
	// 400/401/403/404/409 se propaga tal cual. El Viaje devuelto se descarta: la
	// respuesta es el detalle interno recompuesto.
	if _, err := h.deps.Operacion.TransicionarViaje(ctx, id, aTransicionOperacion(cuerpo)); err != nil {
		escribirError(w, err)
		return
	}
	// Recompone el detalle interno tras aplicar la transición, con el estado
	// canónico y las condiciones (al revés de la vista de cliente, DEC-006).
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aViajeDetalle(*detalle))
}

// --- Descarga del expediente de UN viaje (E6-T3 / E6-HU-026, DEC-022 #7) ----

// DescargarViaje compone el expediente de descarga de UN viaje leyendo de
// operacion (la fuente exacta y actual), NUNCA de reportes. Solo usuarios
// internos (DEC-022 #7): un cliente recibe 403 ANTES de componer dato alguno. El
// alcance fino lo resuelve operacion; su 403/404 se propaga tal cual. Tras
// componer con exito, pide a operacion que DEJE el rastro de auditoria de la
// descarga (exactamente una vez por descarga exitosa); bff no escribe auditoria
// (no tiene base de datos). Ruta protegida.
//
// Exclusiones duras (DEC-009/DEC-039): el expediente no contiene cuenta espejo
// ni clave_amago (no existen en el origen ni en el contrato). Es descarga de UN
// viaje; no hay ruta de lote (V2, DEC-023).
func (h *Handlers) DescargarViaje(w http.ResponseWriter, r *http.Request) {
	// 1. Autorizacion por audiencia ANTES de componer nada: la descarga es solo
	//    para usuarios internos (DEC-022 #7). Un cliente -> 403 (Prohibido).
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: descargarViaje: sin claims"))
		return
	}
	if claims.Audiencia != auth.AudienciaInterno {
		escribirError(w, platformerrors.NewProhibido("bff: descargarViaje: la descarga del expediente es solo para usuarios internos"))
		return
	}
	// Solo el monitoreo descarga el expediente (DEC-157 #2): mismo mapa de roles
	// que los adjuntos. El rol se evalua aqui, antes que el alcance que resuelve
	// operacion, igual que en viajeMonitoreo.
	if !h.soloMonitoreo(w, r, "descargarViaje") {
		return
	}

	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: descargarViaje: id invalido"))
		return
	}

	// El Bearer del usuario viaja en el ctx para que el adaptador HTTP lo
	// propague a operacion: registrarDescargaViaje deja el actor del rastro de
	// auditoria a partir de claims.Subject (E1-T7), que sin el token quedaria
	// vacio. El adaptador en proceso de core ignora el ctx-bearer (ya tiene los
	// claims en el ctx).
	ctx := tokenctx.Con(r.Context(), r.Header.Get("Authorization"))

	// 2. Composicion: ficha + bitacora + auditoria, leyendo de operacion. El
	//    alcance fino lo resuelve operacion: cualquier 403 (fuera de alcance) o
	//    404 (viaje inexistente) se propaga tal cual, sin componer el resto.
	detalle, err := h.deps.Operacion.ObtenerViaje(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	bitacora, err := h.bitacoraCompleta(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}
	auditoria, err := h.auditoriaCompleta(ctx, id)
	if err != nil {
		escribirError(w, err)
		return
	}

	expediente := descarga.Componer(*detalle, bitacora, auditoria, ahora())

	// 3. Rastro de auditoria: tras componer con exito, operacion deja el registro
	//    de la descarga (actor, viaje, momento; E1-T7) en SU transaccion.
	//    Exactamente una vez por descarga exitosa. Si operacion falla al
	//    registrar, la descarga no se entrega: no se sirve un expediente cuya
	//    descarga no quedo auditada.
	if _, err := h.deps.Operacion.RegistrarDescargaViaje(ctx, id); err != nil {
		escribirError(w, err)
		return
	}

	escribirJSON(w, http.StatusOK, expediente)
}

// bitacoraCompleta agota la paginacion de la bitacora del viaje: pide pagina a
// pagina hasta que operacion no devuelve cursor siguiente. El expediente lleva
// el historico completo, no una pagina (E6-T3). Nunca devuelve nil.
func (h *Handlers) bitacoraCompleta(ctx context.Context, id opclient.Id) ([]opclient.EntradaBitacora, error) {
	todas := []opclient.EntradaBitacora{}
	var cursor *opclient.Cursor
	for {
		pagina, err := h.deps.Operacion.ListarBitacora(ctx, id, opclient.ListarBitacoraParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		if pagina == nil {
			break
		}
		todas = append(todas, pagina.Items...)
		if pagina.CursorSiguiente == nil || *pagina.CursorSiguiente == "" {
			break
		}
		sig := opclient.Cursor(*pagina.CursorSiguiente)
		cursor = &sig
	}
	return todas, nil
}

// auditoriaCompleta agota la paginacion de la auditoria del viaje, igual que
// bitacoraCompleta. Nunca devuelve nil.
func (h *Handlers) auditoriaCompleta(ctx context.Context, id opclient.Id) ([]opclient.RegistroAuditoria, error) {
	todos := []opclient.RegistroAuditoria{}
	var cursor *opclient.Cursor
	for {
		pagina, err := h.deps.Operacion.ConsultarAuditoria(ctx, id, opclient.ConsultarAuditoriaParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		if pagina == nil {
			break
		}
		todos = append(todos, pagina.Items...)
		if pagina.CursorSiguiente == nil || *pagina.CursorSiguiente == "" {
			break
		}
		sig := opclient.Cursor(*pagina.CursorSiguiente)
		cursor = &sig
	}
	return todos, nil
}

// --- Emergencia del portal cliente (E7/tracer.17, ADR 21 §6) --------------
// bff reenvía a mensajeria propagando el Bearer del usuario; mensajeria autoriza
// por los claims y proyecta la vista mínima del cliente. bff traduce la vista
// interna del caso a la vista cliente (sin origen, actor ni reclamo).

// ListarEmergenciasCliente delega en mensajeria.listarEmergencias y devuelve la
// vista mínima: el indicador agregado "emergencia activa" y los casos por
// fecha/hora. Ruta protegida.
func (h *Handlers) ListarEmergenciasCliente(w http.ResponseWriter, r *http.Request) {
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: listarEmergencias: id invalido"))
		return
	}
	pagina, err := h.deps.Mensajeria.ListarEmergencias(r.Context(), r.Header.Get("Authorization"), id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aEmergenciasCliente(pagina))
}

// ActivarEmergenciaCliente delega en mensajeria.activarEmergencia (idempotente
// por activacion_id). Rechaza el viaje terminal con 409 (DEC-135 #5). Devuelve
// 201 (nuevo) o 200 (reentrega) con la vista cliente del caso. Ruta protegida.
func (h *Handlers) ActivarEmergenciaCliente(w http.ResponseWriter, r *http.Request) {
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: activarEmergencia: id invalido"))
		return
	}
	var cuerpo bffclient.ActivarEmergenciaClienteEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	caso, status, err := h.activar(r, id, cuerpo.ActivacionId)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, status, aEmergenciaCliente(caso))
}

// AgregarNotaEmergenciaCliente delega en mensajeria.agregarNotaEmergencia. La
// respuesta del portal cliente no lleva cuerpo: 201 al agregar. Ruta protegida.
func (h *Handlers) AgregarNotaEmergenciaCliente(w http.ResponseWriter, r *http.Request) {
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: agregarNota: id de viaje invalido"))
		return
	}
	eid, err := uuidDe(r.PathValue("eid"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: agregarNota: id de emergencia invalido"))
		return
	}
	var cuerpo bffclient.NotaEmergenciaClienteEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.AgregarNotaEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid,
		msgclient.NotaEmergenciaEntrada{Cuerpo: cuerpo.Cuerpo}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// --- Conversación del viaje para el portal cliente (E9-T8, DEC-029) --------
// La conversación se identifica por el viaje (DEC-029): el {id} de la ruta es el
// viaje. Solo audiencia Cliente (un actor interno usa la superficie interna de
// mensajería, no esta). bff propaga el Bearer; mensajeria autoriza por los claims
// y devuelve el Conversacion/Mensaje completos; el bff recorta a la vista de
// cliente (sin actor_real, rol, bandeja, reclamo), igual que emergencias.

// soloCliente exige audiencia Cliente antes de reenviar. Devuelve false y ya
// escribió el error (401 sin claims, 403 si es interno) cuando no procede.
func (h *Handlers) soloCliente(w http.ResponseWriter, r *http.Request, op string) bool {
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: %s: sin claims", op))
		return false
	}
	if claims.Audiencia != auth.AudienciaCliente {
		escribirError(w, platformerrors.NewProhibido("bff: %s: solo para el portal del cliente", op))
		return false
	}
	return true
}

// ObtenerConversacionViaje delega en mensajeria.obtenerConversacion (por viaje) y
// recorta a la vista de cliente. Ruta protegida, solo audiencia Cliente.
func (h *Handlers) ObtenerConversacionViaje(w http.ResponseWriter, r *http.Request) {
	if !h.soloCliente(w, r, "obtenerConversacionViaje") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: obtenerConversacionViaje: id invalido"))
		return
	}
	conv, err := h.deps.Mensajeria.ObtenerConversacion(r.Context(), r.Header.Get("Authorization"), id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aConversacionCliente(conv))
}

// ListarMensajesViaje delega en mensajeria.listarMensajes. Pagina por secuencia
// (antes_de/despues_de/limite); reenvía los params tal cual y recorta cada
// mensaje a la vista de cliente. Ruta protegida, solo audiencia Cliente.
func (h *Handlers) ListarMensajesViaje(w http.ResponseWriter, r *http.Request) {
	if !h.soloCliente(w, r, "listarMensajesViaje") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: listarMensajesViaje: id invalido"))
		return
	}
	params, err := mensajesParamsDe(r)
	if err != nil {
		escribirError(w, err)
		return
	}
	pagina, err := h.deps.Mensajeria.ListarMensajes(r.Context(), r.Header.Get("Authorization"), id, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aPaginaMensajesCliente(pagina))
}

// EnviarMensajeViaje delega en mensajeria.enviarMensaje (idempotente por
// client_message_id). Devuelve 201 (nuevo) o 200 (reintento) con la vista de
// cliente del mensaje; el 409 solo_lectura de mensajeria se propaga. Ruta
// protegida, solo audiencia Cliente.
func (h *Handlers) EnviarMensajeViaje(w http.ResponseWriter, r *http.Request) {
	if !h.soloCliente(w, r, "enviarMensajeViaje") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: enviarMensajeViaje: id invalido"))
		return
	}
	var cuerpo bffclient.EnviarMensajeClienteEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	msg, err := h.deps.Mensajeria.EnviarMensaje(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.EnviarMensajeEntrada{
			ClientMessageId: cuerpo.ClientMessageId,
			Cuerpo:          cuerpo.Cuerpo,
		})
	if err != nil {
		escribirError(w, err)
		return
	}
	// shortcut: 201 también en el reintento idempotente (mensajeria distingue 200);
	// actualizar si el frontend llega a ramificar sobre 200 vs 201. El cuerpo es
	// el mismo Mensaje en ambos casos, así que el cliente lo trata igual.
	escribirJSON(w, http.StatusCreated, aMensajeCliente(msg))
}

// mensajesParamsDe lee la paginación por secuencia (antes_de/despues_de/limite).
// Ausentes = sin filtro (mensajeria devuelve los más recientes). Mal formados =
// error de validación. No valida la exclusión mutua antes_de/despues_de: eso lo
// hace mensajeria, única autoridad de la historia.
func mensajesParamsDe(r *http.Request) (msgclient.ListarMensajesParams, error) {
	var p msgclient.ListarMensajesParams
	q := r.URL.Query()
	if s := q.Get("antes_de"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return p, platformerrors.NewValidacion("bff: listarMensajesViaje: antes_de invalido: %v", err)
		}
		p.AntesDe = &v
	}
	if s := q.Get("despues_de"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return p, platformerrors.NewValidacion("bff: listarMensajesViaje: despues_de invalido: %v", err)
		}
		p.DespuesDe = &v
	}
	if s := q.Get("limite"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil {
			return p, platformerrors.NewValidacion("bff: listarMensajesViaje: limite invalido: %v", err)
		}
		p.Limite = &v
	}
	return p, nil
}

// aConversacionCliente recorta el Conversacion de mensajeria a la vista de
// cliente: viaje_id, estado, atendida (derivada de atendida_en != null,
// DEC-014) y ultima_secuencia (cursor de dominio del bootstrap, ADR 28 §2).
// Descarta bandeja, reclamo, pool, version_reclamo y cliente_id.
func aConversacionCliente(c *msgclient.Conversacion) bffclient.ConversacionCliente {
	if c == nil {
		return bffclient.ConversacionCliente{}
	}
	atendida := c.AtendidaEn != nil
	return bffclient.ConversacionCliente{
		ViajeId:         c.ViajeId,
		Estado:          bffclient.ConversacionClienteEstado(c.Estado),
		Atendida:        &atendida,
		UltimaSecuencia: int64(c.UltimaSecuencia),
	}
}

// aMensajeCliente recorta el Mensaje de mensajeria a la vista de cliente. NUNCA
// expone actor_real ni rol interno: de_cliente deriva de la audiencia del autor
// (Cliente = lo escribió el cliente; Interno = AI27, "AI27 Operations", DEC-021).
func aMensajeCliente(m *msgclient.Mensaje) bffclient.MensajeCliente {
	if m == nil {
		return bffclient.MensajeCliente{}
	}
	return bffclient.MensajeCliente{
		Id:        m.Id,
		Secuencia: m.Secuencia,
		Cuerpo:    m.Cuerpo,
		EnviadoEn: m.CreadoEn,
		DeCliente: m.AudienciaAutor == msgclient.AudienciaCliente,
	}
}

// aPaginaMensajesCliente recorta la PaginaMensajes a la vista de cliente,
// conservando hay_mas (paginación por secuencia). Items nunca nil.
func aPaginaMensajesCliente(p *msgclient.PaginaMensajes) bffclient.PaginaMensajesCliente {
	out := bffclient.PaginaMensajesCliente{Items: []bffclient.MensajeCliente{}}
	if p == nil {
		return out
	}
	out.HayMas = p.HayMas
	for _, m := range p.Items {
		mm := m
		out.Items = append(out.Items, aMensajeCliente(&mm))
	}
	return out
}

// --- Bandeja y conversación interna del pool (E8-T15, DEC-006 invertido) ---
// Superficie interna del pool de Ejecutivos: bandeja de trabajo, reclamo,
// transferencia, atención y recibos, más la conversación/mensajes reutilizados.
// Todas exigen audiencia Interna (soloInterno). A diferencia de la vista de
// cliente, el bff NO recorta la respuesta: la audiencia interna ve el
// Conversacion/Mensaje completos (actor_real, reclamo, estado canónico). bff
// propaga el Bearer; mensajeria autoriza por los claims (membresía efectiva en
// el pool) y es la única autoridad de concurrencia (version_esperada).

// soloInterno exige audiencia Interna antes de reenviar. Espejo de soloCliente:
// devuelve false y ya escribió el error (401 sin claims, 403 si es Cliente)
// cuando no procede.
func (h *Handlers) soloInterno(w http.ResponseWriter, r *http.Request, op string) bool {
	claims := autorizacion.ClaimsDe(r.Context())
	if claims == nil {
		escribirError(w, platformerrors.NewNoAutorizado("bff: %s: sin claims", op))
		return false
	}
	if claims.Audiencia != auth.AudienciaInterno {
		escribirError(w, platformerrors.NewProhibido("bff: %s: solo para la superficie interna", op))
		return false
	}
	return true
}

// ListarTrabajoBandeja delega en mensajeria.listarTrabajoBandeja. Cola única: el
// bff NO lee id de ruta; la bandeja del sujeto la resuelve mensajeria desde los
// claims (DEC-103). Lee cursor (paginación) y desde_revision (catch-up) del
// query. Devuelve el trabajo completo (sin recorte). Ruta protegida, solo Interna.
func (h *Handlers) ListarTrabajoBandeja(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "listarTrabajoBandeja") {
		return
	}
	params, err := trabajoBandejaParamsDe(r)
	if err != nil {
		escribirError(w, err)
		return
	}
	trabajo, err := h.deps.Mensajeria.ListarTrabajoBandeja(r.Context(), r.Header.Get("Authorization"), params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aTrabajoBandeja(trabajo))
}

// ObtenerConversacion delega en mensajeria.obtenerConversacion (reutilizado del
// portal cliente), pero devuelve el Conversacion COMPLETO (DEC-006 invertido): la
// audiencia interna ve bandeja, reclamo y version, que la vista de cliente oculta.
// Ruta protegida, solo Interna.
func (h *Handlers) ObtenerConversacion(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "obtenerConversacion") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: obtenerConversacion: id invalido"))
		return
	}
	conv, err := h.deps.Mensajeria.ObtenerConversacion(r.Context(), r.Header.Get("Authorization"), id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aConversacion(conv))
}

// ListarMensajes delega en mensajeria.listarMensajes (reutiliza mensajesParamsDe)
// y devuelve la página COMPLETA (actor_real, rol, alias). Paginación por
// secuencia. Ruta protegida, solo Interna.
func (h *Handlers) ListarMensajes(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "listarMensajes") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: listarMensajes: id invalido"))
		return
	}
	params, err := mensajesParamsDe(r)
	if err != nil {
		escribirError(w, err)
		return
	}
	pagina, err := h.deps.Mensajeria.ListarMensajes(r.Context(), r.Header.Get("Authorization"), id, params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, aPaginaMensajes(pagina))
}

// EnviarMensaje delega en mensajeria.enviarMensaje (idempotente por
// client_message_id). A diferencia del envío de cliente, propaga
// version_reclamo_esperada (obligatoria para la audiencia Interna: exige reclamo
// activo). NO incluye motivo_override (no está en la entrada interna del bff).
// Devuelve el Mensaje COMPLETO. Ruta protegida, solo Interna.
func (h *Handlers) EnviarMensaje(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "enviarMensaje") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: enviarMensaje: id invalido"))
		return
	}
	var cuerpo bffclient.EnviarMensajeInternaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	var version *msgclient.VersionReclamo
	if cuerpo.VersionReclamoEsperada != nil {
		v := msgclient.VersionReclamo(*cuerpo.VersionReclamoEsperada)
		version = &v
	}
	msg, err := h.deps.Mensajeria.EnviarMensaje(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.EnviarMensajeEntrada{
			ClientMessageId:        cuerpo.ClientMessageId,
			Cuerpo:                 cuerpo.Cuerpo,
			AdjuntosIds:            cuerpo.AdjuntosIds,
			VersionReclamoEsperada: version,
		})
	if err != nil {
		escribirError(w, err)
		return
	}
	// shortcut: 201 también en el reintento idempotente (mensajeria distingue 200);
	// actualizar si el frontend llega a ramificar sobre 200 vs 201. El cuerpo es
	// el mismo Mensaje en ambos casos, así que el cliente lo trata igual.
	escribirJSON(w, http.StatusCreated, aMensaje(msg))
}

// ReclamarConversacion delega en mensajeria.reclamarConversacion. El sujeto del
// token toma la conversación (concurrencia optimista por version_esperada).
// Devuelve el reclamo abierto (201). Ruta protegida, solo Interna.
func (h *Handlers) ReclamarConversacion(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "reclamarConversacion") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: reclamarConversacion: id invalido"))
		return
	}
	var cuerpo bffclient.VersionEsperadaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	rec, err := h.deps.Mensajeria.ReclamarConversacion(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.VersionEsperadaEntrada{VersionEsperada: cuerpo.VersionEsperada})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, aReclamo(rec))
}

// LiberarReclamo delega en mensajeria.liberarReclamo. La version_esperada va como
// query (obligatoria: falta o mal formada es 400). Sin cuerpo de respuesta: 204.
// Ruta protegida, solo Interna.
func (h *Handlers) LiberarReclamo(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "liberarReclamo") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: liberarReclamo: id de conversacion invalido"))
		return
	}
	rid, err := uuidDe(r.PathValue("rid"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: liberarReclamo: id de reclamo invalido"))
		return
	}
	version, err := versionEsperadaObligatoriaDe(r)
	if err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.LiberarReclamo(r.Context(), r.Header.Get("Authorization"), id, rid,
		msgclient.LiberarReclamoParams{VersionEsperada: version}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TransferirConversacion delega en mensajeria.transferirConversacion. Pasa la
// responsabilidad a otro miembro del pool. Devuelve el reclamo del destino (201).
// Ruta protegida, solo Interna.
func (h *Handlers) TransferirConversacion(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "transferirConversacion") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: transferirConversacion: id invalido"))
		return
	}
	var cuerpo bffclient.TransferenciaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	rec, err := h.deps.Mensajeria.TransferirConversacion(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.TransferenciaEntrada{
			ResponsableDestinoId: cuerpo.ResponsableDestinoId,
			VersionEsperada:      cuerpo.VersionEsperada,
			Motivo:               cuerpo.Motivo,
		})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, aReclamo(rec))
}

// MarcarAtendida delega en mensajeria.marcarAtendida. El responsable marca la
// conversación como atendida (concurrencia optimista por version_esperada). Sin
// cuerpo de respuesta: 204. Ruta protegida, solo Interna.
func (h *Handlers) MarcarAtendida(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "marcarAtendida") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: marcarAtendida: id invalido"))
		return
	}
	var cuerpo bffclient.VersionEsperadaEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.MarcarAtendida(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.VersionEsperadaEntrada{VersionEsperada: cuerpo.VersionEsperada}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RegistrarReciboEntregado delega en mensajeria.registrarReciboEntregado. Avanza
// el cursor de entrega del llamante hasta_secuencia. Sin cuerpo: 204. Ruta
// protegida, solo Interna.
func (h *Handlers) RegistrarReciboEntregado(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "registrarReciboEntregado") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: registrarReciboEntregado: id invalido"))
		return
	}
	var cuerpo bffclient.ReciboEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.RegistrarReciboEntregado(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.ReciboEntrada{HastaSecuencia: cuerpo.HastaSecuencia}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// RegistrarReciboLeido delega en mensajeria.registrarReciboLeido. Avanza el
// cursor de lectura del llamante hasta_secuencia. Sin cuerpo: 204. Ruta
// protegida, solo Interna.
func (h *Handlers) RegistrarReciboLeido(w http.ResponseWriter, r *http.Request) {
	if !h.soloInterno(w, r, "registrarReciboLeido") {
		return
	}
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: registrarReciboLeido: id invalido"))
		return
	}
	var cuerpo bffclient.ReciboEntrada
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.RegistrarReciboLeido(r.Context(), r.Header.Get("Authorization"), id,
		msgclient.ReciboEntrada{HastaSecuencia: cuerpo.HastaSecuencia}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// trabajoBandejaParamsDe lee cursor (paginación) y desde_revision (catch-up) del
// query. Ausentes = bootstrap (mensajeria devuelve la cola completa). desde_revision
// mal formado = error de validación.
func trabajoBandejaParamsDe(r *http.Request) (msgclient.ListarTrabajoMiBandejaParams, error) {
	var p msgclient.ListarTrabajoMiBandejaParams
	q := r.URL.Query()
	if s := q.Get("cursor"); s != "" {
		c := msgclient.CursorPagina(s)
		p.Cursor = &c
	}
	if s := q.Get("desde_revision"); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return p, platformerrors.NewValidacion("bff: listarTrabajoBandeja: desde_revision invalido: %v", err)
		}
		p.DesdeRevision = &v
	}
	return p, nil
}

// versionEsperadaObligatoriaDe lee version_esperada del query como entero
// obligatorio (concurrencia optimista del reclamo al liberar). Ausente o mal
// formado = error de validación (a diferencia de versionEsperadaDe del panel de
// emergencia, donde ausente = 0).
func versionEsperadaObligatoriaDe(r *http.Request) (msgclient.VersionReclamo, error) {
	s := r.URL.Query().Get("version_esperada")
	if s == "" {
		return 0, platformerrors.NewValidacion("bff: liberarReclamo: version_esperada es obligatoria")
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, platformerrors.NewValidacion("bff: liberarReclamo: version_esperada invalida: %v", err)
	}
	return v, nil
}

// --- Mappers de la vista interna completa (msgclient -> bffclient) ---------
// Los dos lados tienen forma idéntica pero son paquetes generados distintos, así
// que no se pueden convertir directo: se copia campo a campo. A diferencia de la
// vista de cliente, NO se omite ningún campo (la audiencia interna los ve todos,
// DEC-006 invertido): omitir uno sería un bug silencioso.

// aConversacion copia el Conversacion de mensajeria al de bff, campo a campo.
// Incluye lo que la vista de cliente oculta: bandeja_id, reclamo_activo (con
// aReclamo, nil-safe) y version_reclamo.
func aConversacion(c *msgclient.Conversacion) bffclient.Conversacion {
	if c == nil {
		return bffclient.Conversacion{}
	}
	return bffclient.Conversacion{
		Id:              c.Id,
		ViajeId:         c.ViajeId,
		ClienteId:       c.ClienteId,
		Estado:          bffclient.EstadoConversacion(c.Estado),
		AbiertaEn:       c.AbiertaEn,
		AtendidaEn:      c.AtendidaEn,
		EscrituraHasta:  c.EscrituraHasta,
		BandejaId:       c.BandejaId,
		ReclamoActivo:   aReclamo(c.ReclamoActivo),
		UltimaSecuencia: c.UltimaSecuencia,
		VersionReclamo:  c.VersionReclamo,
		Tipo:            c.Tipo,
		SinRespuesta:    c.SinRespuesta,
	}
}

// aReclamo copia el Reclamo de mensajeria al de bff. Nil-safe: devuelve nil si
// entra nil, porque Conversacion.ReclamoActivo es opcional (null en el pool).
func aReclamo(r *msgclient.Reclamo) *bffclient.Reclamo {
	if r == nil {
		return nil
	}
	return &bffclient.Reclamo{
		Id:             r.Id,
		ConversacionId: r.ConversacionId,
		ResponsableId:  r.ResponsableId,
		Version:        r.Version,
		AbiertoEn:      r.AbiertoEn,
		CerradoEn:      r.CerradoEn,
	}
}

// aTrabajoBandeja copia el TrabajoBandeja de mensajeria al de bff: la revisión,
// el cursor de paginación y cada conversación completa (aConversacion). Items
// nunca nil (lista vacía estable).
func aTrabajoBandeja(t *msgclient.TrabajoBandeja) bffclient.TrabajoBandeja {
	out := bffclient.TrabajoBandeja{Items: []bffclient.Conversacion{}}
	if t == nil {
		return out
	}
	out.Revision = t.Revision
	out.CursorSiguiente = t.CursorSiguiente
	for _, c := range t.Items {
		cc := c
		out.Items = append(out.Items, aConversacion(&cc))
	}
	return out
}

// aMensaje copia el Mensaje de mensajeria al de bff, campo a campo. Incluye lo
// que la vista de cliente oculta: actor_real y rol_al_enviar.
func aMensaje(m *msgclient.Mensaje) bffclient.Mensaje {
	if m == nil {
		return bffclient.Mensaje{}
	}
	out := bffclient.Mensaje{
		Id:              m.Id,
		ConversacionId:  m.ConversacionId,
		ClientMessageId: m.ClientMessageId,
		Secuencia:       m.Secuencia,
		Cuerpo:          m.Cuerpo,
		CreadoEn:        m.CreadoEn,
		ActorReal:       m.ActorReal,
		AdjuntosIds:     m.AdjuntosIds,
		AliasMostrado:   m.AliasMostrado,
		AudienciaAutor:  bffclient.Audiencia(m.AudienciaAutor),
	}
	if m.RolAlEnviar != nil {
		rol := bffclient.Rol(*m.RolAlEnviar)
		out.RolAlEnviar = &rol
	}
	return out
}

// aPaginaMensajes copia la PaginaMensajes de mensajeria a la de bff, conservando
// hay_mas y cada mensaje completo (aMensaje). Items nunca nil.
func aPaginaMensajes(p *msgclient.PaginaMensajes) bffclient.PaginaMensajes {
	out := bffclient.PaginaMensajes{Items: []bffclient.Mensaje{}}
	if p == nil {
		return out
	}
	out.HayMas = p.HayMas
	for _, m := range p.Items {
		mm := m
		out.Items = append(out.Items, aMensaje(&mm))
	}
	return out
}

// --- Atención interna del caso (panel de Reacción, E7/tracer.17) -----------
// El panel interno (Reacción, supervisor, coordinador) lista y atiende el caso.
// bff propaga el Bearer y reenvía a mensajeria, que autoriza por los claims
// (PuedeAtenderEmergencia, ADR 21 §6) y proyecta la vista interna completa. A
// diferencia del portal cliente, estos handlers NO traducen la respuesta: la
// vista interna es la del contrato de mensajeria sin recortar. El contrato de
// bff solo define la vista cliente; estas rutas reenvían tipos de mensajeria.

// versionEsperadaDe lee el query param version_esperada (concurrencia optimista
// del reclamo). Ausente o vacío = 0 ("nunca reclamado"); mal formado = error.
func versionEsperadaDe(r *http.Request) (msgclient.VersionReclamo, error) {
	s := r.URL.Query().Get("version_esperada")
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, platformerrors.NewValidacion("bff: version_esperada invalida: %v", err)
	}
	return v, nil
}

// ReclamarEmergenciaPanel delega en mensajeria.reclamarEmergencia. El operador
// del token toma el caso; devuelve el reclamo (201). Ruta protegida.
func (h *Handlers) ReclamarEmergenciaPanel(w http.ResponseWriter, r *http.Request) {
	id, eid, err := viajeYEmergenciaDe(r, "reclamar")
	if err != nil {
		escribirError(w, err)
		return
	}
	var cuerpo msgclient.ReclamarEmergenciaJSONRequestBody
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	reclamo, err := h.deps.Mensajeria.ReclamarEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid, cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, reclamo)
}

// LiberarReclamoEmergenciaPanel delega en mensajeria.liberarReclamoEmergencia.
// La version_esperada va como query. Sin cuerpo de respuesta: 204. Ruta protegida.
func (h *Handlers) LiberarReclamoEmergenciaPanel(w http.ResponseWriter, r *http.Request) {
	id, eid, err := viajeYEmergenciaDe(r, "liberar")
	if err != nil {
		escribirError(w, err)
		return
	}
	rid, err := uuidDe(r.PathValue("rid"))
	if err != nil {
		escribirError(w, platformerrors.NewValidacion("bff: liberar: id de reclamo invalido"))
		return
	}
	version, err := versionEsperadaDe(r)
	if err != nil {
		escribirError(w, err)
		return
	}
	if err := h.deps.Mensajeria.LiberarReclamoEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid, rid,
		msgclient.LiberarReclamoEmergenciaParams{VersionEsperada: version}); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TransferirEmergenciaPanel delega en mensajeria.transferirEmergencia. Devuelve
// el reclamo resultante (201). Ruta protegida.
func (h *Handlers) TransferirEmergenciaPanel(w http.ResponseWriter, r *http.Request) {
	id, eid, err := viajeYEmergenciaDe(r, "transferir")
	if err != nil {
		escribirError(w, err)
		return
	}
	var cuerpo msgclient.TransferirEmergenciaJSONRequestBody
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	reclamo, err := h.deps.Mensajeria.TransferirEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid, cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, reclamo)
}

// ResolverEmergenciaPanel delega en mensajeria.resolverEmergencia (nota
// obligatoria). Devuelve el caso actualizado (200). Ruta protegida.
func (h *Handlers) ResolverEmergenciaPanel(w http.ResponseWriter, r *http.Request) {
	id, eid, err := viajeYEmergenciaDe(r, "resolver")
	if err != nil {
		escribirError(w, err)
		return
	}
	var cuerpo msgclient.ResolverEmergenciaJSONRequestBody
	if err := decodificar(r, &cuerpo); err != nil {
		escribirError(w, err)
		return
	}
	caso, err := h.deps.Mensajeria.ResolverEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid, cuerpo)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, caso)
}

// CerrarEmergenciaPanel delega en mensajeria.cerrarEmergencia (sin cuerpo).
// Devuelve el caso cerrado (200). Ruta protegida.
func (h *Handlers) CerrarEmergenciaPanel(w http.ResponseWriter, r *http.Request) {
	id, eid, err := viajeYEmergenciaDe(r, "cerrar")
	if err != nil {
		escribirError(w, err)
		return
	}
	caso, err := h.deps.Mensajeria.CerrarEmergencia(r.Context(), r.Header.Get("Authorization"), id, eid)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, caso)
}

// viajeYEmergenciaDe parsea los path values {id} (viaje) y {eid} (emergencia)
// comunes a las acciones del panel. op nombra la acción para el mensaje de error.
func viajeYEmergenciaDe(r *http.Request, op string) (msgclient.Id, msgclient.Id, error) {
	id, err := uuidDe(r.PathValue("id"))
	if err != nil {
		return msgclient.Id{}, msgclient.Id{}, platformerrors.NewValidacion("bff: %s: id de viaje invalido", op)
	}
	eid, err := uuidDe(r.PathValue("eid"))
	if err != nil {
		return msgclient.Id{}, msgclient.Id{}, platformerrors.NewValidacion("bff: %s: id de emergencia invalido", op)
	}
	return id, eid, nil
}

// aEmergenciaCliente traduce la vista interna del caso (CasoEmergencia) a la
// vista cliente (EmergenciaCliente): solo id, estado y fecha. Descarta origen,
// actor y reclamo (solo-Interno, ADR 21 §6).
func aEmergenciaCliente(c *msgclient.CasoEmergencia) bffclient.EmergenciaCliente {
	if c == nil {
		return bffclient.EmergenciaCliente{}
	}
	return bffclient.EmergenciaCliente{
		Id:         c.Id,
		Estado:     bffclient.EmergenciaClienteEstado(c.Estado),
		ActivadaEn: c.ActivadaEn,
	}
}

// aEmergenciasCliente arma la vista mínima de la lista: el indicador agregado
// (true si hay al menos un caso en abierta o en_atencion, ADR 21 §6) y los casos
// traducidos. mensajeria ya excluye las cerradas para el cliente.
func aEmergenciasCliente(p *msgclient.PaginaEmergencias) bffclient.EmergenciasCliente {
	out := bffclient.EmergenciasCliente{Casos: []bffclient.EmergenciaCliente{}}
	if p == nil {
		return out
	}
	for _, c := range p.Items {
		cc := c
		out.Casos = append(out.Casos, aEmergenciaCliente(&cc))
		if c.Estado == msgclient.EstadoEmergenciaAbierta || c.Estado == msgclient.EstadoEmergenciaEnAtencion {
			out.EmergenciaActiva = true
		}
	}
	return out
}

// aTiposServicioCliente recorta la PaginaValoresCatalogo de catalogos a la vista
// de cliente, filtrando a los valores activo (un inactivo no es seleccionable) y
// dejando solo codigo y etiqueta. Items nunca nil (lista vacía estable). El
// cursor se conserva, pero como se descartan los inactivos una página puede
// quedar más corta que la de catalogos; el cliente pide la siguiente con el
// cursor igual.
func aTiposServicioCliente(p *catclient.PaginaValoresCatalogo) bffclient.PaginaTiposServicio {
	out := bffclient.PaginaTiposServicio{Items: []bffclient.TipoServicioCliente{}}
	if p == nil {
		return out
	}
	out.CursorSiguiente = p.CursorSiguiente
	for _, v := range p.Items {
		if v.Estado != catclient.ValorCatalogoEstadoActivo {
			continue
		}
		out.Items = append(out.Items, bffclient.TipoServicioCliente{
			Codigo:   v.Codigo,
			Etiqueta: v.Etiqueta,
		})
	}
	return out
}

// aClientesBff traduce la PaginaClientes de catalogos a la de bff. Ambas
// comparten forma (espejo), pero son tipos de paquetes generados distintos; la
// traduccion es explicita para no acoplarlos. Items nunca nil (lista vacía como
// forma estable).
func aClientesBff(p *catclient.PaginaClientes) bffclient.PaginaClientes {
	out := bffclient.PaginaClientes{Items: []bffclient.Cliente{}}
	if p == nil {
		return out
	}
	out.CursorSiguiente = p.CursorSiguiente
	for _, c := range p.Items {
		out.Items = append(out.Items, bffclient.Cliente{
			Id:                c.Id,
			Nombre:            c.Nombre,
			Estado:            bffclient.ClienteEstado(c.Estado),
			ContratoVigenteId: c.ContratoVigenteId,
		})
	}
	return out
}

// aSesionBff traduce la SesionEmitida de identidad a la Sesion de bff. Ambas
// comparten forma, pero son tipos de paquetes generados distintos; la traduccion
// es explicita para no acoplarlos.
func aSesionBff(s *idclient.SesionEmitida) bffclient.Sesion {
	if s == nil {
		return bffclient.Sesion{}
	}
	return bffclient.Sesion{
		SesionId:     s.SesionId,
		AccessToken:  s.AccessToken,
		ExpiraEn:     s.ExpiraEn,
		RefreshToken: s.RefreshToken,
	}
}

// aCrearViajeOperacion traduce la entrada de bff a la de operacion. bff reenvia
// origen, destinos y datos opcionales; NO fija asignacion (bff.md (f)).
func aCrearViajeOperacion(e bffclient.CrearViajeEntrada) opclient.CrearViajeEntrada {
	destinos := make([]opclient.Destino, 0, len(e.Destinos))
	for _, d := range e.Destinos {
		destinos = append(destinos, opclient.Destino{
			Nombre:      d.Nombre,
			NumeroEnvio: d.NumeroEnvio,
		})
	}
	return opclient.CrearViajeEntrada{
		ClienteId:         e.ClienteId,
		Origen:            e.Origen,
		Destinos:          destinos,
		FechaHoraServicio: e.FechaHoraServicio,
		TipoServicio:      e.TipoServicio,
	}
}

// aTransicionOperacion traduce la TransicionEntrada de bff a la de operacion.
// Difieren solo en el tipo de `a_estado`: string libre en bff (el bff no replica
// el enum, DEC-104), EstadoViaje tipado en operacion. La validación de la arista
// y del motivo vive en operacion, no aquí. `motivo_cierre` (DEC-113) se propaga:
// operacion lo exige al cerrar e ignora en otras aristas; sin él, el cierre que
// pasa por el bff llegaría a operacion sin motivo y sería 400.
func aTransicionOperacion(e bffclient.TransicionEntrada) opclient.TransicionEntrada {
	t := opclient.TransicionEntrada{
		AEstado: opclient.EstadoViaje(e.AEstado),
		Causa:   e.Causa,
	}
	if e.MotivoCierre != nil {
		m := opclient.MotivoCierre(*e.MotivoCierre)
		t.MotivoCierre = &m
	}
	return t
}

// aViajeDetalle traduce el ViajeDetalle de operacion a la vista interna de bff.
// A diferencia de la vista de cliente (tracking.Componer -> ViajeSeguimiento, que
// oculta estado y condiciones por DEC-006), la superficie interna expone el
// estado canónico y las condiciones ortogonales tal cual (bff.yaml:
// transicionarViaje -> ViajeDetalle). Copia campo a campo; el bff no deriva nada
// aquí (el `stale` del ETA es solo de la vista de cliente). IncidenciasActivas es
// consumo interno de la composición de cliente, no entra en esta vista.
func aViajeDetalle(d opclient.ViajeDetalle) bffclient.ViajeDetalle {
	v := d.Viaje
	destinos := make([]struct {
		Arribo      *bool   `json:"arribo,omitempty"`
		Nombre      string  `json:"nombre"`
		NumeroEnvio *string `json:"numero_envio,omitempty"`
	}, len(v.Destinos))
	for i, dest := range v.Destinos {
		destinos[i].Arribo = dest.Arribo
		destinos[i].Nombre = dest.Nombre
		destinos[i].NumeroEnvio = dest.NumeroEnvio
	}

	condiciones := make([]bffclient.CondicionAbierta, len(d.CondicionesActivas))
	for i, c := range d.CondicionesActivas {
		condiciones[i] = bffclient.CondicionAbierta{
			AbiertaEn: c.AbiertaEn,
			Tipo:      bffclient.CondicionAbiertaTipo(c.Tipo),
		}
	}

	return bffclient.ViajeDetalle{
		Viaje: bffclient.ViajeInterno{
			Id:                v.Id,
			Origen:            v.Origen,
			Estado:            string(v.Estado),
			ClienteId:         v.ClienteId,
			CreadoEn:          v.CreadoEn,
			EtaEstimado:       v.EtaEstimado,
			FechaHoraServicio: v.FechaHoraServicio,
			TipoServicio:      v.TipoServicio,
			Destinos:          destinos,
		},
		CondicionesActivas: condiciones,
	}
}

// uuidDe parsea un UUID de dominio (Id del contrato = openapi_types.UUID, que a
// su vez es un alias de uuid.UUID de google/uuid).
func uuidDe(s string) (openapitypes.UUID, error) {
	return uuid.Parse(s)
}

// decodificar lee el cuerpo JSON de la peticion en v, traduciendo un cuerpo
// invalido a un error de validacion de la plataforma.
func decodificar(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return platformerrors.NewValidacion("bff: cuerpo de la peticion invalido: %v", err)
	}
	return nil
}

// escribirJSON serializa v como respuesta JSON con el status dado.
func escribirJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// escribirError traduce un error de la taxonomia de la plataforma al Error de
// bff.yaml y al status HTTP correspondiente. Reusa el mapeo de la plataforma
// (Category.HTTPStatus y CodigoDe) en vez de duplicarlo. Un aguas-abajo caido es
// degradado o roto, nunca no encontrado (bff.md (d)).
//
// El 403 (Prohibido) y el codigo especifico de un conflicto ya viven en la
// taxonomia de la plataforma (Ola C): CodigoDe emite el codigo del error si lo
// trae, si no el generico de la categoria. No hay caso especial que reconocer
// antes del mapeo general.
//
// El cuerpo lleva solo el mensaje público del PlatformError, nunca la causa
// envuelta (Err.Error() la concatena): esa causa puede traer texto de Postgres
// o el cuerpo de un aguas-abajo. Mismo criterio que boundary.WriteError de
// mensajeria.
func escribirError(w http.ResponseWriter, err error) {
	cat := platformerrors.AsCategory(err)
	escribirJSON(w, cat.HTTPStatus(), bffclient.Error{
		Codigo:  platformerrors.CodigoDe(err),
		Mensaje: mensajePublico(err),
	})
}

// mensajePublico es el Message del PlatformError más externo; un error fuera de
// la taxonomía no tiene mensaje público.
func mensajePublico(err error) string {
	var pe *platformerrors.PlatformError
	if errors.As(err, &pe) {
		return pe.Message
	}
	return "error interno"
}
