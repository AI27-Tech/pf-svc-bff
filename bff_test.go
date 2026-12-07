package bff_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	bff "github.com/AI27-Tech/pf-svc-bff"
)

// rutaContrato es una operacion de la fase (a) de bff.yaml: su metodo, su ruta y
// si es publica (sin verificacion) o protegida.
type rutaContrato struct {
	operationID string
	metodo      string
	ruta        string
	protegida   bool
}

// operacionesFaseA lista las rutas base del portal que New().Routes debe montar
// (05-bff.md). Arrancó como las seis de la fase (a) y crece con cada superficie
// del portal cliente (transición, descarga, conversación). La prueba comprueba
// que cada una resuelve un patrón montado.
var operacionesFaseA = []rutaContrato{
	{"iniciarSesion", http.MethodPost, "/api/v1/sesion", false},
	{"cerrarSesion", http.MethodDelete, "/api/v1/sesion", true},
	{"refrescarSesion", http.MethodPost, "/api/v1/sesion/refresh", false},
	{"crearViaje", http.MethodPost, "/api/v1/viajes", true},
	{"listarViajes", http.MethodGet, "/api/v1/viajes", true},
	{"seguirViaje", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000", true},
	{"transicionarViajeCliente", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/transiciones-cliente", true},
	{"transicionarViaje", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/transiciones", true},
	{"listarClientes", http.MethodGet, "/api/v1/clientes", true},
	{"listarTiposServicio", http.MethodGet, "/api/v1/catalogos/tipos-servicio", true},
	{"descargarViaje", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/descarga", true},
	{"obtenerConversacionViaje", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/conversacion", true},
	{"listarMensajesViaje", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/conversacion/mensajes", true},
	{"enviarMensajeViaje", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/conversacion/mensajes", true},
	// Bandeja y conversación interna del pool (E8-T15). La bandeja es cola única,
	// sin {id}. El resto usa el UUID de ejemplo como las demás rutas con {id}/{rid}.
	{"listarTrabajoBandeja", http.MethodGet, "/api/v1/bandeja/trabajo", true},
	{"obtenerConversacion", http.MethodGet, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000", true},
	{"listarMensajes", http.MethodGet, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/mensajes", true},
	{"enviarMensaje", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/mensajes", true},
	{"reclamarConversacion", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/reclamos", true},
	{"liberarReclamo", http.MethodDelete, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/reclamos/00000000-0000-0000-0000-000000000000", true},
	{"transferirConversacion", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/transferencias", true},
	{"marcarAtendida", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/atendida", true},
	{"registrarReciboEntregado", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/recibos/entregado", true},
	{"registrarReciboLeido", http.MethodPost, "/api/v1/conversaciones/00000000-0000-0000-0000-000000000000/recibos/leido", true},
	// Solicitudes y su conversación (V2, tracer.45).
	{"crearSolicitud", http.MethodPost, "/api/v1/solicitudes", true},
	{"listarSolicitudes", http.MethodGet, "/api/v1/solicitudes", true},
	{"obtenerSolicitud", http.MethodGet, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000", true},
	{"listarHistoricoSolicitud", http.MethodGet, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/historico", true},
	{"cotizarSolicitud", http.MethodPut, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/cotizacion", true},
	{"reprogramarSolicitud", http.MethodPut, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/fecha-hora", true},
	{"rechazarCotizacion", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/rechazo-cotizacion", true},
	{"cancelarSolicitud", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/cancelacion", true},
	{"confirmarPago", http.MethodPut, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/pago", true},
	{"revertirPago", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/reversa-pago", true},
	{"aprobarSolicitud", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/aprobacion", true},
	{"rechazarSolicitud", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/rechazo", true},
	{"obtenerConversacionSolicitud", http.MethodGet, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/conversacion", true},
	{"listarMensajesSolicitud", http.MethodGet, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/conversacion/mensajes", true},
	{"enviarMensajeSolicitud", http.MethodPost, "/api/v1/solicitudes/00000000-0000-0000-0000-000000000000/conversacion/mensajes", true},
	{"listarTrabajoBandejaSolicitudes", http.MethodGet, "/api/v1/bandeja/solicitudes", true},
	// Flujo interno del panel (bff como única puerta pública).
	{"obtenerViajeInterno", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/detalle", true},
	{"fijarEta", http.MethodPatch, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/eta", true},
	{"asignarRecursos", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/asignacion", true},
	{"listarBitacora", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/bitacora", true},
	{"registrarEntradaBitacora", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/bitacora", true},
	{"abrirIncidencia", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/incidencias", true},
	{"resolverIncidencia", http.MethodPatch, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/incidencias/00000000-0000-0000-0000-000000000000", true},
	{"listarEstadias", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/estadias", true},
	{"abrirEstadia", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/estadias", true},
	{"cerrarEstadia", http.MethodPatch, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/estadias/00000000-0000-0000-0000-000000000000", true},
	// Flujo interno, grupo 2 (E8-T9/T10/T12/T13).
	{"listarUnidades", http.MethodGet, "/api/v1/unidades", true},
	{"completarFechaHora", http.MethodPatch, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/fecha-hora", true},
	{"listarIncidencias", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/incidencias", true},
	{"obtenerFicha", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/ficha", true},
	{"guardarFicha", http.MethodPatch, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/ficha", true},
	{"listarGps", http.MethodGet, "/api/v1/gps", true},
	{"listarPosicionesViaje", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/posiciones", true},
	// Umbral de frescura de la posición GPS (tracer.52, DEC-159 #16.12).
	{"obtenerUmbralFrescura", http.MethodGet, "/api/v1/parametros/frescura-posicion", true},
	{"fijarUmbralFrescura", http.MethodPut, "/api/v1/parametros/frescura-posicion", true},
	{"obtenerUmbralAlertaSinSenal", http.MethodGet, "/api/v1/parametros/alerta-sin-senal", true},
	{"fijarUmbralAlertaSinSenal", http.MethodPut, "/api/v1/parametros/alerta-sin-senal", true},
	// /roster y vehículos y custodios de /catalogos (tracer.39, E8-T21).
	{"crearUnidad", http.MethodPost, "/api/v1/unidades", true},
	{"obtenerUnidad", http.MethodGet, "/api/v1/unidades/00000000-0000-0000-0000-000000000000", true},
	{"modificarUnidad", http.MethodPatch, "/api/v1/unidades/00000000-0000-0000-0000-000000000000", true},
	{"obtenerAsignacion", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/asignacion", true},
	{"listarVehiculos", http.MethodGet, "/api/v1/vehiculos", true},
	{"crearVehiculo", http.MethodPost, "/api/v1/vehiculos", true},
	{"obtenerVehiculo", http.MethodGet, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000", true},
	{"actualizarVehiculo", http.MethodPatch, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000", true},
	// Enlace de vehículos de Motive (tracer.53, DEC-163).
	{"obtenerEnlaceMotiveVehiculo", http.MethodGet, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000/enlace-motive", true},
	{"crearEnlaceMotive", http.MethodPost, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000/enlace-motive", true},
	{"cambiarEnlaceMotive", http.MethodPut, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000/enlace-motive", true},
	{"quitarEnlaceMotive", http.MethodDelete, "/api/v1/vehiculos/00000000-0000-0000-0000-000000000000/enlace-motive", true},
	{"listarEnlacesMotive", http.MethodGet, "/api/v1/enlaces-motive", true},
	{"listarVehiculosMotiveSinEnlazar", http.MethodGet, "/api/v1/vehiculos-motive/sin-enlazar", true},
	{"listarCustodios", http.MethodGet, "/api/v1/custodios", true},
	{"crearCustodio", http.MethodPost, "/api/v1/custodios", true},
	{"obtenerCustodio", http.MethodGet, "/api/v1/custodios/00000000-0000-0000-0000-000000000000", true},
	{"actualizarCustodio", http.MethodPatch, "/api/v1/custodios/00000000-0000-0000-0000-000000000000", true},
	// Administración de usuarios, alcance y organizaciones (tracer.40, E8-T19).
	{"listarSujetos", http.MethodGet, "/api/v1/sujetos", true},
	{"altaSujeto", http.MethodPost, "/api/v1/sujetos", true},
	{"obtenerSujeto", http.MethodGet, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000", true},
	{"editarSujeto", http.MethodPatch, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000", true},
	{"desactivarSujeto", http.MethodDelete, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000", true},
	{"reactivarSujeto", http.MethodPost, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/reactivacion", true},
	{"fijarRolSujeto", http.MethodPut, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/rol", true},
	{"revocarSesionesSujeto", http.MethodPost, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/revocaciones", true},
	{"obtenerMiAlcance", http.MethodGet, "/api/v1/sesion/alcance", true},
	{"obtenerAlcanceSujeto", http.MethodGet, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/alcance", true},
	{"fijarUnidadesSujeto", http.MethodPut, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/alcance/unidades", true},
	{"fijarClientesSujeto", http.MethodPut, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/alcance/clientes", true},
	{"fijarSubordinadosSujeto", http.MethodPut, "/api/v1/sujetos/00000000-0000-0000-0000-000000000000/alcance/subordinados", true},
	{"listarOrganizaciones", http.MethodGet, "/api/v1/organizaciones", true},
	{"crearOrganizacion", http.MethodPost, "/api/v1/organizaciones", true},
	{"actualizarOrganizacion", http.MethodPatch, "/api/v1/organizaciones/00000000-0000-0000-0000-000000000000", true},
	{"desactivarOrganizacion", http.MethodDelete, "/api/v1/organizaciones/00000000-0000-0000-0000-000000000000", true},
	// Dashboard de monitoreo y evidencia del viaje (E8-T17).
	{"reporteViajes", http.MethodGet, "/api/v1/reportes/viajes", true},
	{"reporteEstados", http.MethodGet, "/api/v1/reportes/estados", true},
	{"listarAdjuntos", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/adjuntos", true},
	{"crearIntencionSubidaAdjunto", http.MethodPost, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/adjuntos/intenciones-subida", true},
	{"descargarAdjunto", http.MethodGet, "/api/v1/viajes/00000000-0000-0000-0000-000000000000/adjuntos/00000000-0000-0000-0000-000000000000/descarga", true},
}

// TestRutasMontadasContraContrato verifica que New().Routes monta exactamente
// las seis operaciones de la fase (a) de bff.yaml y ninguna otra ruta base. No
// invoca los puertos: solo comprueba que el mux resuelve cada ruta (no devuelve
// 404 de "no hay patron"), con el verificador y los puertos en nil, porque la
// resolucion de patron ocurre antes de llamar al handler.
func TestRutasMontadasContraContrato(t *testing.T) {
	mod, err := bff.New(bff.Pools{}, bff.Deps{
		// Verificador siempre falla: basta para que la ruta protegida resuelva su
		// patron (el middleware corre, no el handler). La ruta publica no lo usa.
		Verificador: verificadorSiempreFalla{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	mux := http.NewServeMux()
	mod.Routes(mux)

	for _, op := range operacionesFaseA {
		req := httptest.NewRequest(op.metodo, op.ruta, nil)
		_, patron := mux.Handler(req)
		if patron == "" {
			t.Errorf("operacion %q (%s %s): ninguna ruta montada la resuelve", op.operationID, op.metodo, op.ruta)
		}
	}
}

// TestRutaNoDeContratoNoMontada verifica que una ruta de fase (b) o fuera del
// contrato NO esta montada. El prefijo /api/v1/panel SÍ existe ahora (carril
// interno de emergencia, E7), pero /api/v1/panel a secas no resuelve ningun
// patron: el panel solo monta subrutas .../viajes/{id}/emergencias/...
func TestRutaNoDeContratoNoMontada(t *testing.T) {
	mod, _ := bff.New(bff.Pools{}, bff.Deps{
		Verificador: verificadorSiempreFalla{},
	})
	mux := http.NewServeMux()
	mod.Routes(mux)

	noDeberian := []struct{ metodo, ruta string }{
		{http.MethodGet, "/api/v1/panel"},              // prefijo sin subruta: nada que montar
		{http.MethodGet, "/api/v1/viajes/x/tracking"},  // V2
		{http.MethodPost, "/api/v1/panico"},            // V2
		{http.MethodGet, "/api/v1/catalogos/clientes"}, // fase (b)
		// La descarga es de UN viaje; la exportacion de listados/lote es V2
		// (DEC-023), por eso NO existe una ruta de lote con patron propio. Nota:
		// no se prueba "/api/v1/viajes/descarga" porque el mux lo resuelve como
		// el patron de UN viaje ({id} = "descarga"), no como una ruta distinta;
		// probar eso afirmaria algo sobre net/http, no sobre el contrato de bff.
		{http.MethodPost, "/api/v1/descargas"},        // lote global (no existe)
		{http.MethodPost, "/api/v1/viajes/descargas"}, // lote por coleccion (no existe)
	}
	for _, r := range noDeberian {
		req := httptest.NewRequest(r.metodo, r.ruta, nil)
		if _, patron := mux.Handler(req); patron != "" {
			t.Errorf("%s %s no debe estar montada (resolvio patron %q)", r.metodo, r.ruta, patron)
		}
	}
}

type verificadorSiempreFalla struct{}

func (verificadorSiempreFalla) VerifyToken(_ context.Context, _ string) (*auth.Claims, error) {
	return nil, errFalla
}

var errFalla = errors.New("verificador de prueba: siempre falla")
