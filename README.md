# pf-svc-bff

Capa de **borde** de AI27: la única superficie HTTP de comandos y consultas que
el front-end consume. `bff` **agrega, autoriza y adapta; no guarda nada**
(`docs/arquitectura/services/bff.md` (a), (e)). No es dueño de ningún dato: sin
esquema, sin tabla, sin migración, sin rol de BD.

Vive dentro del deployable `core` (ADR 17). En producción `core` lo compone y le
inyecta adaptadores **en proceso** para `operacion`, `catalogos`, `identidad` y
`reportes`; `mensajeria` va siempre por HTTP. Este repo también arranca
**standalone** (`cmd/api`, invariante I5) con adaptadores HTTP, solo para
levantar y probar el módulo aislado; producción no usa ese arranque.

## Aristas salientes

Ningún servicio llama a `bff`, así que el módulo no expone `Consultas()`. Cada
arista es un puerto que `bff` declara como consumidor (`internal/agregacion/ports.go`,
re-exportado en `ports.go`) y un adaptador HTTP sobre el cliente generado de
`pf-pkg-contracts` (`adapters/http/`):

| Puerto | Servicio | Para qué |
|---|---|---|
| `IdentidadPort` | `identidad` | Sesión (emitir, refrescar, revocar), snapshot de revocadas y consulta de sesión para el fallback de ADR 26, usuarios (`sujetos`), alcance y organizaciones |
| `OperacionPort` | `operacion` | Viajes, transiciones, flujo interno del panel (ETA, asignación, bitácora, incidencias, estadías, ficha), roster de unidades, solicitudes y adjuntos |
| `CatalogosPort` | `catalogos` | Selector de clientes, tipos de servicio, vehículos, custodios, GPS, enlace de vehículos de Motive y umbrales de frescura de posición y de alerta sin señal |
| `MensajeriaPort` | `mensajeria` | Conversaciones del viaje y de la solicitud, bandeja de trabajo y emergencias |
| `ReportesPort` | `reportes` | Dashboard de monitoreo |
| `ProcesamientoPort` | `procesamiento` | Posiciones de la escolta, canal de señal y vehículos de Motive sin enlazar. Opcional: si es `nil`, la ruta correspondiente responde 503 explícito |

## Rutas

Las rutas se montan en `Routes` (`bff.go`); la prueba de rutas las compara
contra los `operationId` del contrato. Solo `POST /api/v1/sesion` y
`POST /api/v1/sesion/refresh` son públicas; todas las demás pasan por la
verificación local de JWT y la consulta de tombstones. Cada handler aplica su
propia guarda de audiencia (`Cliente` | `Interno`) y de rol antes de delegar.

