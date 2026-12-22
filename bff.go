// Package bff es la capa de borde de AI27: la unica superficie HTTP de comandos
// y consultas que el front-end consume. Agrega, autoriza y adapta; NO guarda
// nada (bff.md (a), (e)). No es dueno de ningun dato: sin esquema, sin tabla,
// sin migracion, sin rol de BD.
//
// Capa de borde. Vive en el deployable `core` (ADR 17; 00, tabla de topologia).
// En produccion `core` lo compone y le inyecta adaptadores EN PROCESO para
// operacion, catalogos, identidad y reportes; mensajeria va siempre por HTTP.
// `cmd/api` de este repo arranca standalone, siempre con adaptadores HTTP
// (regla 3 de 00, I5); produccion no lo usa. Replicas, drenado y cadencia de
// liberacion son del proceso `core`, no de este modulo (bff.md (k), ADR 17).
//
// Aristas salientes: operacion, catalogos, identidad, reportes, mensajeria (00,
// tabla de servicios). Ningun servicio llama a bff: sin aristas entrantes, por
// eso NO expone Consultas() (00: solo existe si el modulo es destino de una
// arista).
//
// Scaffolding inicial: solo la fase (a) de bff.yaml (sesion y viajes) y la
// composicion pura de hitos (E2-T2/E2-T3, ADR 27). Los puertos de catalogos,
// reportes y mensajeria (fase b) se agregan cuando su superficie exista en la
// version fijada. Varias piezas estan bloqueadas por brechas de contrato (ver
// README): no se montan hasta que el contrato las exponga.
package bff

import (
	"fmt"
	"net/http"
	"time"

	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	"github.com/AI27-Tech/pf-pkg-platform-go/bus"
	"github.com/AI27-Tech/pf-pkg-platform-go/worker"
	"github.com/AI27-Tech/pf-svc-bff/internal/agregacion"
	"github.com/AI27-Tech/pf-svc-bff/internal/autorizacion"
)

// Pools agrupa los pools por rol que un modulo de servicio recibiria de la raiz
// (00 regla 4). bff NO es dueno de ningun dato: no abre ni recibe conexion a
// Postgres. Se conserva como struct SIN campos solo para preservar la firma
// comun de `New(Pools, Deps)` de 00; permanece vacio a proposito (bff.md (e)).
type Pools struct{}

// Deps agrupa los puertos de salida y las dependencias de plataforma que la raiz
// resuelve por el consumidor (00 regla 2; §A.5 R2). En fase (a) solo se cablean
// identidad y operacion; catalogos, reportes y mensajeria se agregan en fase (b).
type Deps struct {
	// Identidad es la arista a identidad: emitir, refrescar y revocar sesion, mas
	// el snapshot de revocadas y la consulta de sesion para el fallback de ADR 26.
	// bff NUNCA verifica tokens contra identidad (eso es local, con auth.Verifier).
	Identidad IdentidadPort
	// Operacion es la arista a operacion: crear viaje, listar por alcance, obtener
	// detalle, transicionar (cliente E9-T7, interna E8-T14) y el flujo interno del
	// panel (ETA, asignacion, bitacora, incidencias, estadias).
	Operacion OperacionPort
	// Mensajeria es la arista a mensajeria: el portal cliente de emergencia
	// (E7/tracer.17). Primera arista bff→mensajeria; propaga el token del usuario.
	Mensajeria MensajeriaPort
	// Catalogos es la arista a catalogos: el selector de clientes para crear un
	// viaje por Operación (E8-T11); propaga el token del usuario.
	Catalogos CatalogosPort
	// Reportes es la arista a reportes: el dashboard de monitoreo (E8-T17). Los
	// reportes salen sin recortar, con su marca de frescura (DEC-033).
	Reportes ReportesPort
	// Procesamiento es la arista a procesamiento: las posiciones de la escolta de
	// un viaje (DEC-159). Opcional: si es nil, la ruta responde 503 explícito.
	Procesamiento ProcesamientoPort

	// Verificador verifica JWT localmente contra el JWKS del IdP interno
	// (auth.NewVerifier). Nunca viaja a identidad para verificar (ADR 26).
	Verificador auth.Authenticator
	// Broadcaster es el puerto de difusion del bus (ADR 29 §3). Si no es nil, bff
	// construye internamente su proyeccion de tombstones y arranca el consumidor
	// de sesion.revocada que la alimenta; el middleware consulta esa MISMA
	// proyeccion. La proyeccion es asunto interno de bff (no la construye la raiz):
	// asi el middleware y el worker comparten instancia por construccion, y la
	// raiz no necesita nombrar un tipo de internal/. Nil en desarrollo sin bus:
	// bff sirve con verificacion de firma pero sin consulta de tombstones.
	Broadcaster bus.Broadcaster
}

