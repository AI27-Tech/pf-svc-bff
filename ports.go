package bff

import (
	"time"

	"github.com/AI27-Tech/pf-svc-bff/internal/agregacion"
)

// Los puertos de salida son interfaces minimas que bff declara como consumidor
// (§A.5 R2; regla 2 de 00). Se definen en internal/agregacion, donde se usan, y
// se re-exportan aqui como alias para que la superficie publica del paquete bff
// los exponga sin obligar a la raiz a importar internal/. Tipadas SOLO con tipos
// de pf-pkg-contracts, nunca con tipos de internal/ (regla 6 de 00).

// IdentidadPort es la arista a identidad. Emite, refresca y revoca sesion, y
// provee el snapshot de revocadas y la consulta de sesion para el fallback de
// ADR 26. NUNCA verifica tokens: la verificacion es local, con auth.Verifier.
type IdentidadPort = agregacion.IdentidadPort

// OperacionPort es la arista a operacion: viajes, transiciones, descarga y el
// flujo interno del panel (ETA, asignacion, bitacora, incidencias, estadias).
type OperacionPort = agregacion.OperacionPort

// MensajeriaPort es la arista a mensajeria: el portal cliente de emergencia y el
// panel interno de atención (E7/tracer.17). Propaga el token del usuario.
type MensajeriaPort = agregacion.MensajeriaPort

// CatalogosPort es la arista a catalogos: el selector de clientes para crear un
// viaje por Operación (E8-T11). Propaga el token del usuario.
type CatalogosPort = agregacion.CatalogosPort

// ReportesPort es la arista a reportes: el dashboard de monitoreo (E8-T17).
// Devuelve los reportes sin recortar, con su marca de frescura (DEC-033).
type ReportesPort = agregacion.ReportesPort

// ProcesamientoPort es la arista a procesamiento: la última posición de cada
// unidad de la escolta de un viaje (DEC-159). Propaga el token del usuario.
type ProcesamientoPort = agregacion.ProcesamientoPort

// Presupuestos de latencia por dependencia (bff.md (i)): el agregador no degrada
// una vista ajena, cada arista tiene su propio presupuesto y pool. Los VALORES
// concretos no estan en las fuentes y NO se inventan: quedan como configuracion
// con este comentario que lo dice. Los que siguen son marcadores de posicion
// para que la estructura (un presupuesto por puerto) exista desde ya; la raiz
// los sobrescribe por configuracion.
const (
	// PresupuestoOperacion es el presupuesto corto hacia operacion: sin reintento
	// ciego, fallo visible y marcado (bff.md (i)). Valor pendiente de configuracion.
	PresupuestoOperacion = 2 * time.Second
	// PresupuestoIdentidad es el presupuesto corto en emision y refresco de sesion;
	// fuera de la ruta de verificacion (bff.md (i)). Valor pendiente de configuracion.
	PresupuestoIdentidad = 2 * time.Second
	// PresupuestoMensajeria es el presupuesto corto hacia mensajeria (portal
	// cliente de emergencia). Valor pendiente de configuracion.
	PresupuestoMensajeria = 2 * time.Second
	// PresupuestoCatalogos es el presupuesto corto hacia catalogos (selector de
	// clientes, E8-T11). Valor pendiente de configuracion.
	PresupuestoCatalogos = 2 * time.Second
	// PresupuestoReportes es el presupuesto corto hacia reportes (dashboard,
	// E8-T17). Valor pendiente de configuracion.
	PresupuestoReportes = 2 * time.Second
	// PresupuestoProcesamiento es el presupuesto corto hacia procesamiento
	// (posiciones de la escolta, DEC-159). Valor pendiente de configuracion.
	PresupuestoProcesamiento = 2 * time.Second
)