| Grupo | Rutas (`/api/v1/...`) | Acceso |
|---|---|---|
| Sesión | `POST /sesion`, `POST /sesion/refresh`, `DELETE /sesion`, `GET /sesion/alcance` | Las dos primeras públicas |
| Viajes (comunes) | `GET /viajes` | Cliente e Interno; `operacion` filtra por alcance (DEC-149). `ejecutivo` y `reaccion` reciben 403 |
| Viajes (portal cliente) | `GET /viajes/{id}` (seguimiento), `POST /viajes/{id}/transiciones-cliente` (cancelar, E9-T7), `GET /catalogos/tipos-servicio` | Audiencia Cliente |
| Viajes (panel interno) | `POST /viajes` (`jefe_operativo` y `administrador`; el cliente crea una solicitud, ADR 38), `GET /viajes/{id}/detalle`, `POST /viajes/{id}/transiciones` (E8-T14), `PATCH /viajes/{id}/eta`, `PATCH /viajes/{id}/fecha-hora`, `GET`/`POST /viajes/{id}/asignacion`, `GET`/`POST /viajes/{id}/bitacora`, `GET`/`POST /viajes/{id}/incidencias`, `PATCH /viajes/{id}/incidencias/{iid}`, `GET`/`POST /viajes/{id}/estadias`, `PATCH /viajes/{id}/estadias/{eid}`, `GET`/`PATCH /viajes/{id}/ficha`, `GET /viajes/{id}/descarga`, `GET /viajes/{id}/posiciones` | Audiencia Interna |
| Adjuntos del viaje | `GET /viajes/{id}/adjuntos`, `POST /viajes/{id}/adjuntos/intenciones-subida`, `GET /viajes/{id}/adjuntos/{aid}/descarga` | Roles de monitoreo. Los bytes no pasan por `bff`: usan la URL de vida corta del almacenamiento |
| Roster y catálogos internos | `GET`/`POST /unidades`, `GET`/`PATCH /unidades/{id}`, `GET /clientes`, `GET /gps`, `GET`/`POST /vehiculos`, `GET`/`PATCH /vehiculos/{id}`, `GET`/`POST /custodios`, `GET`/`PATCH /custodios/{id}` | Audiencia Interna; en vehículos y custodios la guarda de rol es de `bff` |
| Enlace de Motive (E2-T12, DEC-163) | `GET`/`POST`/`PUT`/`DELETE /vehiculos/{id}/enlace-motive`, `GET /enlaces-motive`, `GET /vehiculos-motive/sin-enlazar` | `administrador`, `coordinador` y `jefe_operativo` |
| Umbrales | `GET`/`PUT /parametros/frescura-posicion`, `GET`/`PUT /parametros/alerta-sin-senal` | Leen todos los roles internos; escriben `administrador` y `coordinador` |
| Administración | `GET`/`POST /sujetos`, `GET`/`PATCH`/`DELETE /sujetos/{id}`, `POST /sujetos/{id}/reactivacion`, `PUT /sujetos/{id}/rol`, `POST /sujetos/{id}/revocaciones`, `GET /sujetos/{id}/alcance`, `PUT /sujetos/{id}/alcance/{unidades,clientes,subordinados}`, `GET`/`POST /organizaciones`, `PATCH`/`DELETE /organizaciones/{id}` | Escribe `administrador`, salvo `alcance/clientes` y el deprecado `alcance/unidades`, que también escribe `jefe_operativo` (DEC-149 #18) |
| Reportes | `GET /reportes/viajes`, `GET /reportes/estados` | Roles de monitoreo. Salen sin recortar, con `proyeccion_al` y `stale` |
| Solicitudes (V2, ADR 38, DEC-148) | `POST`/`GET /solicitudes`, `GET /solicitudes/{id}`, `GET /solicitudes/{id}/historico`, `PUT /solicitudes/{id}/{cotizacion,fecha-hora,pago}`, `POST /solicitudes/{id}/{rechazo-cotizacion,cancelacion,reversa-pago,aprobacion,rechazo}`, conversación en `/solicitudes/{id}/conversacion[/mensajes]`, `GET /bandeja/solicitudes` | Espejo de `operacion`, que es dueña de la máquina de estados; cada handler aplica la guarda del contrato |
| Conversación y emergencias del cliente | `GET /viajes/{id}/conversacion[/mensajes]`, `POST /viajes/{id}/conversacion/mensajes`, `GET`/`POST /viajes/{id}/emergencias`, `POST /viajes/{id}/emergencias/{eid}/notas` | Audiencia Cliente, vista recortada |
| Bandeja y conversación interna | `GET /bandeja/trabajo`, `GET /conversaciones/{id}[/mensajes]`, `POST /conversaciones/{id}/{mensajes,reclamos,transferencias,atendida,recibos/entregado,recibos/leido}`, `DELETE /conversaciones/{id}/reclamos/{rid}` | Audiencia Interna; `mensajeria` autoriza por membresía en el pool. La respuesta no se recorta |
| Emergencias (panel) | `/panel/viajes/{id}/emergencias[...]` y `/panel/emergencias[/{eid}...]` (bandeja de Reacción, caso, notas, reclamo, transferencia, resolución y cierre) | Audiencia Interna; `mensajeria` revisa el rol. Usa el prefijo `/panel` porque `/viajes/{id}/emergencias` ya lo ocupa el portal cliente |

No existe `GET /api/v1/panel`, `/tracking` ni `POST /panico`. El stream de
`realtime` **no atraviesa `bff`**.

### Seguimiento del cliente (`internal/tracking`)

`GET /api/v1/viajes/{id}` es la lectura inicial y periódica del seguimiento del
cliente (E2, ADR 27). `bff` es su único compositor y la composición es una
función pura (`tracking.Componer`):

- Traduce el estado técnico a un hito de negocio (E2-T2) y colapsa el bucle
  multi-parada (`EN_TRANSITO` → `EN_DESTINO` → `EN_DESCARGA`) en un solo "En
  camino". El cliente nunca recibe el token técnico.
- Calcula `eta.obsoleto` (el ETA guardado ya pasó) sin recalcular el ETA, que es
  el valor manual que fijó `operacion`.
- Traduce las incidencias activas a las cinco categorías curadas del cliente
  (E2-T3, DEC-006), sin exponer el tipo interno.
- Reenvía `cancelacion_con_penalizacion` (DEC-148 #14).

El seguimiento del cliente no incluye la posición de la escolta: ni `posicion`,
ni `posiciones`, ni frescura, movimiento o dirección, y no llama a
`procesamiento` (DEC-172 #5). El umbral de frescura vive en `catalogos` y `bff`
lo guarda en una caché en proceso de 30 s (`TTLUmbralFrescura`), sin consumir
`catalogo.actualizado`; solo lo usan las rutas internas. La cadencia de polling
es configuración del cliente, no contrato.

El detalle interno (`/detalle`) y `/posiciones` añaden el `canal` de señal
(`normal` o `caido`, DEC-170): `bff` lo lee de `procesamiento` en paralelo con
las demás lecturas, con un plazo propio de 1 s, y ante cualquier fallo responde
200 sin `canal`.

### Autorización y revocación (ADR 26)

Verificación de JWT **local**, con `pf-pkg-platform-go/auth` contra el JWKS del
IdP; `bff` nunca viaja a `identidad` para verificar. La `Audiencia` de dominio
(`Cliente` | `Interno`) se lee de `auth.Claims.Audiencia` (DEC-054), nunca de un
parámetro; `auth.Claims.Audience` es el claim técnico `aud` y **no autoriza**.

Si `core` inyecta un `Broadcaster` en `Deps`, `bff` construye su proyección
local de tombstones (`internal/autorizacion`) y un worker (`Workers()`) que
consume `sesion.revocada` con suscripción propia (DEC-057). Al arrancar, ese
worker precarga las revocadas vigentes de `identidad` y reporta not-ready hasta
converger. Las rutas protegidas consultan la proyección antes de aceptar. Si el
canal lleva más de 15 s sin señal (`umbralFrescura`, normativo), caen al
fallback durable con `identidad` y **fallan cerrado** sin señal utilizable.
Desde `pf-pkg-platform-go` v0.1.18, una pérdida posterior de Redis no pone
`/ready` en 503; la degradación la cubre ese fallback.

Sin `Broadcaster` (desarrollo y `cmd/api`) `bff` sirve con verificación de firma
pero sin tombstones, y `Workers()` devuelve una lista vacía.

## Presupuestos por dependencia

El agregador no degrada una vista ajena: cada arista tiene su propio presupuesto
(`bff.md` (i)). En `ports.go` hay una constante por puerto (`PresupuestoOperacion`,
`PresupuestoIdentidad`, `PresupuestoMensajeria`, `PresupuestoCatalogos`,
`PresupuestoReportes`, `PresupuestoProcesamiento`), todas en 2 s. Son marcadores
de posición: los valores definitivos no están en las fuentes y no se inventan;
`core` los sobrescribe por configuración.

## Configuración (`cmd/api`, standalone)

`bff` no tiene `DATABASE_URL`: no es dueño de datos.

| Variable | Obligatoria | Uso |
|---|---|---|
| `IDENTIDAD_BASE_URL` | Sí | URL base de `identidad` |
| `OPERACION_BASE_URL` | Sí | URL base de `operacion` |
| `MENSAJERIA_BASE_URL` | Sí | URL base de `mensajeria` |
| `REPORTES_BASE_URL` | Sí | URL base de `reportes` |
| `JWKS_URL` | Sí | JWKS del IdP para verificar JWT |
| `JWT_AUDIENCIA_ESPERADA` | No (no se valida al arrancar) | Claim `aud` esperado |
| `HTTP_ADDR` | No (`:8080`) | Dirección de escucha |
| `SERVICE_NAME` | No (`unknown`) | Nombre del servicio en logs y trazas |
| `OTEL_EXPORTER_URL` | No | Exportador OpenTelemetry; si falla, solo avisa |

El arranque standalone cablea solo `identidad`, `operacion`, `mensajeria` y
`reportes`. No cablea `catalogos` ni `procesamiento`, por lo que las rutas que
dependen de ellos no están completas en ese modo.

## Verificación

Los repos `AI27-Tech/*` son privados: se necesita acceso a `pf-pkg-contracts` y
`pf-pkg-platform-go`. Lo mismo corre la CI (`.github/workflows/ci.yml`):

```sh
export GOPRIVATE='github.com/AI27-Tech/*'
gofmt -l .
go vet ./...
go build ./...
go test ./...
GOFLAGS=-mod=readonly go build ./...
go build ./cmd/api
go run github.com/AI27-Tech/pf-pkg-platform-go/tools/arch-test@v0.1.12 .
```

## Estructura

```
pf-svc-bff/
├── bff.go                 # New / Routes / Workers (sin Consultas: bff no tiene aristas entrantes)
├── ports.go               # Puertos (alias de internal/agregacion) + presupuestos
├── cmd/api/main.go        # arranque standalone (I5): adaptadores HTTP, sin BD
├── adapters/http/         # adaptadores HTTP sobre los clientes generados
│   ├── identidad.go, identidad_gobierno.go
│   ├── operacion.go, solicitudes.go
│   ├── catalogos.go
│   ├── mensajeria.go, emergencias_por_id.go
│   ├── reportes.go
│   └── procesamiento.go
└── internal/
    ├── agregacion/        # handlers por dominio (viajes, flujo interno, roster, solicitudes,
    │                      #   administración, monitoreo, emergencias, posiciones, canal, enlace Motive)
    ├── autorizacion/      # verificación local + proyección de tombstones (ADR 26)
    ├── tracking/          # hitos V1 e incidencias curadas: función pura, con pruebas
    ├── descarga/          # expediente de descarga de un viaje (E6-T3)
    ├── tokenctx/          # token del usuario en el contexto, para propagarlo aguas abajo
    └── errores/           # adaptación a pf-pkg-platform-go/errors
```