// Module es la instancia construida del modulo bff.
type Module struct {
	deps       Deps
	handlers   *agregacion.Handlers
	consumidor worker.Worker
	// revocacion es la proyeccion local de tombstones. La construye New cuando
	// hay Broadcaster; el middleware la consulta y el worker la alimenta. Nil si
	// no hay bus. Es *autorizacion.Proyeccion, un tipo de internal/: por eso bff
	// la crea y la retiene aqui, en vez de recibirla de la raiz.
	revocacion *autorizacion.Proyeccion
}

// New recibe los pools (vacios en bff) y los puertos ya resueltos. No lee
// entorno (00 regla 4): la raiz cablea todo. Si la raiz inyecta un Broadcaster,
// bff construye su proyeccion de tombstones y el consumidor de sesion.revocada
// que la alimenta.
func New(_ Pools, d Deps) (*Module, error) {
	h := agregacion.NewHandlers(agregacion.Deps{
		Identidad:  d.Identidad,
		Operacion:  d.Operacion,
		Mensajeria: d.Mensajeria,
		Catalogos:  d.Catalogos,
		Reportes:   d.Reportes,

		Procesamiento: d.Procesamiento,
	})
	m := &Module{deps: d, handlers: h}

	// El consumidor solo se construye si hay bus. Sin el, bff sirve con
	// verificacion de firma pero sin tombstones (desarrollo).
	if d.Broadcaster != nil {
		// bff es dueño de su proyeccion: la crea aqui para que el middleware y el
		// worker compartan la MISMA instancia por construccion.
		proy := autorizacion.NuevaProyeccion()
		m.revocacion = proy

		// La misma SenalCanal la refresca el consumidor (con cada sobre del canal)
		// y la lee la proyeccion (para decidir si el canal esta obsoleto). Al
		// cablear la frescura, la proyeccion entra en la regla de ADR 26 §5:
		// canal obsoleto -> fallback a identidad -> fail-closed. El umbral de 15s
		// es normativo (ADR 26 §5), no configuracion de despliegue.
		senal := autorizacion.NuevaSenalCanal(time.Now)
		autoridad := autorizacion.NuevaAutoridad(d.Identidad)
		proy.ConFrescura(time.Now, senal, autoridad, umbralFrescura)

		cons, err := autorizacion.NuevoConsumidorRevocacion(d.Broadcaster, proy, senal)
		if err != nil {
			return nil, fmt.Errorf("construir consumidor de revocacion: %w", err)
		}
		// Envuelve el consumidor con la reconstrucción por snapshot (ADR 26 §4):
		// precarga las revocadas vigentes de identidad al arrancar y reporta
		// not-ready hasta converger. La suscripción arranca antes de la precarga
		// para no perder revocaciones durante la carga.
		snapshot := autorizacion.NuevoSnapshot(d.Identidad)
		m.consumidor = autorizacion.NuevoReconstructor(cons, snapshot, proy)
	}
	return m, nil
}

// umbralFrescura es la ventana tras la cual el canal de revocacion se considera
// obsoleto y las rutas protegidas caen al fallback durable con identidad
// (ADR 26 §5). Es normativo, no configurable por despliegue.
const umbralFrescura = 15 * time.Second

// Routes monta las rutas HTTP del modulo en el mux dado. Las rutas publicas
// (iniciar sesion) van sin middleware; las protegidas pasan por el verificador
// local y la consulta de tombstones (ADR 26). Una prueba compara las rutas
// montadas contra los operationId del contrato.
//
// El carril interno de emergencia vive bajo /api/v1/panel (E7/tracer.17): la
// misma ruta .../emergencias de /api/v1/viajes ya la ocupa el portal cliente, y
// un ServeMux no admite dos handlers para el mismo patrón, así que el panel usa
// su propio prefijo. No monta /tracking ni /panico (fuera de la version fijada).
func (m *Module) Routes(mux *http.ServeMux) {
	// Rutas publicas: bff no valida credenciales, solo reenvia a identidad.
	mux.HandleFunc("POST /api/v1/sesion", m.handlers.IniciarSesion)
	mux.HandleFunc("POST /api/v1/sesion/refresh", m.handlers.RefrescarSesion)

	// Rutas protegidas: verificacion local + consulta de tombstones antes de
	// aceptar (ADR 26). El middleware de plataforma inyecta las claims en el ctx.
	// La proyeccion (m.revocacion) es un *Proyeccion; si es nil (sin bus), se pasa
	// un RevocationChecker nil de interfaz (no un puntero nil envuelto), para que
	// el middleware omita la consulta de tombstones en vez de hacer panic.
	var rev auth.RevocationChecker
	if m.revocacion != nil {
		rev = m.revocacion
	}
	protegido := autorizacion.Middleware(m.deps.Verificador, rev)
	mux.Handle("DELETE /api/v1/sesion", protegido(http.HandlerFunc(m.handlers.CerrarSesion)))
	mux.Handle("POST /api/v1/viajes", protegido(http.HandlerFunc(m.handlers.CrearViaje)))
	mux.Handle("GET /api/v1/viajes", protegido(http.HandlerFunc(m.handlers.ListarViajes)))
	mux.Handle("GET /api/v1/viajes/{id}", protegido(http.HandlerFunc(m.handlers.SeguirViaje)))
	// Cancelar el viaje desde el portal cliente (E9-T7, DEC-111; DEC-148 #14). El
	// handler exige audiencia Cliente y reenvia a operacion, que es la unica
	// autoridad de transicion (aislamiento por tenant + facultad + motivo).
	mux.Handle("POST /api/v1/viajes/{id}/transiciones-cliente", protegido(http.HandlerFunc(m.handlers.TransicionarViajeCliente)))
	// Registrar una transición de estado validada desde la superficie interna
	// (E8-T14, cierre del servicio). El handler exige audiencia Interna y reenvia
	// a operacion, única autoridad de transición (arista + facultad de cierre +
	// motivo_cierre DEC-113). Devuelve el detalle interno, no la vista de cliente.
	mux.Handle("POST /api/v1/viajes/{id}/transiciones", protegido(http.HandlerFunc(m.handlers.TransicionarViaje)))
	// Selector de clientes para crear un viaje por Operación (E8-T11): reenvío a
	// catalogos, solo clientes activos del alcance del jefe_operativo.
	mux.Handle("GET /api/v1/clientes", protegido(http.HandlerFunc(m.handlers.ListarClientes)))
	// Catálogo de tipos de servicio para el wizard de solicitud del cliente
	// (E9-T4): reenvío a catalogos (tipo fijo tipos_servicio), solo valores
	// activos, vista mínima. Audiencia Cliente.
	mux.Handle("GET /api/v1/catalogos/tipos-servicio", protegido(http.HandlerFunc(m.handlers.ListarTiposServicio)))
	// Descarga del expediente de UN viaje (E6-T3, solo interno). El check de
	// audiencia vive en el handler, antes de componer nada; aqui solo se protege
	// con verificacion local + tombstones como las demas rutas.
	mux.Handle("GET /api/v1/viajes/{id}/descarga", protegido(http.HandlerFunc(m.handlers.DescargarViaje)))
	// Flujo interno del panel (bff como única puerta pública): mismas rutas que
	// las nativas de operacion. Los handlers exigen audiencia Interna; la vista
	// interna del viaje va en /detalle porque GET /api/v1/viajes/{id} es la vista
	// de seguimiento del cliente.
	// Umbral de frescura de la posición GPS (DEC-159 #16.12): lectura interna,
	// escritura solo administrador y coordinador; reenvío a catalogos.
	mux.Handle("GET /api/v1/parametros/frescura-posicion", protegido(http.HandlerFunc(m.handlers.ObtenerUmbralFrescura)))
	mux.Handle("PUT /api/v1/parametros/frescura-posicion", protegido(http.HandlerFunc(m.handlers.FijarUmbralFrescura)))
	// Tiempo de alerta de pérdida de señal (DEC-166 #5): mismas reglas.
	mux.Handle("GET /api/v1/parametros/alerta-sin-senal", protegido(http.HandlerFunc(m.handlers.ObtenerUmbralAlertaSinSenal)))
	mux.Handle("PUT /api/v1/parametros/alerta-sin-senal", protegido(http.HandlerFunc(m.handlers.FijarUmbralAlertaSinSenal)))
	mux.Handle("GET /api/v1/viajes/{id}/detalle", protegido(http.HandlerFunc(m.handlers.ObtenerViajeInterno)))
	mux.Handle("PATCH /api/v1/viajes/{id}/eta", protegido(http.HandlerFunc(m.handlers.FijarEta)))
	mux.Handle("POST /api/v1/viajes/{id}/asignacion", protegido(http.HandlerFunc(m.handlers.AsignarRecursos)))
	mux.Handle("GET /api/v1/viajes/{id}/bitacora", protegido(http.HandlerFunc(m.handlers.ListarBitacora)))
	mux.Handle("POST /api/v1/viajes/{id}/bitacora", protegido(http.HandlerFunc(m.handlers.RegistrarEntradaBitacora)))
	mux.Handle("POST /api/v1/viajes/{id}/incidencias", protegido(http.HandlerFunc(m.handlers.AbrirIncidencia)))
	mux.Handle("PATCH /api/v1/viajes/{id}/incidencias/{iid}", protegido(http.HandlerFunc(m.handlers.ResolverIncidencia)))
	mux.Handle("GET /api/v1/viajes/{id}/estadias", protegido(http.HandlerFunc(m.handlers.ListarEstadias)))
	mux.Handle("POST /api/v1/viajes/{id}/estadias", protegido(http.HandlerFunc(m.handlers.AbrirEstadia)))
	mux.Handle("PATCH /api/v1/viajes/{id}/estadias/{eid}", protegido(http.HandlerFunc(m.handlers.CerrarEstadia)))
	// Flujo interno, grupo 2 (E8-T9/T10/T12/T13): roster, fecha/hora del
	// servicio, histórico de incidencias, ficha técnica y catálogo de GPS. Mismas
	// rutas que las nativas de operacion/catalogos; audiencia Interna.
	mux.Handle("GET /api/v1/unidades", protegido(http.HandlerFunc(m.handlers.ListarUnidades)))
	mux.Handle("PATCH /api/v1/viajes/{id}/fecha-hora", protegido(http.HandlerFunc(m.handlers.CompletarFechaHora)))
	mux.Handle("GET /api/v1/viajes/{id}/incidencias", protegido(http.HandlerFunc(m.handlers.ListarIncidencias)))
	mux.Handle("GET /api/v1/viajes/{id}/ficha", protegido(http.HandlerFunc(m.handlers.ObtenerFicha)))
	mux.Handle("PATCH /api/v1/viajes/{id}/ficha", protegido(http.HandlerFunc(m.handlers.GuardarFicha)))
	mux.Handle("GET /api/v1/gps", protegido(http.HandlerFunc(m.handlers.ListarGps)))
	// Posiciones de la escolta (DEC-159): audiencia Interna, guarda de rol y
	// alcance verificado con operacion antes de llamar a procesamiento.
	mux.Handle("GET /api/v1/viajes/{id}/posiciones", protegido(http.HandlerFunc(m.handlers.ListarPosicionesViaje)))
	// Lectura de flota para el mapa del dashboard (DEC-179): una lectura por
	// petición en lugar de N de posiciones y N de canal.
	mux.Handle("GET /api/v1/flota/estado-vivo", protegido(http.HandlerFunc(m.handlers.ListarEstadoVivoFlota)))
	// /roster del Jefe Operativo y vehículos y custodios de /catalogos (tracer.39,
	// E8-T21, DEC-142). Unidades: audiencia Interna, operacion decide el rol.
	// Vehículos y custodios: el bff aplica la guarda de rol (catalogos no la
	// revisa). La escolta del viaje la lee cualquier rol interno.
	mux.Handle("POST /api/v1/unidades", protegido(http.HandlerFunc(m.handlers.CrearUnidad)))
	mux.Handle("GET /api/v1/unidades/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerUnidad)))
	mux.Handle("PATCH /api/v1/unidades/{id}", protegido(http.HandlerFunc(m.handlers.ModificarUnidad)))
	mux.Handle("GET /api/v1/viajes/{id}/asignacion", protegido(http.HandlerFunc(m.handlers.ObtenerAsignacion)))
	mux.Handle("GET /api/v1/vehiculos", protegido(http.HandlerFunc(m.handlers.ListarVehiculos)))
	mux.Handle("POST /api/v1/vehiculos", protegido(http.HandlerFunc(m.handlers.CrearVehiculo)))
	mux.Handle("GET /api/v1/vehiculos/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerVehiculo)))
	mux.Handle("PATCH /api/v1/vehiculos/{id}", protegido(http.HandlerFunc(m.handlers.ActualizarVehiculo)))
	// Enlace de vehículos de Motive (E2-T12, DEC-163): audiencia Interna y roles
	// administrador, coordinador y jefe_operativo. Las cinco primeras reenvían a
	// catalogos; «sin enlazar» a procesamiento, con sugerencias por económico.
	mux.Handle("GET /api/v1/vehiculos/{id}/enlace-motive", protegido(http.HandlerFunc(m.handlers.ObtenerEnlaceMotiveVehiculo)))
	mux.Handle("POST /api/v1/vehiculos/{id}/enlace-motive", protegido(http.HandlerFunc(m.handlers.CrearEnlaceMotive)))
	mux.Handle("PUT /api/v1/vehiculos/{id}/enlace-motive", protegido(http.HandlerFunc(m.handlers.CambiarEnlaceMotive)))
	mux.Handle("DELETE /api/v1/vehiculos/{id}/enlace-motive", protegido(http.HandlerFunc(m.handlers.QuitarEnlaceMotive)))
	mux.Handle("GET /api/v1/enlaces-motive", protegido(http.HandlerFunc(m.handlers.ListarEnlacesMotive)))
	mux.Handle("GET /api/v1/vehiculos-motive/sin-enlazar", protegido(http.HandlerFunc(m.handlers.ListarVehiculosMotiveSinEnlazar)))
	mux.Handle("GET /api/v1/custodios", protegido(http.HandlerFunc(m.handlers.ListarCustodios)))
	mux.Handle("POST /api/v1/custodios", protegido(http.HandlerFunc(m.handlers.CrearCustodio)))
	mux.Handle("GET /api/v1/custodios/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerCustodio)))
	mux.Handle("PATCH /api/v1/custodios/{id}", protegido(http.HandlerFunc(m.handlers.ActualizarCustodio)))
	// Administración de usuarios, alcance y organizaciones (tracer.40, E8-T19).
	// Escribe solo administrador, salvo fijarClientesSujeto (y el deprecado
	// fijarUnidadesSujeto), que también escribe jefe_operativo (DEC-149 #18). Usuarios y alcance reenvían a identidad, que conserva sus
	// `codigo`; las organizaciones escriben en catalogos y en identidad con el
	// mismo id (DEC-144 #2).
	mux.Handle("GET /api/v1/sujetos", protegido(http.HandlerFunc(m.handlers.ListarSujetos)))
	mux.Handle("POST /api/v1/sujetos", protegido(http.HandlerFunc(m.handlers.AltaSujeto)))
	mux.Handle("GET /api/v1/sujetos/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerSujeto)))
	mux.Handle("PATCH /api/v1/sujetos/{id}", protegido(http.HandlerFunc(m.handlers.EditarSujeto)))
	mux.Handle("DELETE /api/v1/sujetos/{id}", protegido(http.HandlerFunc(m.handlers.DesactivarSujeto)))
	mux.Handle("POST /api/v1/sujetos/{id}/reactivacion", protegido(http.HandlerFunc(m.handlers.ReactivarSujeto)))
	mux.Handle("PUT /api/v1/sujetos/{id}/rol", protegido(http.HandlerFunc(m.handlers.FijarRolSujeto)))
	mux.Handle("POST /api/v1/sujetos/{id}/revocaciones", protegido(http.HandlerFunc(m.handlers.RevocarSesionesSujeto)))
	mux.Handle("GET /api/v1/sesion/alcance", protegido(http.HandlerFunc(m.handlers.ObtenerMiAlcance)))
	mux.Handle("GET /api/v1/sujetos/{id}/alcance", protegido(http.HandlerFunc(m.handlers.ObtenerAlcanceSujeto)))
	mux.Handle("PUT /api/v1/sujetos/{id}/alcance/unidades", protegido(http.HandlerFunc(m.handlers.FijarUnidadesSujeto)))
	mux.Handle("PUT /api/v1/sujetos/{id}/alcance/clientes", protegido(http.HandlerFunc(m.handlers.FijarClientesSujeto)))
	mux.Handle("PUT /api/v1/sujetos/{id}/alcance/subordinados", protegido(http.HandlerFunc(m.handlers.FijarSubordinadosSujeto)))
	mux.Handle("GET /api/v1/organizaciones", protegido(http.HandlerFunc(m.handlers.ListarOrganizaciones)))
	mux.Handle("POST /api/v1/organizaciones", protegido(http.HandlerFunc(m.handlers.CrearOrganizacion)))
	mux.Handle("PATCH /api/v1/organizaciones/{id}", protegido(http.HandlerFunc(m.handlers.ActualizarOrganizacion)))
	mux.Handle("DELETE /api/v1/organizaciones/{id}", protegido(http.HandlerFunc(m.handlers.DesactivarOrganizacion)))
	// Dashboard de monitoreo (E8-T17): reenvío a reportes. Los handlers exigen un
	// rol de monitoreo (monitorista, supervisor, coordinador, administrador); el
	// resto recibe 403. El reporte sale sin recortar, con proyeccion_al y stale.
	mux.Handle("GET /api/v1/reportes/viajes", protegido(http.HandlerFunc(m.handlers.ReporteViajes)))
	mux.Handle("GET /api/v1/reportes/estados", protegido(http.HandlerFunc(m.handlers.ReporteEstados)))
	// Evidencia del viaje (E8-T17): reenvío a operacion, mismos roles de
	// monitoreo. Los bytes no pasan por bff: subida y descarga usan la URL de vida
	// corta del almacenamiento de objetos.
	mux.Handle("GET /api/v1/viajes/{id}/adjuntos", protegido(http.HandlerFunc(m.handlers.ListarAdjuntos)))
	mux.Handle("POST /api/v1/viajes/{id}/adjuntos/intenciones-subida", protegido(http.HandlerFunc(m.handlers.CrearIntencionSubidaAdjunto)))
	mux.Handle("GET /api/v1/viajes/{id}/adjuntos/{aid}/descarga", protegido(http.HandlerFunc(m.handlers.DescargarAdjunto)))
	mux.Handle("GET /api/v1/viajes/{id}/emergencias", protegido(http.HandlerFunc(m.handlers.ListarEmergenciasCliente)))
	mux.Handle("POST /api/v1/viajes/{id}/emergencias", protegido(http.HandlerFunc(m.handlers.ActivarEmergenciaCliente)))
	mux.Handle("POST /api/v1/viajes/{id}/emergencias/{eid}/notas", protegido(http.HandlerFunc(m.handlers.AgregarNotaEmergenciaCliente)))

	// Conversación del viaje para el portal cliente (E9-T8, DEC-029): obtener la
	// conversación, listar la historia por secuencia y enviar. mensajeria autoriza
	// por claims; bff propaga el Bearer, exige audiencia Cliente y recorta la vista.
	mux.Handle("GET /api/v1/viajes/{id}/conversacion", protegido(http.HandlerFunc(m.handlers.ObtenerConversacionViaje)))
	mux.Handle("GET /api/v1/viajes/{id}/conversacion/mensajes", protegido(http.HandlerFunc(m.handlers.ListarMensajesViaje)))
	mux.Handle("POST /api/v1/viajes/{id}/conversacion/mensajes", protegido(http.HandlerFunc(m.handlers.EnviarMensajeViaje)))

	// Solicitudes (V2, ADR 38, DEC-148): espejo de operacion. Cada handler aplica la
	// guarda de audiencia y rol del contrato y reenvia; operacion es la dueña de
	// la maquina de estados.
	mux.Handle("POST /api/v1/solicitudes", protegido(http.HandlerFunc(m.handlers.CrearSolicitud)))
	mux.Handle("GET /api/v1/solicitudes", protegido(http.HandlerFunc(m.handlers.ListarSolicitudes)))
	mux.Handle("GET /api/v1/solicitudes/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerSolicitud)))
	mux.Handle("GET /api/v1/solicitudes/{id}/historico", protegido(http.HandlerFunc(m.handlers.ListarHistoricoSolicitud)))
	mux.Handle("PUT /api/v1/solicitudes/{id}/cotizacion", protegido(http.HandlerFunc(m.handlers.CotizarSolicitud)))
	mux.Handle("PUT /api/v1/solicitudes/{id}/fecha-hora", protegido(http.HandlerFunc(m.handlers.ReprogramarSolicitud)))
	mux.Handle("POST /api/v1/solicitudes/{id}/rechazo-cotizacion", protegido(http.HandlerFunc(m.handlers.RechazarCotizacion)))
	mux.Handle("POST /api/v1/solicitudes/{id}/cancelacion", protegido(http.HandlerFunc(m.handlers.CancelarSolicitud)))
	mux.Handle("PUT /api/v1/solicitudes/{id}/pago", protegido(http.HandlerFunc(m.handlers.ConfirmarPago)))
	mux.Handle("POST /api/v1/solicitudes/{id}/reversa-pago", protegido(http.HandlerFunc(m.handlers.RevertirPago)))
	mux.Handle("POST /api/v1/solicitudes/{id}/aprobacion", protegido(http.HandlerFunc(m.handlers.AprobarSolicitud)))
	mux.Handle("POST /api/v1/solicitudes/{id}/rechazo", protegido(http.HandlerFunc(m.handlers.RechazarSolicitud)))
	// Conversacion de la solicitud: audiencia Cliente, vista recortada.
	mux.Handle("GET /api/v1/solicitudes/{id}/conversacion", protegido(http.HandlerFunc(m.handlers.ObtenerConversacionSolicitud)))
	mux.Handle("GET /api/v1/solicitudes/{id}/conversacion/mensajes", protegido(http.HandlerFunc(m.handlers.ListarMensajesSolicitud)))
	mux.Handle("POST /api/v1/solicitudes/{id}/conversacion/mensajes", protegido(http.HandlerFunc(m.handlers.EnviarMensajeSolicitud)))
	// Bandeja de cotizacion: cola unica (sin {id}), solo cotizacion y administrador.
	mux.Handle("GET /api/v1/bandeja/solicitudes", protegido(http.HandlerFunc(m.handlers.ListarTrabajoBandejaSolicitudes)))

	// Bandeja y conversación interna del pool (E8-T15, DEC-006 invertido): la
	// cola única de trabajo y las acciones del pool de Ejecutivos sobre una
	// conversación por su id (reclamo, transferencia, atención, recibos). Los
	// handlers exigen audiencia Interna; mensajeria autoriza por membresía en el
	// pool. A diferencia de la vista de cliente, la respuesta NO se recorta. OJO:
	// la bandeja es cola única (sin {id}); el bff resuelve la bandeja del sujeto
	// desde los claims (DEC-103).
	mux.Handle("GET /api/v1/bandeja/trabajo", protegido(http.HandlerFunc(m.handlers.ListarTrabajoBandeja)))
	mux.Handle("GET /api/v1/conversaciones/{id}", protegido(http.HandlerFunc(m.handlers.ObtenerConversacion)))
	mux.Handle("GET /api/v1/conversaciones/{id}/mensajes", protegido(http.HandlerFunc(m.handlers.ListarMensajes)))
	mux.Handle("POST /api/v1/conversaciones/{id}/mensajes", protegido(http.HandlerFunc(m.handlers.EnviarMensaje)))
	mux.Handle("POST /api/v1/conversaciones/{id}/reclamos", protegido(http.HandlerFunc(m.handlers.ReclamarConversacion)))
	mux.Handle("DELETE /api/v1/conversaciones/{id}/reclamos/{rid}", protegido(http.HandlerFunc(m.handlers.LiberarReclamo)))
	mux.Handle("POST /api/v1/conversaciones/{id}/transferencias", protegido(http.HandlerFunc(m.handlers.TransferirConversacion)))
	mux.Handle("POST /api/v1/conversaciones/{id}/atendida", protegido(http.HandlerFunc(m.handlers.MarcarAtendida)))
	mux.Handle("POST /api/v1/conversaciones/{id}/recibos/entregado", protegido(http.HandlerFunc(m.handlers.RegistrarReciboEntregado)))
	mux.Handle("POST /api/v1/conversaciones/{id}/recibos/leido", protegido(http.HandlerFunc(m.handlers.RegistrarReciboLeido)))

	// Carril interno de emergencia por viaje. El GET, el POST y las notas son
	// las rutas contratadas del monitoreo (tracer.37, DEC-135): fila mínima, 409
	// sobre viaje terminal, mensajeria revisa el rol. Las cinco acciones por
	// viaje (E7/tracer.17) no están en el contrato y se conservan tal cual; el
	// panel de Reacción usa las de por id.
	mux.Handle("GET /api/v1/panel/viajes/{id}/emergencias", protegido(http.HandlerFunc(m.handlers.ListarEmergenciasViaje)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias", protegido(http.HandlerFunc(m.handlers.ActivarEmergenciaInterno)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias/{eid}/notas", protegido(http.HandlerFunc(m.handlers.AgregarNotaEmergenciaInterno)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias/{eid}/reclamos", protegido(http.HandlerFunc(m.handlers.ReclamarEmergenciaPanel)))
	mux.Handle("DELETE /api/v1/panel/viajes/{id}/emergencias/{eid}/reclamos/{rid}", protegido(http.HandlerFunc(m.handlers.LiberarReclamoEmergenciaPanel)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias/{eid}/transferencias", protegido(http.HandlerFunc(m.handlers.TransferirEmergenciaPanel)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias/{eid}/resolucion", protegido(http.HandlerFunc(m.handlers.ResolverEmergenciaPanel)))
	mux.Handle("POST /api/v1/panel/viajes/{id}/emergencias/{eid}/cierre", protegido(http.HandlerFunc(m.handlers.CerrarEmergenciaPanel)))

	// Bandeja de Reacción y caso por su id (tracer.34, DEC-121): sin {id} de
	// viaje. mensajeria autoriza por rol; obtenerEmergencia compone el detalle con
	// el viaje y su escolta (DEC-121 #2).
	mux.Handle("GET /api/v1/panel/emergencias", protegido(http.HandlerFunc(m.handlers.ListarBandejaEmergencias)))
	mux.Handle("GET /api/v1/panel/emergencias/{eid}", protegido(http.HandlerFunc(m.handlers.ObtenerEmergencia)))
	mux.Handle("GET /api/v1/panel/emergencias/{eid}/notas", protegido(http.HandlerFunc(m.handlers.ListarNotasEmergenciaPorId)))
	mux.Handle("POST /api/v1/panel/emergencias/{eid}/reclamos", protegido(http.HandlerFunc(m.handlers.ReclamarEmergenciaPorId)))
	mux.Handle("DELETE /api/v1/panel/emergencias/{eid}/reclamos/{rid}", protegido(http.HandlerFunc(m.handlers.LiberarReclamoEmergenciaPorId)))
	mux.Handle("POST /api/v1/panel/emergencias/{eid}/transferencias", protegido(http.HandlerFunc(m.handlers.TransferirEmergenciaPorId)))
	mux.Handle("POST /api/v1/panel/emergencias/{eid}/resolucion", protegido(http.HandlerFunc(m.handlers.ResolverEmergenciaPorId)))
	mux.Handle("POST /api/v1/panel/emergencias/{eid}/cierre", protegido(http.HandlerFunc(m.handlers.CerrarEmergenciaPorId)))
}

// Workers devuelve los workers embebidos del modulo (ADR 29 §6). bff tiene uno:
// el consumidor de sesion.revocada, con su proyeccion local de tombstones,
// aunque comparta proceso con otros modulos en core. La raiz no comparte
// consumidor ni proyeccion entre modulos.
//
// Devuelve el consumidor solo si la raiz inyecto el Broadcaster y la proyeccion
// (ver New). Sin bus (desarrollo), la lista va vacia: bff sirve con verificacion
// de firma pero sin tombstones. La reconstruccion por snapshot y la readiness
// del canal (ADR 26) son fases siguientes.
func (m *Module) Workers() []worker.Worker {
	if m.consumidor == nil {
		return nil
	}
	return []worker.Worker{m.consumidor}
}
