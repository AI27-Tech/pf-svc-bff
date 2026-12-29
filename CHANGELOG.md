# CHANGELOG

## 2026-12-28 — Adopta api-client-go `v0.1.0-tracer.61` (bump por scripts/bump-contratos.sh)

**Cambios:**
- `go.mod` sube `api-client-go` de `v0.1.0-tracer.60` a `v0.1.0-tracer.61` (ref `v0.1.0-tracer.61`). `go build` y `go vet` sin cambios de código.

## 2026-12-23 — Adopta api-client-go `v0.1.0-tracer.60` (bump por scripts/bump-contratos.sh)

**Cambios:**
- `go.mod` sube `api-client-go` de `v0.1.0-tracer.20.0.20261223184101-099384269980` a `v0.1.0-tracer.60` (ref `v0.1.0-tracer.60`). `go build` y `go vet` sin cambios de código.

## 2026-12-23 13:00 — `ViajeResumen` lleva `destinos`, `fecha_hora_servicio` y `tracto`; `ViajeSeguimiento` lleva `tracto` (DEC-167 #6 y #9, DEC-187, contrato tracer.60)

**Para quién:** los dos frontends (listados) y quien despliega `core`. Aditivo. **El pin de contratos es de desarrollo** (pseudo-versión `v0.1.0-tracer.20.0.20261223184101-099384269980`, SHA `099384269980`, merge del PR #213 en `pf-contracts-d`): no debe promoverse así. Se re-pinea al freeze `tracer.60` antes de promover. `pf-svc-core` no debe subir este pin. El `tracto` llega lleno solo cuando el PR de `operacion` que lo llena en `listarViajes` y `obtenerViaje` esté desplegado; antes sale `null`.

**Cambios:**
- `listarViajes` (ambas audiencias) llena `destinos` (forma `DestinoCliente`, sin `arribo`), `fecha_hora_servicio` y `tracto` desde el viaje que `operacion` ya devuelve; sin llamadas nuevas.
- `seguirViaje` y `transicionarViajeCliente` (vía `tracking.Componer`) llenan `tracto`.
- El `bff` pasa el tracto tal cual lo resuelve `operacion`, sin componerlo ni aplicar precedencia; `nil` sale `null`.
- Se reutiliza el mapeo de destinos de tracer.59 (`tracking.DestinosCliente`, ahora exportado). `cliente` y `unidades` siguen solo para Interno; el cliente no recibe posición ni escolta (DEC-172 #5, DEC-149 #14).

**Archivos:** `internal/tracking/tracking.go`, `internal/agregacion/handlers.go`, `internal/tracking/tracking_test.go`, `internal/agregacion/alcance_test.go`, `go.mod`, `go.sum`.

## 2026-12-22 — Adopta api-client-go `v0.1.0-tracer.59` (bump por scripts/bump-contratos.sh)

**Cambios:**
- `go.mod` sube `api-client-go` de `v0.1.0-tracer.20.0.20261222231515-a9b6aa88404d` a `v0.1.0-tracer.59` (ref `v0.1.0-tracer.59`). `go build` y `go vet` sin cambios de código.

## 2026-12-22 16:56 — `ViajeSeguimiento` lleva `origen`, `destinos` y `fecha_hora_servicio` (DEC-167 #9, DEC-187, DT-42, contrato tracer.59)

**Para quién:** el portal del cliente (detalle del viaje sin leer el listado) y quien despliega `core`. Aditivo. **El pin de contratos es de desarrollo** (pseudo-versión `v0.1.0-tracer.20.0.20261222231515-a9b6aa88404d`, SHA `a9b6aa88404d`, cabeza de `pf-contracts-d` (incluye el PR #211, solo descripciones; el #209 trajo los tres campos), canal `dev`): ordena por debajo de `tracer.58` en Go y no debe promoverse así. Se convierte al freeze `tracer.59` tras su publicación. `pf-svc-core` no debe subir este pin. El PR #145 (`ViajeInterno.cliente`) no toca `go.mod` ni `go.sum`; el choque con él es textual en este `CHANGELOG.md`, y el segundo que se fusione lo resuelve.

**Cambios:**
- `seguirViaje` y `transicionarViajeCliente` llenan `origen`, `destinos` y `fecha_hora_servicio` del viaje que `operacion` ya devuelve; sin llamadas nuevas. Ambas rutas comparten `tracking.Componer`, y la transición ya releía el viaje.
- `destinos` sale como `DestinoCliente` (solo `nombre`, `numero_envio` y `fecha_cita`) en el orden de las paradas. `arribo` nunca llega al cliente (DEC-172 #1 y #3, DEC-187 #2). Sin paradas, `[]` (no `null`; con prueba de JSON crudo).
- `fecha_hora_servicio` es `null` si el viaje no tiene fecha.
- Los tres campos no llevan posición, dirección ni datos internos. `posiciones` ya no se llena para el cliente (PR #151, DEC-172 #5).

**Archivos:** `internal/tracking/tracking.go`, `internal/tracking/tracking_test.go`, `internal/agregacion/handlers_test.go`, `go.mod`, `go.sum`.

## 2026-12-22 — URGENTE: el seguimiento del cliente deja de llevar la posición de la escolta (DEC-172 #5)

**Para quién:** quien despliega el `bff` y el equipo del portal del cliente. **Es un defecto preexistente, no una regresión de este cambio:** desde DEC-159 `seguirViaje` y `transicionarViajeCliente` llaman a `procesamiento` con el Bearer del cliente y llenan `posiciones` (lat, lon, rumbo, velocidad, frescura, movimiento) en viajes en curso. DEC-172 #1 decidió que el cliente no recibe la posición de la escolta de ninguna manera, y #5 que el recorte es del servidor y sale primero. **`pf-bff-m` (v0.1.37) lo trae**: tras la promoción hay que subir el pin del `bff` en `pf-svc-core`.

**Cambios:**
- Audiencia Cliente (`seguirViaje`, `transicionarViajeCliente`; son las únicas rutas que componían posición para el cliente): el `bff` ya no llama a `procesamiento` ni lee el umbral de frescura, y no llena `posiciones`. `posicion` (obsoleto) tampoco se llena.
- `posiciones` sale ausente (`omitempty`). `posicion` es `nullable` en el contrato y el cliente generado lo escribe como `null` sin `omitempty`; así salía ya antes. No lleva dato. Hacerlo ausente exige cambiar el contrato o serializar a mano; no se hizo (este PR no cambia contrato ni pin).
- Se elimina el código que solo servía al cliente: la llamada a `ListarPosicionesViaje`, el mapeo a `PosicionEscoltaCliente` y el cálculo de frescura/movimiento de esa ruta. `vistaSeguimiento` queda en `tracking.Componer(d)`.
- Sin cambio: `listarPosicionesViaje`, `listarEstadoVivoFlota`, el `canal` del detalle interno, `movimiento`, `aPosicionUnidad`, el umbral y su caché (los usan las rutas internas).
- Pruebas: se eliminan las que afirmaban lo contrario (`TestSeguirViajeFrescuraYOrden`, `...UmbralNoDisponibleEsStale`, `...CacheDelUmbral`, `...NoExponeCamposInternos`, `...DegradaSinPosiciones`, `...SoloEnCursoLlamaAProcesamiento`, `...ErrorDeCatalogosEsStaleSinCachearElError`, `...SinPosicionesNoLlamaACatalogos`, `TestFijarUmbralActualizaLaCache`, `TestSeguirViajeMovimiento`, `TestSeguirViajeClienteNuncaRecibeDireccion` y el subcaso `cliente/` de `TestMovimientoSinUmbralDegrada`). Nueva `TestClienteNoRecibePosicionDeLaEscolta`: seis estados por dos rutas, con un fake de procesamiento que cuenta llamadas; exige cero llamadas a posiciones, canal y umbral, y ninguna clave de posición en el JSON crudo. Las pruebas de rutas internas no cambian y siguen verdes.
- Mutación: reintroducir `ListarPosicionesViaje` en `vistaSeguimiento` hace fallar la prueba nueva.
- Caché del umbral: las tres pruebas de caché eliminadas (`...CacheDelUmbral`, `TestFijarUmbralActualizaLaCache`, `...ErrorDeCatalogosEsStale...`) pasaban por la ruta del cliente; se reescriben contra `flota/estado-vivo` con `Reloj` controlable en `umbral_cache_test.go`: `TestUmbralCacheTTL` (dentro del TTL no relee, vencido sí), `TestFijarUmbralActualizaLaCache` (el PUT actualiza la caché) y `TestUmbralErrorDeCatalogosNoSeCachea` (200 con `movimiento` omitido, reintenta). Mutación: ignorar la caché, TTL que nunca vence o que vence antes, no cachear tras el PUT y cachear el error hacen fallar cada una.
- `TestClienteNoRecibePosicionDeLaEscolta` añade `"canal"` a las claves prohibidas; se corrige el comentario de `ports.go` (el umbral lo usan las rutas internas, no `seguirViaje`).
- **Pendiente (no se hace aquí por urgencia):** `posiciones_cliente.go` y `posiciones_cliente_test.go` ya no tratan de posiciones del cliente (contienen la caché del umbral, `enCurso`, las rutas de umbral y `vistaSeguimiento`). Renombrar o mover al tocar esos archivos.

**Hallazgo del portal (`pf-web-frontend-client`):** ver la descripción del PR.

**Archivos:** `internal/agregacion/posiciones_cliente.go`, `internal/agregacion/handlers.go`, `README.md` y pruebas de `internal/agregacion`.

## 2026-12-22 — Adopta api-client-go `v0.1.0-tracer.58` (bump por scripts/bump-contratos.sh)

**Cambios:**
- `go.mod` sube `api-client-go` de `v0.1.0-tracer.20.0.20261222182427-968502584a77` a `v0.1.0-tracer.58` (ref `v0.1.0-tracer.58`). `go build` y `go vet` sin cambios de código.
- Convierte el pin de desarrollo del PR #146 (lectura de la flota, canal dev) al freeze publicado `tracer.58` (DEC-185). Con esto el bff ya no lleva pseudo-versión.
- **Condición de promoción:** los servicios de la lectura de flota no se promueven a `-q` sin la confirmación de Daniel de que ningún listener enruta tráfico de usuarios hacia `tracking` (DT-45). El PR #145 (`ViajeInterno.cliente`, borrador) fija `tracer.57` en la misma línea de `go.mod`: al rebasarse sobre este, toma `tracer.58`.

## 2026-12-22 12:51 — `GET /api/v1/flota/estado-vivo` (`listarEstadoVivoFlota`, DEC-179, contrato tracer.58)

**Para quién:** el panel interno (mapa del dashboard) y quien despliega `core`. Aditivo. **El pin de contratos es de desarrollo** (pseudo-versión, SHA `968502584a77`, canal `dev`) y no debe promoverse así: hay que convertirlo al freeze `v0.1.0-tracer.58` tras el tag. Por precedencia semver la pseudo-versión pesa menos que `v0.1.0-tracer.56`, así que cuando `pf-svc-core` suba a este bff debe subir **en el mismo cambio** su pin de contratos a `tracer.58`; si no, el módulo resuelve `tracer.56` y `core` no compila (falta `ListarEstadoVivoFlotaParams`). El PR #145 (`tracer.57`) toca la misma línea de `go.mod` y `go.sum`: ambos deben adoptar `tracer.58` tras el tag; el que se fusione primero se rebasa y el segundo toma `tracer.58`.

**Cambios:**
- Nueva ruta interna: una página (hasta 200) de viajes en curso con sus posiciones y `canal` una vez. Roles como `listarPosicionesViaje` (`jefe_operativo`, `administrador`, `monitorista`, `supervisor`, `coordinador`); `reaccion`, `ejecutivo`, `cotizacion` y Cliente reciben 403.
- Alcance una vez por petición: `jefe_operativo` y `administrador` leen `alcance=todos`; los demás, sus clientes efectivos (`obtenerMiAlcance`). `alcance` y `cliente_id` de la petición se ignoran; solo se lee `cursor`, que viaja opaco.
- Usuario sin clientes: 200 con `viajes` vacía y `generado_en` del bff, sin llamar a `procesamiento`. Más de 150 clientes únicos: 409 `alcance_excede_limite` (métrica `bff.flota.alcance_excede_limite`, sin ids en logs). Si falla la lectura a `procesamiento`: 503 (métrica `bff.flota.procesamiento.fallos`). Un 400 de `procesamiento` es 400 «cursor inválido» solo si el usuario mandó `cursor`; sin cursor es un defecto del bff y sale 503 con métrica y log Error. Un 401/403 de `procesamiento` también sale 503 (el contrato dice «devuelve un error → 503»), pero se registra en Error (`procesamiento rechazó la lectura de flota`, `componente=procesamiento`, `status`): indica token o configuración rotos. Timeouts y 5xx siguen en Warn.
- Plazo total de la petición: 4 s (`presupuestoFlota`), además de los 2 s de identidad, procesamiento y catalogos. Las tres llamadas son secuenciales y su suma sería 6 s; con 4 s caben alcance y procesamiento completos y el umbral (degradable) no alarga la petición. El panel sondea cada 15 s.
- Logs sin datos sensibles: el error de transporte de `net/http` lleva la URL completa (hasta 150 `cliente_id`, cursor, host). `errores.DeTransporte` ya no conserva esa causa (solo `context.DeadlineExceeded`/`Canceled` desnudos) y el log de la ruta registra solo motivo y status. Aplica a todos los adaptadores que usan `DeTransporte`. Efecto en métricas: un timeout de red sin contexto vencido (p. ej. de dial o de E/S) antes salía como `motivo=red` en `bff.canal_senal.fallos` (`motivoFalloCanal`, `DeTransporte` lo conservaba como `Degradado` genérico) y ahora sale `motivo=timeout`; la serie `red` baja y `timeout` sube. Los logs de canal, posiciones, solicitudes y enlace-motive ya no distinguen `connection refused`, DNS ni TLS (dicen «fallo de transporte aguas abajo»): costo aceptado.
- `movimiento` se calcula como en `listarPosicionesViaje` (umbral leído una vez por petición; sin umbral se omite). `direccion` solo viaja a la audiencia Interna y no se registra.
- `ProcesamientoPort` gana `ListarEstadoVivoFlota`. No rompe a `pf-svc-core`: no hay otro implementador del puerto, `core` usa el adaptador HTTP de este bff (`procesamientoDesdeEnv` devuelve `bffhttp.NewProcesamientoHTTP`); basta subir su pin de bff y de contratos (ver arriba).
- `aPosicionUnidad` y `aCanal` se extraen para compartirlos con las lecturas existentes (sin cambio de comportamiento).

**Archivos:** `internal/agregacion/flota.go`, `internal/agregacion/ports.go`, `internal/agregacion/flujo_interno.go`, `internal/agregacion/canal.go`, `internal/agregacion/posiciones_cliente.go`, `internal/errores/errores.go`, `adapters/http/procesamiento.go`, `bff.go`, `go.mod`, `go.sum` y pruebas.

## 2026-12-21 18:00 — README actualizado al estado de `pf-bff-d`

**Para quién:** quien lee o mantiene el bff. Solo documentación; sin cambio de código, contrato ni comportamiento.

**Cambios:** el README describía el scaffold de la fase (a) (seis rutas). Ahora lista las aristas y los puertos reales (identidad, operacion, catalogos, mensajeria, reportes, procesamiento), las rutas montadas por grupo con su audiencia y rol, el seguimiento del cliente con incidencias curadas, posiciones y canal de señal, la revocación (worker, snapshot, fallback a 15 s), las variables de entorno de `cmd/api` y la estructura actual. Se quitan las brechas de contrato que ya se cerraron (`stale` lo calcula bff, incidencias curadas implementadas) o que ya no aplican.

**Archivos modificados:** `README.md`, `CHANGELOG.md`
## 2026-12-21 17:54 — El adaptador HTTP de mensajeria resuelve viaje→conversación para el Cliente y trata 502/503/504 como degradado (hallazgo de la revisión de pf-svc-core #136)

**Para quién:** quien despliega `core` con `mensajeria` como proceso aparte y el portal cliente. Cambia comportamiento observable.

**Cambios:**
- `MensajeriaHTTP.ObtenerConversacion`, `ListarMensajes` y `EnviarMensaje` mandaban el `viaje_id` de las rutas `/viajes/{id}/conversacion*` del portal a `/conversaciones/{id}`, que espera el `conversacion_id`: el chat del cliente respondía 404. Con audiencia Cliente (claims del contexto, la misma regla del adaptador en proceso de `core`) resuelven antes con `obtenerConversacionDeViaje`; con audiencia interna o sin claims el id pasa sin cambio. Un 404 o un fallo de la resolución se traducen como cualquier otro error de mensajeria y no se llama a la operación. Los demás métodos del puerto no traducían ids y no cambian; los de solicitud ya resolvían.
- `deMensajeria`: un 502, 503 o 504 sale `degradado` (503), no `roto` (502). Es el modo normal de falla con Service Connect sin tareas sanas. Un 500 sigue `roto`. `errores.DeStatus`/`DeRespuesta` no cambian: lo comparten operacion, identidad y procesamiento. `EnviarMensaje` usa ahora `deMensajeria` (conserva el código del 409).
- Pruebas con `httptest` para las tres operaciones (Cliente, interno, sin claims, 404 y 503 de la resolución, 5xx).

**Archivos modificados:** `adapters/http/mensajeria.go`, `adapters/http/mensajeria_viaje_test.go`, `CHANGELOG.md`

## 2026-12-21 16:50 — Plataforma `v0.1.18`: el `Ready` de la difusión Redis ya no cae por un corte posterior (PR #73 de plataforma)

**Para quién:** quien opera el servicio y lee `/ready`. Sin cambio de contrato ni de lógica propia.

**Cambios:** `pf-pkg-platform-go` sube de `v0.1.9` a `v0.1.18`. Desde esa versión el `Ready` de la difusión Redis no hace Ping: falla solo hasta confirmar la primera suscripción, y una pérdida posterior de Redis no pone `/ready` en 503. La degradación la cubre el fallback por frescura de 15 s (ADR 26 §5). `go build ./...` pasa sin renombres de constantes. Se corrige el comentario de `Ready` del reconstructor de revocación, que decía que la réplica volvía a not-ready al perder el canal.

**Archivos modificados:** `go.mod`, `go.sum`, `internal/autorizacion/reconstruccion.go`, `CHANGELOG.md`

## 2026-12-15 10:23 — Comentarios del canal: contrato de contexto del puerto y salto de línea (revisión de #132)

**Para quién:** quien mantiene el bff. Solo comentarios; sin cambio de comportamiento, contrato ni respuesta.

**Cambios:** el comentario de `ProcesamientoPort.ObtenerCanalViaje` dice que la implementación debe respetar `ctx` (cancelación y plazo) y que el bff la usa con un presupuesto propio (`plazoCanal`). Se reajusta el salto de línea del comentario de `ListarPosicionesViaje` en `flujo_interno.go`. Queda fuera, por ser cambio de código, registrar el pánico de la lectura aunque el viaje no esté en curso.

**Archivos modificados:** `internal/agregacion/{ports.go,flujo_interno.go}`, `CHANGELOG.md`.

## 2026-12-11 15:00 — El fallo del canal se registra solo si el viaje está en curso (revisión de #132)

**Para quién:** quien opera el bff. Sin cambio de contrato ni de respuesta.

**Cambios:** la lectura del canal ya no registra su fallo dentro de la goroutine: guarda el error y `resultado` lo registra (métrica `bff.canal_senal.fallos` y Warn) solo si el viaje está en curso y el rol tenía acceso. Un 404 de procesamiento por un viaje aprobado o asignado, o la cancelación por carrera tras un fallo de operacion, ya no cuentan ni dejan aviso. Un pánico en la lectura se recupera igual, pero se registra en nivel Error con la pila y con el motivo propio `panico` (antes `otro`). Se corrige el comentario de las guardas de `ListarPosicionesViaje`. Se elimina la prueba de latencia por tiempo de pared (`TestCanalLentoNoSumaALaLatenciaDelDetalle`, sensible al reloj): el paralelismo lo cubre la prueba determinista. Pruebas nuevas: viaje no en curso con 404 no cuenta, operacion falla no cuenta el canal y pánico recuperado.

**Límites que quedan (sin tope propio):** con procesamiento colgado el detalle espera hasta `max(operacion, 1 s)` (`plazoCanal`), y depende de que `ObtenerCanalViaje` respete el contexto. Cada petición de un rol con acceso genera una lectura a procesamiento (amplificación 1:1), incluso para viajes inexistentes, fuera de alcance o no en curso; se cancela en vuelo y no reintenta.

**Archivos modificados:** `internal/agregacion/{canal.go,flujo_interno.go,canal_test.go,posiciones_test.go}`, `CHANGELOG.md`.

## 2026-12-11 12:00 — La lectura del canal de señal corre en paralelo con las demás lecturas (seguimiento de #129)

**Para quién:** quien opera el bff y el panel interno. Sin cambio de contrato ni de respuesta: mismos descartes (viaje no en curso, rol sin acceso, `estado` desconocido), 200 sin `canal` ante cualquier fallo, sin caché.

**Cambios:** `obtenerViajeInterno` y `listarPosicionesViaje` lanzan la lectura de `GET /api/v1/viajes/{id}/canal` al inicio, en paralelo con `operacion.obtenerViaje` (y, en posiciones, con `listarPosicionesViaje` y el umbral). Antes corría en serie al final y con procesamiento colgado cada detalle pagaba hasta 1 s (`plazoCanal`); ahora cuesta el máximo de las lecturas. El descarte por estado usa el estado leído en la misma petición y se aplica al terminar: como el estado aún no se conoce al lanzar, un viaje no en curso (o fuera de alcance) ya provoca una consulta a procesamiento cuyo resultado se descarta. El rol sin acceso no llama a procesamiento. La lectura cuelga del contexto de la petición con su plazo propio y el handler siempre la cancela y la espera al salir (sin goroutines colgadas). La métrica `bff.canal_senal.fallos` gana el atributo `motivo` (`timeout`, `5xx`, `404`, `403`, `red`, `sin_json`, `otro`; sin ids ni datos personales) y ya no cuenta `context.Canceled` (cliente que se va o cancelación propia). El adaptador HTTP marca el 200 sin JSON con `Codigo` `canal_sin_json` para distinguirlo de un 5xx. Pruebas nuevas: paralelismo determinista (las demás lecturas esperan a que el canal arranque), latencia con procesamiento lento, fallo en paralelo, cancelación y espera sin fuga, cancelación del cliente, 403 de la ruta y motivos de la métrica.

**Archivos modificados:** `internal/agregacion/{canal.go,flujo_interno.go,canal_test.go,posiciones_test.go}`, `adapters/http/{procesamiento.go,procesamiento_test.go}`, `CHANGELOG.md`.

## 2026-12-10 20:00 — Aviso de canal de señal caído en el detalle y las posiciones (E2-T15 PR 3, DEC-170 #12 a #18)

**Para quién:** el panel interno. `obtenerViajeInterno` (`/api/v1/viajes/{id}/detalle`) y `listarPosicionesViaje` (`/api/v1/viajes/{id}/posiciones`) añaden `canal` opcional (`estado`: `normal` o `caido`; `desde` solo con `caido`). Ausente significa «sin información». El portal del cliente no cambia: `seguirViaje` no lo trae.

**Cambios:** pin de `api-client-go` de tracer.55 a tracer.56 (compila sin renombres). `ProcesamientoPort` gana `ObtenerCanalViaje` (`GET /api/v1/viajes/{id}/canal`), con su adaptador HTTP, que decide por `StatusCode`: 200 devuelve el canal, 204 devuelve `nil` sin error, y 404, 5xx, 200 sin JSON o fallo de transporte son error. El handler pone `canal` solo para `jefe_operativo`, `administrador`, `monitorista`, `supervisor` y `coordinador`, y solo si el estado del viaje (el de `operacion.ObtenerViaje`, que ya se lee en ambas rutas) es `EN_EMBARQUE`, `EN_TRANSITO`, `EN_DESTINO` o `EN_DESCARGA`; con otro estado no consulta a procesamiento. Cualquier fallo responde 200 sin `canal`, con timeout propio de 1 s (`plazoCanal`), contador OpenTelemetry `bff.canal_senal.fallos` y un aviso en el log. Sin caché: un fallo nunca reutiliza el valor anterior. Un `estado` desconocido se descarta. `transicionarViaje`, `fijarEta` y `completarFechaHora` omiten `canal` (el panel conserva el que ya tenía). `otel`, `otel/metric` y `otel/sdk/metric` pasan a dependencias directas en `go.mod`.

**Pendiente en otros repos:** `core` debe adaptar `ObtenerCanalViaje` en proceso a `ProcesamientoPort` y subir el pin de bff y de `api-client-go` (otro PR). El panel muestra el aviso en otro PR.

**Archivos modificados:** `go.mod`, `go.sum`, `internal/agregacion/{canal.go,ports.go,flujo_interno.go}`, `adapters/http/procesamiento.go`, pruebas y `CHANGELOG.md`.

## 2026-12-07 17:00 — Pruebas de roles del umbral de alerta sin señal (seguimiento de #123)

**Para quién:** quien mantiene el bff. Sin cambio de comportamiento.

**Cambios:** `TestUmbralAlertaSinSenalRutas` añade `coordinador` a la lectura (200) y `ejecutivo` a la escritura (403 sin llamar a catalogos), con lo que la tabla cubre todos los roles internos y el cliente.

**Archivos modificados:** `internal/agregacion/posiciones_cliente_test.go`, `CHANGELOG.md`.

## 2026-12-07 16:00 — Tiempo de alerta de pérdida de señal en el panel (E2-T14, DEC-166)

**Para quién:** el panel interno. Rutas nuevas `GET` y `PUT /api/v1/parametros/alerta-sin-senal`: leen todos los roles internos, escriben solo `administrador` y `coordinador`; el cliente recibe 403. Mismas reglas que `frescura-posicion`.

**Cambios:** pin de `api-client-go` de tracer.54 a tracer.55 (compila sin renombres). `CatalogosPort` gana `ObtenerUmbralAlertaSinSenal` y `FijarUmbralAlertaSinSenal`, con su adaptador HTTP. El rol de escritura se evalúa antes de llamar a catalogos; el 400 de catalogos por valor inválido (entero >= 1) se propaga tal cual. Sin caché: el bff solo reenvía el valor, no lo usa. No cambia `frescura-posicion`.

**Pendiente en otros repos:** `core` debe subir el pin de bff y de `api-client-go` en otro PR.

**Archivos modificados:** `go.mod`, `go.sum`, `bff.go`, `internal/agregacion/{ports.go,posiciones_cliente.go}`, `adapters/http/catalogos.go`, pruebas y `CHANGELOG.md`.

## 2026-12-07 13:00 — Movimiento de la escolta y dirección en el panel (E2-T13 PR 3, DEC-165)

**Para quién:** el portal del cliente y el panel interno. `posiciones` del seguimiento del cliente y `listarPosicionesViaje` (panel) añaden `movimiento` (`en_marcha`, `detenido`, `estacionado`, `sin_senal`), aparte de `frescura`, que no cambia. El panel además recibe `direccion` (texto legible o `null`). El cliente nunca recibe `direccion` ni `estado_vehiculo`.

**Cambios:** pin de `api-client-go` de tracer.53 a tracer.54 (compila sin renombres; constantes nuevas `MovimientoEnMarcha`, `MovimientoDetenido`, `MovimientoEstacionado` y `MovimientoSinSenal`). Función pura `movimiento` en `internal/agregacion/movimiento.go` con la tabla de 30 combinaciones de `MovimientoEscolta` (bff.yaml) y su orden de evaluación: 1) `off` con velocidad 0 es `estacionado`, con cualquier antigüedad; 2) sin umbral se omite; 3) fuera del umbral es `sin_senal`; 4) `moving` o velocidad > 0 es `en_marcha`; 5) velocidad 0 es `detenido`; 6) el resto se omite. Dentro del umbral es antigüedad <= umbral, el mismo borde de `frescura`. El estado se compara en minúsculas y sin espacios en los extremos; lo desconocido cuenta como ausente. La tolerancia de ruido de velocidad es la constante `toleranciaVelocidad` = 0 (la API de Motive reporta 0 al estar parado). Una velocidad negativa se trata como nula (fuera de la tabla). Usa el umbral y la caché de `frescura`, sin cambiarlos. Si Catalogos falla, la respuesta sale igual con `movimiento` solo en `estacionado`. El panel lee el umbral con el Bearer de quien consulta y solo si hay posiciones; mismos roles que antes. `direccion` se reenvía tal cual llega y no entra a logs ni a errores.

**Pendiente en otros repos:** `core` debe subir el pin de bff y de `api-client-go` en otro PR. No hay métodos nuevos en los puertos, por lo que sus adaptadores no cambian.

**Archivos modificados:** `go.mod`, `go.sum`, `internal/agregacion/{movimiento.go,movimiento_test.go,movimiento_handlers_test.go,posiciones_cliente.go,flujo_interno.go}` y `CHANGELOG.md`.

## 2026-12-04 18:05 — Enlace de vehículos de Motive en el panel (E2-T12 PR 5a, DEC-163)

**Para quién:** el panel interno. Seis rutas nuevas, solo audiencia Interna y solo `administrador`, `coordinador` y `jefe_operativo` (DEC-163 #3); el resto de los roles internos y el cliente reciben 403 sin que el bff llame a catalogos ni a procesamiento: `GET`, `POST`, `PUT` y `DELETE /api/v1/vehiculos/{id}/enlace-motive`, `GET /api/v1/enlaces-motive` y `GET /api/v1/vehiculos-motive/sin-enlazar`.

**Cambios:** pin de `api-client-go` de tracer.52 a tracer.53 (compila sin renombres). `CatalogosPort` gana `ObtenerEnlaceMotiveVehiculo`, `CrearEnlaceMotive`, `CambiarEnlaceMotive`, `QuitarEnlaceMotive` y `ListarEnlacesMotive`; `ProcesamientoPort` gana `ListarVehiculosMotiveSinEnlazar`, ambos con adaptador HTTP. Las cinco rutas de catalogos reenvían cuerpo, Bearer y códigos (201 crear, 200 cambiar y obtener, 204 quitar; 400, 404 y 409 con su código de máquina). El bff no calcula la unidad ni valida el enlace. «Sin enlazar» pasa el cursor tal cual a procesamiento y agrega a cada elemento `sugerencias`: los vehículos activos del catálogo, sin enlace vigente, cuyo `economico` coincide con el `number` de Motive sin distinguir mayúsculas ni espacios en los extremos (regla del bff, no del contrato). Con económicos repetidos devuelve todas las coincidencias; sin `number` o sin coincidencia, `[]` y nunca `null`. El catálogo de vehículos y los enlaces vigentes se recorren hasta agotar el cursor una sola vez por petición, y solo si algún elemento trae `number`. Si catalogos falla (o un cursor no termina tras 500 páginas) la lista sale con `sugerencias: []` y 200; si falla procesamiento, error de dependencia.

**Pendiente en otros repos:** `core` debe subir los pines de bff y catalogos. Procesamiento ya lo arma con `NewProcesamientoHTTP`, que este PR cubre. Faltan los cinco métodos de `CatalogosPort` en `internal/adapters/bff_catalogos.go` de core: `ObtenerEnlaceMotiveVehiculo`, `CrearEnlaceMotive`, `CambiarEnlaceMotive`, `QuitarEnlaceMotive` y `ListarEnlacesMotive`. Deben copiar la semántica HTTP: `solo_vigentes` por defecto `true`, cursor por `enlace_id` y el código del 409 de crear y cambiar.

**Recorrido de sugerencias:** el recorrido por cursor se corta en cuanto un cursor se repite (máximo 2 llamadas) y su tope baja de 500 a 40 páginas; ante el corte, `sugerencias: []`. Las sugerencias se deduplican por `vehiculo_id` y un enlace con `vigente_hasta` no nulo no cuenta como enlazado.

**Archivos modificados:** `bff.go`, `bff_test.go`, `go.mod`, `go.sum`, `adapters/http/{catalogos.go,procesamiento.go,enlace_motive_test.go}`, `internal/agregacion/{ports.go,enlace_motive.go,enlace_motive_test.go,catalogos_test.go,posiciones_test.go,roster_test.go}` y `CHANGELOG.md`.

## 2026-12-03 18:00 — Posiciones de la escolta en el seguimiento del cliente y umbral de frescura (DEC-159 corte D)

**Para quién:** el portal del cliente y el panel interno. `seguirViaje` y `transicionarViajeCliente` devuelven `posiciones`: la última posición de cada unidad de la escolta con `orden` (1..n, «Escolta N»), `lat`, `lon`, `located_at`, `rumbo`, `velocidad` y `frescura` (`en_vivo` si la edad es menor o igual al umbral, `stale` si no). Nunca llevan `unidad_id`, `vehicle_id` ni payload. Nuevas rutas `GET` y `PUT /api/v1/parametros/frescura-posicion` (tracer.52): leen todos los roles internos, escriben solo `administrador` y `coordinador`; el cliente recibe 403.

**Cambios:** pin de `api-client-go` de tracer.51 a tracer.52 (compila sin renombres). `CatalogosPort` gana `ObtenerUmbralFrescura` y `FijarUmbralFrescura`, con adaptador HTTP. Tras la composición actual, si el viaje está en `EN_EMBARQUE`, `EN_TRANSITO`, `EN_DESTINO` o `EN_DESCARGA`, el bff llama a `procesamiento.listarPosicionesViaje` con el Bearer del cliente (tracking verifica que el viaje sea de su empresa, #16.13). El umbral se cachea en el proceso `TTLUmbralFrescura` = 30 s, solo por vencimiento porque el bff no consume `catalogo.actualizado`; el PUT actualiza la caché de la réplica que lo atiende. Si el umbral no se puede leer (error, valor inválido o sin puerto de catalogos), las posiciones salen `stale`, nunca `en_vivo` (#11). Degradación: si procesamiento falla o `Deps.Procesamiento` es nil, el seguimiento responde igual sin `posiciones`, con un log sin datos sensibles. Un viaje fuera de curso no llama a procesamiento. Si procesamiento responde sin posiciones, tampoco se lee el umbral de catalogos. Cuando la lectura del umbral falla queda un log `WARN` (`bff: umbral de frescura no disponible`), para que un rechazo de catalogos al Bearer del cliente no pase en silencio como «todo stale»; el error no se cachea. `posicion` (obsoleta) no se llena: `posiciones` la reemplaza. `Deps` gana `Reloj` (nil usa `time.Now`) para pruebas.

**Pendiente en otros repos:** `core` debe subir los pines de bff y catalogos y adaptar el puerto de catalogos en proceso (`internal/adapters/bff_catalogos.go`) con los dos métodos del umbral. Si catalogos rechaza la lectura con un token de Cliente, el umbral queda no disponible y toda posición sale `stale` (ver el PR).

**Archivos modificados:** `bff.go`, `bff_test.go`, `go.mod`, `go.sum`, `adapters/http/{catalogos.go,catalogos_umbral_test.go}`, `internal/agregacion/{ports.go,handlers.go,posiciones_cliente.go,posiciones_cliente_test.go,catalogos_test.go}` y `CHANGELOG.md`.

## 2026-12-03 12:30 — Posiciones de la escolta de un viaje (DEC-158, DEC-159)

**Para quién:** el panel interno. Nueva ruta `GET /api/v1/viajes/{id}/posiciones` (`listarPosicionesViaje`, tracer.51): la última posición de cada unidad de la escolta, sin `vehicle_id` ni payload. La leen `jefe_operativo`, `administrador`, `monitorista`, `supervisor` y `coordinador`; `reaccion`, `cotizacion`, `ejecutivo` y el cliente reciben 403. Un viaje fuera del alcance de monitorista, supervisor o coordinador responde 404.

**Cambios:** pin de `api-client-go` de tracer.45 a tracer.51 (sin renombres de constantes) y arch-test de CI a v0.1.12, que declara la arista bff→procesamiento. Puerto `ProcesamientoPort` con `PresupuestoProcesamiento` y adaptador HTTP `ProcesamientoHTTP`. `ListarPosicionesViaje` aplica rol (403), valida el id (400), verifica el alcance leyendo el viaje en `operacion` (404, sin llamar a procesamiento) y reenvía. Si `Deps.Procesamiento` es nil responde 503 `degradado`. `core` debe subir el pin de bff y cablear `Deps.Procesamiento` con la URL de tracking, en PR aparte.

**Archivos modificados:** `bff.go`, `ports.go`, `internal/agregacion/{ports.go,flujo_interno.go,posiciones_test.go}`, `adapters/http/{procesamiento.go,procesamiento_test.go}`, `bff_test.go`, `go.mod`, `go.sum`, `.github/workflows/ci.yml`, `README.md` y `CHANGELOG.md`.

## 2026-12-01 12:00 — Solo seis roles leen los GPS (DEC-158 #1)

**Para quién:** el panel interno. `listarGps` responde 403 a `cotizacion` y `ejecutivo`, que antes lo leían por tener audiencia Interna. Lo leen `jefe_operativo`, `monitorista`, `supervisor`, `coordinador`, `administrador` y `reaccion`. El cliente sigue recibiendo 403.

**Cambios:** `ListarGps` llama a `soloRoles` con el mapa `rolesLecturaGps`, el mismo patrón de `rolesLecturaRecursos`. El rol se evalúa antes de llamar a `catalogos`, que no revisa rol. No cambia el contrato ni el pin. Una prueba por rol (`TestListarGpsGuardaDeRol`); la prueba existente de `listarGps` pasa ahora con rol `jefe_operativo`.

**Archivos modificados:** `internal/agregacion/{flujo_interno.go,flujo_interno_g2_test.go}` y `CHANGELOG.md`.

## 2026-12-01 11:22 — Solo el monitoreo descarga el expediente del viaje (DEC-157 #2)

**Para quién:** el panel interno. `descargarViaje` responde 403 al `jefe_operativo`, al `ejecutivo`, a `reaccion` y a `cotizacion`, que antes lo descargaban si el viaje estaba en su alcance (o, en el caso del `jefe_operativo`, siempre). El cliente sigue recibiendo 403.

**Cambios:** `DescargarViaje` llama a `soloMonitoreo`, la misma guarda de los adjuntos y el dashboard (`monitorista`, `supervisor`, `coordinador`, `administrador`). El rol se evalúa antes de llamar a `operacion`; el alcance de cada rol lo sigue resolviendo `operacion`, como en los adjuntos. No cambia el contrato ni el pin. Una prueba por rol en `descarga_test.go`; las pruebas existentes de la descarga pasan ahora con rol `monitorista`.

**Archivos modificados:** `internal/agregacion/{handlers.go,descarga_test.go}` y `CHANGELOG.md`.

## 2026-11-25 13:00 — Afina los permisos del panel interno (DEC-152)

**Para quién:** el Coordinador puede listar, consultar, crear y editar vehículos y custodios. El Jefe Operativo conserva solo lectura; el Supervisor no adquiere acceso.

**Cambios:** `internal/agregacion/roster.go` habilita al Coordinador en las dos guardas. `handlers.go` exige audiencia interna para `listarClientes` sin romper la resolución de nombres de la bandeja (DEC-118). `emergencias.go` exige esa misma audiencia para activar desde el panel y deja la autorización por rol a `mensajeria`. Las pruebas de catálogo, roster y emergencia cubren los permisos y rechazos en los handlers. No cambia el pin de contratos.

**Archivos modificados:** `internal/agregacion/{roster.go,roster_test.go,handlers.go,catalogos_test.go,emergencias.go,emergencia_test.go}` y `CHANGELOG.md`.

## 2026-11-20 13:00 — Solicitudes y su conversación en el bff (tracer.45, ADR 38, DEC-148)

**Para quién:** los dos portales y `pf-svc-core`, cuyos adaptadores en proceso (`BFFOperacionEnProceso`, `BFFMensajeriaEnProceso`) deben implementar los métodos nuevos de los puertos: hasta entonces `core` no compila contra este `bff`. Firmas fijadas en `.scratch/ola-tracer-45-solicitudes/COSTURAS.md` §2 y §3. PR apilado sobre el de adopción de `tracer.45`.

**Comportamiento:**
- 12 operaciones de solicitudes (`/api/v1/solicitudes...`), espejo de `operacion`. El `bff` no replica la máquina de estados: reenvía y conserva el `codigo` del 409 (`transicion_no_permitida`, `fecha_pago_fuera_de_vigencia`, `fecha_hora_servicio_requerida`). No filtra por estado.
- Guardas de audiencia y rol del contrato, con 403 antes de llamar a `operacion`: Cliente crea, rechaza la cotización y cancela; `cotizacion` y `administrador` cotizan, reprograman y confirman el pago; solo `administrador` revierte; `jefe_operativo` y `administrador` aprueban y rechazan; leen la solicitud el Cliente, `cotizacion`, `administrador` y `jefe_operativo`; el histórico, solo personal interno. Sin claims, 401.
- `Solicitud.cliente` (id y nombre desde `catalogos`, un lote por respuesta) solo para audiencia Interno; el Cliente no lo recibe ni dispara lectura de `catalogos`.
- Conversación de la solicitud (`/solicitudes/{id}/conversacion` y `/mensajes`): solo audiencia Cliente, vista recortada igual que la del viaje; cualquier rol interno recibe 403.
- `GET /api/v1/bandeja/solicitudes`: `cotizacion` y `administrador`; el Cliente recibe 403 y los demás roles internos 404, como dice `bff.yaml`.
- `crearViaje`: solo `jefe_operativo` y `administrador`, y además audiencia Interno (un rol de personal en un token de audiencia Cliente recibe 403); el Cliente y el resto reciben 403 (antes lo decidía solo `operacion`).
- Si `catalogos` falla al componer `Solicitud.cliente`, la respuesta sale igual con `cliente.id` y sin `nombre` (el nombre es opcional) y el fallo se registra con `slog.Warn`. Antes era 5xx aun cuando `operacion` ya había confirmado la escritura, y el reintento daba 409/404. Aplica a las seis escrituras internas y a `listarSolicitudes` y `obtenerSolicitud`.
- Hitos de la solicitud: `hitosPorEstadoSolicitud` y `EtiquetaSolicitud` (`internal/tracking`) **no los consume aún ningún handler**, solo las pruebas. Se dejan porque los nombres esperan validación de producto (DEC-148 #32, `TODO(producto)`); su uso depende de esa validación. "En preparación" (hito del viaje) se escribe ahora con acento, igual que "Cotización".

**Cambios:**
- `internal/agregacion/ports.go`: `OperacionPort` +12 y `MensajeriaPort` +4 métodos.
- `internal/agregacion/solicitudes.go` (handlers) y rutas en `bff.go`.
- `adapters/http/solicitudes.go`: adaptadores HTTP. `ListarMensajesSolicitud` y `EnviarMensajeSolicitud` resuelven la conversación por `obtenerConversacionDeSolicitud` y usan su id, bajo un solo presupuesto.
- Pruebas con *fakes* de los puertos y servidores de prueba para los adaptadores; la tabla de rutas suma las 16.

**Verificado:** `go build`, `go vet`, `gofmt`, `go test -race ./...`, `go build ./cmd/api` y `arch-test@v0.1.1` y `@v0.1.10`. Se comprobó que las pruebas de rol fallan si se abre una guarda y que las de `catalogos` caído fallan si se revierte el arreglo. Los adaptadores se prueban con los cinco códigos 409 (`transicion_no_permitida`, `fecha_pago_fuera_de_vigencia`, `fecha_hora_servicio_requerida`, `conversacion_solo_lectura`, `destino_no_es_cotizacion`).

## 2026-11-20 12:00 — Adopta el contrato tracer.45: el viaje nace aprobado y el cliente solo cancela (ADR 38, DEC-148)

**Para quién:** los dos portales (el seguimiento deja de traer `SOLICITADO` y gana `cancelacion_con_penalizacion`) y `pf-svc-core`. Este PR solo recompila y ajusta lo existente; las operaciones de solicitudes van en el PR siguiente.

**Comportamiento:**
- `transicionarViajeCliente`: el cliente solo lleva su viaje a `CANCELADO_POR_CLIENTE`; ya no rechaza la escolta asignada. `operacion` sigue siendo la única autoridad de la arista: el `bff` no agrega guarda (no había ninguna que nombrara los estados retirados) y reenvía.
- `ViajeSeguimiento.cancelacion_con_penalizacion` se copia de `Viaje.cancelacion_con_penalizacion` de `operacion` (ausente se lee como `false`).
- Hitos del viaje: sin `SOLICITADO` ni los rechazos; `CANCELADO_POR_CLIENTE` es "Servicio cancelado".
- Hitos de la etapa de la solicitud (DEC-148 #32) en una sola tabla, `hitosPorEstadoSolicitud` (`EtiquetaSolicitud`). **Nombres sin validar** (`TODO(producto)`); "Cotización vencida" para `VENCIDA` es propuesta mía, DEC-148 no la nombra.
- `Conversacion.tipo` y `Conversacion.sin_respuesta` se espejan en la vista interna de la conversación y de la bandeja.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` de `tracer.43` a `v0.1.0-tracer.45`. El código de producción solo rompió en `internal/tracking` (constantes de `estados` retiradas); el resto de roturas estaba en pruebas (`opclient.CANCELADO`, `SOLICITADO`, ...).
- `internal/tracking/tracking.go`: mapa del viaje sin estados retirados, tabla de la solicitud y `Componer` con la marca de penalización.
- `internal/agregacion/handlers.go`, `ports.go`, `bff.go`: comentarios y `aConversacion` con `Tipo` y `SinRespuesta`.
- Pruebas: `tracking_test.go` (exhaustiva sobre `estados.EstadosViaje` y `EstadosSolicitud`, marca de penalización), `handlers_test.go`, `emergencia_test.go` (terminales ahora `CERRADO` y `CANCELADO_POR_CLIENTE`), `bandeja_test.go`.

**Verificado:** `go build`, `go vet`, `gofmt`, `go test ./...` (también `-race`), `go build ./cmd/api` y `arch-test@v0.1.1` (el del CI) y `@v0.1.10`.

## 2026-11-19 — `obtenerMiAlcance`: el usuario lee su propio alcance (tracer.43, DEC-149 #24)

**Para quién:** el panel interno, que distingue "sin clientes asignados" de "sin viajes" (B-04), y `pf-svc-core`, cuyo adaptador en proceso debe implementar el método nuevo del puerto.

**Comportamiento:**
- `GET /api/v1/sesion/alcance` (`obtenerMiAlcance`): `{"clientes_efectivos_ids": [...]}` del llamante. Sin id: `identidad` resuelve al sujeto por el token.
- Lo leen `monitorista`, `supervisor` y `coordinador`; otro rol (el Cliente incluido) responde 403 sin tocar `identidad`, y sin claims, 401. La lista vacía sale como `[]`.
- Los errores de `identidad` conservan su status y `codigo`.

**Cambios:**
- `go.mod`: `api-client-go` de `tracer.42` a `v0.1.0-tracer.43`. Sin constantes de enum renombradas.
- `IdentidadGobierno` (puerto) gana `ObtenerMiAlcance(ctx)`. **Quien lo implemente debe añadirlo:** el adaptador en proceso de `core` (`BFFIdentidadEnProceso`) y el HTTP (`IdentidadHTTP`, ya hecho aquí).
- Pruebas: handler por rol (200 o 403 para cada rol de `roles.Todos`, 401 sin claims, `[]`, código de identidad), adaptador HTTP (ruta `/api/v1/alcances/propio`, Bearer del usuario, 403) y la ruta en la tabla de contrato.

**Verificado:** `go build`, `go vet`, `gofmt`, `go test ./...` y `arch-test@v0.1.10`. Las pruebas nuevas fallaban antes de implementar.

## 2026-11-18 — `obtenerAsignacion` responde 403 a `ejecutivo` y `reaccion` (DEC-149 #23)

**Para quién:** el panel interno. La ficha técnica (`/viajes/$id/ficha`) ya no carga para esos dos roles, igual que la lista y el detalle internos (DEC-149 #16).

**Cambios:**
- `GET /api/v1/viajes/{id}/asignacion`: `403` a `ejecutivo` y `reaccion` antes de tocar `operacion`, con `rechazarSinViajes`. El detalle de emergencia de Reacción no cambia: llama al puerto de `operacion` desde el `bff`, sin pasar por esta ruta.
- `TestObtenerAsignacion`: casos 403 de ambos roles (fallaban con 502 antes del cambio). El caso "sin asignación" pasa a `jefe_operativo`.

**Verificado:** `go test ./...`, `go vet`, `gofmt` y `arch-test@v0.1.10` en verde.
## 2026-11-18 14:22 — Alcance del monitoreo por cliente en el bff (tracer.41 y tracer.42, DEC-149)
**Para quién:** el panel interno (`/roster`, bandeja de viajes, administración) y `pf-svc-core`, que debe cablear `FijarClientesSujeto` en proceso.
**Comportamiento:**
- `fijarClientesSujeto` (`PUT /api/v1/sujetos/{id}/alcance/clientes`): escriben `administrador` y `jefe_operativo`; otro rol, 403 sin tocar puertos. El `bff` lee los clientes en un solo lote de `catalogos` (`listarClientes?ids`); uno inexistente o desactivado es 400, nombra al cliente y no llega a `identidad` (DEC-149 #21). Sin `clientes_ids`, 400; la lista vacía no consulta `catalogos`. Los 409 de `identidad` (`rol_sin_alcance`) llegan con su `codigo`. `fijarUnidadesSujeto` sigue igual (deprecada).
- `obtenerAlcanceSujeto` espeja `clientes_ids` y `clientes_efectivos_ids`.
- Unidades del roster: `cliente_id` en crear, obtener, modificar y listar. En `modificarUnidad`, `"cliente_id": null` quita el cliente y la propiedad ausente no lo toca. Antes de este cambio, con el tipo generado de `tracer.41`, el adaptador HTTP mandaba `null` en todo PATCH sin el campo y le quitaba el cliente a la unidad.
- `listarViajes` responde `ViajeResumen` (`id`, `estado`, `origen`). Para la audiencia Interno agrega `cliente` (`id` y `nombre` de `catalogos`, o solo `id` si no está) y `unidades` (`id` y `economico` del vehículo; vacío sin escolta). Para el Cliente omite los dos (DEC-149 #14). La fila ya no trae los campos de `operacion` que no están en `ViajeResumen` (`cliente_id`, `destinos`, `creado_en`, ...); los dos portales solo usan `id`, `estado` y `origen`.
- `ejecutivo` y `reaccion`: 403 en `listarViajes` y `obtenerViajeInterno`, sin llegar a `operacion` (DEC-149 #16). `obtenerEmergencia` sigue componiendo el viaje del caso con el token de Reacción. Fuera de alcance, el 404 de `operacion` se propaga.
**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `tracer.40` → `tracer.42`. Compiló sin renombrados.
- `internal/agregacion/ports.go`: `FijarClientesSujeto` en `IdentidadPort`.
- `internal/agregacion/administracion.go`: handler `FijarClientesSujeto`; `rolesMisUnidades` pasa a `rolesMisClientes`.
- `internal/agregacion/handlers.go`: `rolesSinViajes`, `rechazarSinViajes`, `ListarViajes` con `componerResumenInterno` (`shortcut`: una lectura de escolta por viaje de la página; clientes y vehículos por lote).
- `internal/agregacion/flujo_interno.go`: 403 en `ObtenerViajeInterno`; `cliente_id` en la unidad legible; `GuardarFicha` usa `campoNulo`.
- `internal/agregacion/roster.go`: `campoNulo` y la traducción de `null` a `&uuid.Nil` en `ModificarUnidad`.
- `adapters/http/identidad_gobierno.go`: `FijarClientesSujeto`.
- `adapters/http/operacion.go`: `ModificarUnidad` arma el cuerpo con `cuerpoUnidadModificacion` (nil omite, `uuid.Nil` manda null).
- `bff.go`: ruta `PUT /api/v1/sujetos/{id}/alcance/clientes`.
- Pruebas: `TestFijarClientesSujetoValidaCatalogos`, `TestObtenerAlcanceSujetoEspejo`, `TestUnidadClienteId`, `TestListarViajesInternoComponeClienteYUnidades`, `TestListarViajesEscoltaFallida`, `TestListarViajesClienteOmiteClienteYUnidades`, `TestEjecutivoYReaccionSinViajes`, `TestReaccionSigueViendoElViajeDeSuCaso`; por HTTP, `TestFijarClientesSujetoPorHTTP`, `TestModificarUnidadClienteIdPorHTTP`, `TestListarViajesInternoPorHTTP`, `TestObtenerViajeInternoFueraDeAlcancePorHTTP` y un caso `rol_sin_alcance` en `TestGobiernoConservaCodigoPorHTTP`; la ruta nueva en `TestRutasMontadasContraContrato`; `fijarClientesSujeto` en `TestAdministracionPermisos`.
**Verificación:** `gofmt -l .` vacío, `go vet ./...`, `go build ./...`, `go build ./cmd/api`, `go test -count=1 ./...` y `arch-test@v0.1.1` en verde. 11 mutaciones (403 en lista y detalle, rol `reaccion`, audiencia, nombre y económico, 404 de escolta, cliente inexistente y desactivado, null en el handler, cuerpo del adaptador) hacen fallar al menos una prueba cada una.
**Pendiente fuera de este repo:** `pf-svc-core` implementa `FijarClientesSujeto` en su adaptador en proceso de identidad y sube los pins (hoy en `-d`: contratos `tracer.40`, `bff` `v0.1.21`, `identidad` `v0.1.6`, `operacion` `v0.1.20`; hacen falta contratos `tracer.42`, `identidad` `v0.1.7`, `operacion` `v0.1.21` y el tag del `bff` que salga de este PR).

## 2026-11-13 18:10 — La emergencia también se admite en EN_DESTINO y EN_DESCARGA
**Para quién:** el portal del cliente y el panel interno. Corrección de la regla anterior: la emergencia se puede activar durante todo el recorrido del viaje, no solo en `EN_TRANSITO`.
**Comportamiento:**
- Las dos activaciones admiten `EN_TRANSITO`, `EN_DESTINO` y `EN_DESCARGA` (bucle de paradas, ADR 19 y DEC-013). `EN_EMBARQUE` queda fuera: es previo al recorrido y solo sale hacia `EN_TRANSITO`. Cualquier otro estado no terminal responde 409 `viaje_no_admite_emergencia`; los terminales siguen en 409 `viaje_en_estado_terminal`.
- El mensaje del 409 nombra los tres estados permitidos.
**Cambios:**
- `internal/agregacion/emergencias.go`: nueva `admiteEmergencia`, que compara contra `estados.EstadoEnTransito`, `EstadoEnDestino` y `EstadoEnDescarga` del paquete generado. `rechazarEmergencia` la usa en lugar de comparar solo con `EN_TRANSITO`.
- `internal/agregacion/emergencia_test.go`: `EN_EMBARQUE` espera 409 sin llamar a `mensajeria`; `EN_TRANSITO`, `EN_DESTINO` y `EN_DESCARGA` esperan 201.
**Verificación:** `gofmt`, `go vet`, `go test -count=1 ./...` y `arch-test@v0.1.1` en verde.
## 2026-11-13 17:16 — La emergencia solo se activa con el viaje EN_TRANSITO
**Para quién:** el portal del cliente y el panel interno. Una llamada directa a `activarEmergenciaCliente` o `activarEmergenciaInterno` ya no puede crear un caso con el viaje en `SOLICITADO`, `ASIGNADO`, `EN_EMBARQUE` u otro estado que no sea `EN_TRANSITO`.
**Comportamiento:**
- Las dos activaciones leen el viaje una sola vez. Si es terminal, responden 409 `viaje_en_estado_terminal` (sin cambios, DEC-135 #5). Si no es terminal pero tampoco `EN_TRANSITO`, responden 409 `viaje_no_admite_emergencia`, con el id y el estado del viaje en el mensaje. Ninguna de las dos llama a `mensajeria` cuando falla la guarda.
- Con el viaje en `EN_TRANSITO` todo sigue igual: 201 al crear y 200 en la reentrega.
- La regla contradice DEC-027 #8, el ADR 21 y E7-HU-029 (activar en cualquier estado no terminal). Está decidida por el usuario y pendiente de registro como DEC.
**Cambios:**
- `internal/agregacion/emergencias.go`: `rechazarViajeTerminal` pasa a `exigirViajeAdmiteEmergencia`. Compara contra `estados.EstadoEnTransito` del paquete generado, sin copiar el literal. Se conserva el `shortcut` de DT-16 (carrera entre la lectura y la activación).
- `internal/agregacion/emergencia_test.go`: en `TestActivarEmergenciaViajeTerminalEs409`, `SOLICITADO` ahora espera 409 `viaje_no_admite_emergencia` sin llamar a `mensajeria`, y se agrega un caso `EN_TRANSITO` que espera 201.
- `go.mod` no cambia: sigue en `tracer.40`.
**Pendiente:** el contrato aún no publica el 409 nuevo (hace falta un tracer posterior; `tracer.41` es del alcance por cliente). El nombre `viaje_no_admite_emergencia` no está confirmado. Al publicar el tracer hay que subir el pin, y `pf-svc-core` (que fija `pf-svc-bff v0.1.21`) necesitará el tag nuevo del `bff`.
**Verificación:** `gofmt`, `go vet ./...`, `go build ./...` y `go test -count=1 ./...` en verde. No se ejecutó `arch-test`.

## 2026-11-10 14:05 — Administración de usuarios, alcance y organizaciones (tracer.40, E8-T19)

**Para quién:** el panel interno. El Administrador ya puede listar, buscar, dar de alta, editar, desactivar y reactivar usuarios, cambiarles el rol, revocarles la sesión con motivo, fijar "mis unidades" de un Monitorista y los subordinados de un Supervisor o Coordinador, y administrar organizaciones cliente (alta, listado, edición y desactivación terminal). El Jefe Operativo lee Monitoristas, lee su alcance y fija "mis unidades" desde `/roster`.

**Comportamiento:**
- 15 operaciones del tag `administracion` de `bff.yaml`. Escribe solo `administrador`; `fijarUnidadesSujeto` también `jefe_operativo`. El `jefe_operativo` lee `listarSujetos` solo con `rol=monitorista` (sin filtro u otro rol, 403) y `obtenerAlcanceSujeto`. Cualquier otro rol, Cliente incluido, 403 antes de tocar un puerto.
- Usuarios y alcance reenvían a `identidad` con los claims en el ctx y conservan su status y `codigo`: 403 `autoescalamiento`; 409 `rol_igual`, `sujeto_desactivado`, `ultimo_administrador`, `rol_cruza_audiencia`, `rol_sin_alcance`, `subordinado_rol_invalido` y `subordinado_con_superior`.
- `UsuarioAdmin`: `es_propio` compara `idp_subject` con el `sub` del token (sin `idp_subject`, false). `organizacion` sale solo para un usuario con rol `cliente`, con el nombre de `catalogos`; en listas, una sola lectura por lote (`listarClientes?ids`). Los opcionales sin dato se omiten.
- `altaSujeto` (B-7): `organizacion_id` obligatorio para `cliente` y prohibido para un rol interno (400). La organización debe ser un tenant `cliente` (si no, 400) y estar activa (si no, 409 `organizacion_desactivada`). Un rol interno va al único tenant `interno`; si no hay exactamente uno, 503.
- `fijarUnidadesSujeto`: cada unidad se busca en el roster de `operacion` antes de llamar a `identidad`; una inexistente es 400 y nombra la unidad. Sin `unidades_ids`, 400.
- `revocarSesionesSujeto`: sin `motivo`, 400.
- Organizaciones (DEC-144 #2): `crearOrganizacion` escribe primero en `catalogos` y después en `identidad`, con el `id` del cuerpo o uno generado. El listado sale de los tenants, así que un alta a medias no aparece y reintentar con el mismo id la completa. Responde 201 también al completar o repetir, como fija el contrato. Si el tenant está desactivado, 409 `organizacion_desactivada`. `actualizarOrganizacion` exige tenant activo (404 si no existe, 409 si está desactivado) y no toca el estado. `desactivarOrganizacion` desactiva el tenant y después el expediente; repetirla completa una a medias.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `tracer.39` → `tracer.40`. Compiló sin renombrados.
- `internal/agregacion/ports.go`: 14 métodos de gobierno y tenants en `IdentidadPort` (mismas firmas que `identidad.Consultas().Gobierno()`); `CrearCliente` y `ActualizarCliente` en `CatalogosPort`. `pf-svc-core` debe implementarlos en proceso.
- `internal/agregacion/administracion.go`: los 15 handlers, la composición de `UsuarioAdmin` y `Organizacion`, y la lectura completa de tenants (`shortcut`: identidad no expone `obtenerTenant`).
- `internal/errores/errores.go`: `DeRespuesta` conserva el `codigo` de un 403, como ya hacía con el 409.
- `adapters/http/identidad_gobierno.go`, `adapters/http/catalogos.go`: los reenvíos HTTP; 403 y 409 de `identidad` conservan su `codigo` y `crearTenant`/`crearCliente` distinguen 201 de 200.
- `bff.go`: 15 rutas.
- Pruebas: `TestAdministracionPermisos` (8 roles × 17 casos), `TestAdministracionSinClaimsEs401`, `TestAdministracionClaimsLleganAIdentidad`, `TestUsuarioAdminComposicion`, `TestListarSujetosOrganizacionesPorLote`, `TestAltaSujeto`, `TestRevocarSesionesSujeto`, `TestFijarUnidadesSujetoValidaRoster`, `TestObtenerAlcanceSujetoEspejo`, `TestAdministracionConservaCodigo`, `TestCrearOrganizacion`, `TestListarOrganizaciones`, `TestActualizarOrganizacion`, `TestDesactivarOrganizacion`, `TestDeRespuesta403ConservaCodigo`; por HTTP, `TestGobiernoConservaCodigoPorHTTP` y `TestAltasIdempotentesPorHTTP`; las 15 rutas en `TestRutasMontadasContraContrato`.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go build ./...`, `go build ./cmd/api`, `arch-test@v0.1.1` y `go test -count=1 ./...` en verde. 28 mutaciones (una por regla: permisos, `es_propio`, organización, B-7, roster, motivo, orden e idempotencia de organizaciones, claims en el ctx, `codigo` del 403 en el adaptador) compilan y hacen fallar al menos una prueba cada una.

**Pendiente fuera de este repo:** `catalogos` no atiende hoy `listarClientes?ids` (ni por HTTP ni en proceso), así que en las listas la organización de un cliente puede salir ausente hasta que lo haga o hasta que el adaptador en proceso de core la resuelva.

## 2026-11-09 13:24 — `/roster` y vehículos y custodios de `/catalogos` (tracer.39, E8-T21, DEC-142)

**Para quién:** el panel interno. El Jefe Operativo y el Administrador ya pueden dar de alta, ver y editar unidades del roster (incluido activar y desactivar) por el `bff`; el Administrador da de alta y edita vehículos y custodios, y el Jefe Operativo los lee para armar unidades. La ficha técnica lee la escolta de SU viaje con `obtenerAsignacion` en lugar de pedir el roster completo, que responde 403 al monitorista.

**Comportamiento:**
- `POST /api/v1/unidades` (`crearUnidad`), `GET`/`PATCH /api/v1/unidades/{id}` (`obtenerUnidad`/`modificarUnidad`) → `operacion`. Audiencia Interna (Cliente 403); el rol lo decide `operacion`. Responden la `Unidad` legible (vehículo y custodios de `catalogos`, como `listarUnidades`). Los 409 `vehiculo_en_otra_unidad`, `custodio_en_otra_unidad` y `unidad_con_reserva_vigente` llegan con su `codigo`. El cuerpo se decodifica estricto, como en `operacion`: mandar `tipo` es 400.
- `GET /api/v1/viajes/{id}/asignacion` (`obtenerAsignacion`) → `operacion.obtenerAsignacion` con unidades legibles. Cualquier rol interno; Cliente 404 sin tocar ningún puerto; sin asignación, `unidades: []`.
- `/api/v1/vehiculos` y `/api/v1/custodios` (`listar*`, `crear*`, `obtener*`, `actualizar*`) → `catalogos`. `catalogos` no revisa rol, así que el `bff` aplica la guarda: leen `jefe_operativo` y `administrador`; escribe solo `administrador`; cualquier otro rol, Cliente incluido, 403 antes de llamar.
- Alta de vehículo sin `cliente_id` (DEC-143): si el llamante lo manda, se descarta y no llega a `catalogos`.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `tracer.38` → `tracer.39`. Compiló sin renombrados: el `bff` no usaba ninguna de las constantes que el generador prefijó.
- `internal/agregacion/ports.go`: `CrearUnidad`, `ObtenerUnidad` y `ModificarUnidad` en `OperacionPort`; `ListarVehiculos`, `CrearVehiculo`, `ActualizarVehiculo`, `ListarCustodios`, `CrearCustodio` y `ActualizarCustodio` en `CatalogosPort`. `pf-svc-core` debe implementarlos en sus adaptadores en proceso.
- `internal/agregacion/roster.go`: los 12 handlers, las tablas de roles de vehículos y custodios y `decodificarEstricto`.
- `internal/agregacion/flujo_interno.go`: `unidadesLegibles` (lo comparten `listarUnidades` y `obtenerAsignacion`).
- `internal/agregacion/monitoreo.go`: `soloMonitoreo` delega en `soloRoles`, la misma guarda que usan vehículos y custodios.
- `adapters/http/operacion.go`, `adapters/http/catalogos.go`: los reenvíos HTTP; los 409 conservan su `codigo`.
- `bff.go`: 12 rutas.
- Pruebas: `TestUnidadLegibleEnCrearObtenerModificar`, `TestUnidadesPropaganConflictoConCodigo`, `TestCrearUnidadCampoFueraDeContratoEs400`, `TestUnidadesClienteEs403`, `TestRecursosGuardaDeRol`, `TestCrearVehiculoDescartaClienteId`, `TestObtenerAsignacion`; por HTTP con servidor de prueba, `TestUnidades409ConservanCodigoPorHTTP` y `TestCrearVehiculoNoReenviaClienteId`; las 12 rutas en `TestRutasMontadasContraContrato`.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go build ./...`, `go test -count=1 ./...` y `arch-test@v0.1.1` en verde. Nueve mutaciones (aplanar el 409 en el adaptador, quitar la guarda de escritura o de lectura, reenviar `cliente_id`, responder la unidad sin componer, `obtenerAsignacion` sin legibles o con 403 al Cliente, decodificado laxo) hacen fallar al menos una prueba cada una.

## 2026-11-06 14:20 — `listarUnidades` trae el vehículo y los custodios legibles (tracer.38, DT-19)

**Para quién:** el panel interno. En "Asignar escolta", el alta de viaje y la ficha técnica, cada unidad del roster se mostraba como UUID de vehículo y de custodios. Ahora cada unidad de `GET /api/v1/unidades` trae `vehiculo` (`economico`, `placas`) y `custodios` (`id`, `nombre`) leídos de `catalogos`, como ya lo hace la escolta del detalle de Reacción (DEC-121). Si el vehículo o un custodio ya no está en el catálogo, se omite y el panel muestra el id. Otro error de `catalogos` hace fallar la lista.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `tracer.37` → `tracer.38`.
- `internal/agregacion/flujo_interno.go`: `ListarUnidades` arma `bffclient.PaginaUnidades` con `unidadLegible`. Lleva un `shortcut` por la lectura por vehículo y por custodio (N+1, en proceso dentro de core).
- Pruebas: `TestListarUnidadesLegibles` (nombres, lo borrado del catálogo se omite, `catalogos` caído → 503). La prueba de tabla del flujo interno recibe un `fakeCatalogos` vacío.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go test -count=1 ./...` y `arch-test` en verde. En core con esta rama, recorrido en navegador con Keycloak real 29/29: el modal muestra "P-101 · ABC-1234 / Ana López, Juan Pérez".

## 2026-11-05 16:00 — `listarViajes` reenvía el filtro `estado`

**Para quién:** los dos portales. El filtro por estado de "Mis viajes" (portal del cliente) y de la bandeja del panel mandaba `?estado=`, pero el handler solo reenviaba el `cursor` a `operacion`, así que la lista salía completa con cualquier filtro. Ahora `estado` se reenvía y `operacion` filtra (ya lo soportaba). Sin el parámetro, la lista es la de siempre.

**Cambios:**
- `internal/agregacion/handlers.go`: `ListarViajes` reenvía `estado` en `ListarViajesParams`.
- `internal/agregacion/handlers_test.go`: la prueba del handler también afirma el `estado` reenviado; falla sin el cambio.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go test -count=1 ./...` y `arch-test` en verde.

## 2026-11-04 18:30 — Flujo interno del panel, grupo 2: roster, fecha/hora, incidencias, ficha y GPS

**Para quién:** el panel interno. El jefe operativo ya puede leer el roster y completar la fecha/hora del servicio antes de aprobar; el monitoreo, leer y guardar la ficha técnica, elegir GPS del catálogo y ver el histórico de incidencias. Todo por el `bff`, que es la única puerta pública.

**Resumen:** sirve las 6 operaciones de `bff.yaml` (`tracer.37`) que estaban en el contrato sin código. Mismo patrón que las 10 del PR #59: audiencia Interna antes de reenviar (un Cliente recibe 403), Bearer propagado, vista sin recortar y errores por `escribirError`, así que los 409 conservan su `codigo`.

**Comportamiento:**
- `GET /api/v1/unidades` (`listarUnidades`) → `operacion.listarUnidades`. Roles: los decide `operacion` (jefe_operativo, administrador).
- `PATCH /api/v1/viajes/{id}/fecha-hora` (`completarFechaHora`) → `operacion.completarFechaHora` y recompone `ViajeDetalle` con `obtenerViaje`, como `fijarEta`. Un viaje terminal responde 409 `viaje_en_estado_terminal`.
- `GET /api/v1/viajes/{id}/incidencias` (`listarIncidencias`) → histórico `en_atencion` y `resuelta`, con `tipo_interno` crudo.
- `GET`/`PATCH /api/v1/viajes/{id}/ficha` (`obtenerFicha`/`guardarFicha`). El `PATCH` replica el handler de `operacion` v0.1.17: campo desconocido es 400, y `"tracto": null` viaja como `&Tracto{}` (borrar) mientras que la propiedad ausente queda `nil` (no tocar).
- `GET /api/v1/gps` (`listarGps`) → `catalogos.listarGps`, solo activos.

**Cambios:**
- `internal/agregacion/ports.go`: 5 métodos en `OperacionPort` y `ListarGps` en `CatalogosPort`. `pf-svc-core` debe implementarlos en sus adaptadores en proceso.
- `internal/agregacion/flujo_interno.go`: los 6 handlers.
- `adapters/http/operacion.go`, `adapters/http/catalogos.go`: los reenvíos HTTP. `GuardarFicha` arma el cuerpo a mano (`cuerpoFicha`): el tipo generado serializa `Tracto` nil como `"tracto": null`, que `operacion` leería como borrar.
- `bff.go`: 6 rutas. `bff_test.go`: las 6 en la prueba ruta↔operationId.
- Pruebas: la tabla del flujo interno suma 5 casos (reenvío con Interna y 403 con Cliente); `flujo_interno_g2_test.go` cubre tracto null/ausente, campo desconocido, 409 de fecha/hora y `listarGps`; `passthrough_test.go` cubre el cuerpo que sale hacia `operacion`.

**Verificación:** `gofmt` limpio, `go vet ./...`, `go build ./...`, `go test -race ./...`, `arch-test` v0.1.1 en verde. Mutación: sin la detección del null, o con `json.Marshal` del tipo generado en el adaptador, las pruebas de tracto fallan.

**Archivos modificados:**
- `bff.go`, `bff_test.go`, `internal/agregacion/ports.go`, `internal/agregacion/flujo_interno.go`, `internal/agregacion/flujo_interno_test.go`, `internal/agregacion/flujo_interno_g2_test.go` (nuevo), `internal/agregacion/handlers_test.go`, `internal/agregacion/catalogos_test.go`, `adapters/http/operacion.go`, `adapters/http/catalogos.go`, `adapters/http/passthrough_test.go`, `CHANGELOG.md`

## 2026-11-04 16:40 — platform-go v0.1.9 y el cuerpo de error ya no filtra la causa interna

**Para quién:** los frontends y quien llama al `bff` con un token. Cambian dos cosas que observan:
- Un token verificado que no trae claim `audiencia` ni `rol` ahora recibe 401 `no_autorizado`; antes se tomaba como audiencia Interno, que no se acota por tenant (DEC-129). Con `audiencia` explícita, rol `cliente` o un rol interno, nada cambia.
- El `mensaje` de un error ya no trae la causa envuelta. `escribirError` escribía `err.Error()`, y `PlatformError.Error()` concatena la causa: texto de Postgres o el cuerpo de un aguas-abajo llegaban al cliente.

**Cambios:**
- `go.mod`/`go.sum`: `pf-pkg-platform-go` v0.1.8 → v0.1.9 (PR #41 de platform-go).
- `internal/agregacion/handlers.go`: `escribirError` emite `mensajePublico(err)`, el `Message` del `PlatformError` más externo, y `"error interno"` para un error fuera de la taxonomía. Mismo criterio que `boundary.WriteError` de `mensajeria`. `codigo` sigue saliendo de `platformerrors.CodigoDe`, así que los 409 conservan su código de máquina (#69). Es el único escritor de errores del bff: todos los handlers de `agregacion` pasan por él.
- `internal/agregacion/escribir_error_test.go` (nuevo): Roto con causa envuelta, Degradado envuelto con `%w`, error ajeno y 409 con código de máquina; el cuerpo se compara exacto. Las dos primeras fallan sin el arreglo (se ve el texto de Postgres en el cuerpo).

**Verificación:** `gofmt` limpio, `go vet ./...`, `go build ./...` (incluye `./cmd/...`), `go test -race ./...`, `arch-test` (v0.1.1 del CI y v0.1.9) en verde. Ninguna prueba arma un token sin rol contra el `auth.Verifier` real, así que no se tocó ningún fixture.

## 2026-11-04 16:35 — Los 409 de mensajeria conservan su código por HTTP

**Para quién:** los frontends, cuando el `bff` corre separado de `mensajeria` (carril HTTP, sin `core`).

**Resumen:** el adaptador HTTP de `mensajeria` traducía todo error con `errores.DeStatus`, que pierde el código de máquina del cuerpo, así que un 409 llegaba como `"conflicto"`. Ahora, igual que el adaptador de `operacion`, conserva el código del cuerpo `Error` (`emergencia_cerrada`, `conflicto_version_reclamo`, `conversacion_solo_lectura`, `stream_resync_required`, `transicion_invalida`). Va de la mano de `pf-svc-mensajeria` #57, que es quien empieza a emitir esos códigos.

**Cambios:**
- `adapters/http/mensajeria.go`: `deMensajeria` lee el `codigo` del cuerpo en un 409 y llama a `errores.DeRespuesta`. Lo usan los 25 reenvíos a `mensajeria` (`mensajeria.go` y la parte de `mensajeria` de `emergencias_por_id.go`). Un 409 sin código deja el conflicto genérico; los demás status no cambian.
- `adapters/http/mensajeria_test.go`: `TestMensajeriaConservaCodigoDel409` (409 con código, 409 sin código, 403).

**Archivos modificados:**
- `adapters/http/mensajeria.go`, `adapters/http/emergencias_por_id.go`, `adapters/http/mensajeria_test.go`, `CHANGELOG.md`

## 2026-11-04 15:12 — Emergencias del monitoreo y bandeja de Reacción (E8-T18, `tracer.37`)

**Para quién:** el panel interno. El monitoreo ya puede listar, activar y anotar casos desde el viaje, y Reacción tiene su bandeja y el detalle del caso con el viaje y la escolta. También el portal cliente: activar sobre un viaje terminal ahora responde 409 y la reentrega 200.

**Resumen:** sirve las 3 rutas del monitoreo de `tracer.37` (DEC-135) y las 8 por id de `tracer.34` (DEC-121), que estaban en el contrato sin código. Los roles los revisa `mensajeria`; el `bff` propaga el Bearer.

**Comportamiento:**
- `GET /api/v1/panel/viajes/{id}/emergencias` (`listarEmergenciasViaje`): recorta cada caso a `EmergenciaViaje` (id, estado, activada_en), incluidos los cerrados. Antes la ruta existía sin contrato y devolvía el caso completo.
- `POST /api/v1/panel/viajes/{id}/emergencias` (`activarEmergenciaInterno`) y `POST /api/v1/panel/viajes/{id}/emergencias/{eid}/notas` (`agregarNotaEmergenciaInterno`): nuevas.
- Las dos activaciones (cliente y monitoreo) leen el viaje y responden 409 `viaje_en_estado_terminal` en `CERRADO`, `CANCELADO`, `RECHAZADO_POR_AI27` y `RECHAZADO_POR_CLIENTE` sin llamar a `mensajeria` (DEC-135 #5). Queda una carrera entre la lectura y la activación (DT-16). Responden 201 al crear y 200 en la reentrega; antes la ruta de cliente siempre respondía 201.
- `/api/v1/panel/emergencias...`: bandeja, notas, reclamar, liberar (204), transferir, resolver y cerrar reenvían a la operación homónima de `mensajeria`.
- `GET /api/v1/panel/emergencias/{eid}` (`obtenerEmergencia`) compone `DetalleEmergenciaReaccion`: el caso de `mensajeria`, el viaje de `operacion` (estado, origen, destinos, fechas, ETA), el nombre del cliente de `catalogos` y la escolta de `operacion.obtenerAsignacion` con el económico y las placas del vehículo y el nombre y teléfono de cada custodio de `catalogos`. Sin `viaje_id`. Si falla cualquier lectura, el detalle falla: Reacción no recibe una escolta incompleta como si fuera la real.

**Cambios:**
- `internal/agregacion/ports.go`: `MensajeriaPort.ActivarEmergencia` devuelve además `idempotente`; 8 métodos por id; `OperacionPort.ObtenerAsignacion`; `CatalogosPort.ObtenerCliente`, `ObtenerVehiculo` y `ObtenerCustodio`.
- `internal/agregacion/emergencias.go`: handlers nuevos, `rechazarViajeTerminal` y la composición del detalle. `handlers.go`: `ActivarEmergenciaCliente` usa la misma activación; se retira `ListarEmergenciasPanel`.
- `adapters/http/emergencias_por_id.go`: los métodos HTTP nuevos; `adapters/http/mensajeria.go`: `ActivarEmergencia` distingue 200 de 201.
- `bff.go`: rutas nuevas. Las cinco acciones por viaje de E7 (sin contrato) se conservan.
- `go.mod`: `api-client-go` `v0.1.0-tracer.36` → `v0.1.0-tracer.37`.
- Pruebas: fila mínima sin origen ni actor; 409 en los 4 estados terminales por las dos rutas sin llamar a `mensajeria`, y 201 en `SOLICITADO`; 200 en la reentrega; detalle con viaje, cliente y escolta, y error si falta un custodio.

**Archivos modificados:**
- `internal/agregacion/ports.go`, `emergencias.go`, `handlers.go`, `emergencia_test.go`, `handlers_test.go`, `catalogos_test.go`
- `adapters/http/emergencias_por_id.go`, `adapters/http/mensajeria.go`
- `bff.go`, `go.mod`, `go.sum`, `CHANGELOG.md`

## 2026:11:03 — reporteViajes acepta en_curso (E8-T17, DT-10)

**Para quién:** el panel interno, cuyo dashboard abre con «viajes en curso». Apilado sobre la rama de E8-T17 (el dashboard y la evidencia); sube el pin a `tracer.36`.

**Resumen:** `GET /api/v1/reportes/viajes` acepta el parámetro `en_curso` y hace `desde`/`hasta` opcionales, reenviándolos a `reportes`. El `bff` NO valida la combinación (que sin `en_curso` el rango sea obligatorio): esa regla vive en `reportes`, única autoridad; el `bff` solo parsea formatos y reenvía. Un formato inválido (fecha que no es RFC 3339, `en_curso` no booleano) sí es 400 local, sin tocar el puerto. `reporteEstados` no cambia: sigue exigiendo el rango con `periodoDe`.

**Cambios:**
- `go.mod`/`go.sum`: `pf-pkg-contracts` `tracer.35` → `tracer.36`. El salto rompió la firma: `ReporteViajesParams.Desde`/`.Hasta` pasan a `*MarcaTiempo` y se añade `EnCurso *bool`; se ajusta la construcción del param.
- `internal/agregacion/monitoreo.go`: `ReporteViajes` usa `reporteViajesParamsDe` (desde/hasta opcionales + en_curso) en vez de `periodoDe`. Nuevos `reporteViajesParamsDe` y `fechaOpcionalRFC3339`.
- Pruebas: `monitoreo_test.go` del handler (reenvío de `en_curso` sin rango; formatos inválidos → 400 sin tocar el puerto; se retira el test que exigía rango, ahora responsabilidad de `reportes`) y `adapters/http/monitoreo_test.go` (param con punteros).

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go build ./cmd/api`, `go test ./...` y `arch-test` (v0.1.1) en verde.

## 2026:11:03 — Dashboard de monitoreo y evidencia del viaje por el bff (E8-T17)

**Para quién:** el panel interno (E8-T17), que solo habla con el `bff`. Hasta ahora el tablero de monitoreo y la evidencia del viaje no tenían ruta en el `bff`; con esta ola el frontend puede subir su pin y construir contra rutas reales.

**Resumen:** sube el pin de `pf-pkg-contracts` de `tracer.31` a `tracer.35` y monta las cinco operaciones nuevas de `bff.yaml`: `reporteViajes` (`GET /api/v1/reportes/viajes`) y `reporteEstados` (`GET /api/v1/reportes/estados`), reenvíos a `reportes`; `listarAdjuntos` (`GET /api/v1/viajes/{id}/adjuntos`), `crearIntencionSubidaAdjunto` (`POST .../adjuntos/intenciones-subida`, 201) y `descargarAdjunto` (`GET .../adjuntos/{aid}/descarga`), reenvíos a `operacion`. Los bytes no pasan por el `bff`: subida y descarga usan la URL de vida corta del almacenamiento de objetos, y `operacion` audita cada acceso.

**Autorización:** a diferencia del flujo interno, que solo exige audiencia Interna, estas cinco exigen un rol de monitoreo: `monitorista`, `supervisor`, `coordinador` o `administrador` reciben el reenvío; `jefe_operativo`, `ejecutivo`, `reaccion` y `cliente` reciben 403 antes de tocar el puerto; sin claims, 401 (DEC-022 #9, DEC-060). El alcance por unidad (DEC-045) no se aplica en ningún servicio todavía (deuda DT-07): el límite efectivo hoy es el rol.

**Frescura:** el reporte sale tal cual lo devuelve `reportes`, con `proyeccion_al` y `stale` sin recortar (DEC-033). Si `reportes` no manda `stale`, el campo no sale y el panel lo trata como frescura no informada.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` `tracer.31` → `tracer.35`. Sin renombres de enum (§8 de git-workflow): `go build` limpio tras el salto.
- `internal/agregacion/ports.go`, `ports.go`: `ReportesPort` nuevo, `PresupuestoReportes`, y `OperacionPort` gana `ListarAdjuntos`, `CrearIntencionSubidaAdjunto` y `DescargarAdjunto`.
- `adapters/http/reportes.go` (nuevo): adaptador HTTP de `reportes` con presupuesto y Bearer propagado. `adapters/http/operacion.go`: los tres métodos de adjuntos.
- `internal/agregacion/monitoreo.go` (nuevo): guarda por rol `soloMonitoreo` y los cinco handlers. `desde`/`hasta` son obligatorios (RFC 3339) y su ausencia o mal formato es 400; el orden del rango lo valida `reportes`.
- `bff.go`: `Deps.Reportes` y las cinco rutas.
- `cmd/api/main.go`: `REPORTES_BASE_URL`, **obligatoria** en el arranque standalone.
- Pruebas: `monitoreo_test.go` (tabla de los ocho roles por las cinco operaciones, 401 sin claims, frescura presente y ausente, periodo y Bearer reenviados, periodo inválido, 201 de la intención con el `nombre` reenviado, ids inválidos y propagación de 403/404), `adapters/http/monitoreo_test.go` (Bearer, ruta y query, 201 y traducción de status), y las cinco rutas en `bff_test.go`.

**Atención:**
- **`REPORTES_BASE_URL` es nueva y requerida en el standalone.** Quien arranque `cmd/api` sin ella falla al iniciar. Producción corre en `pf-svc-core` y no se ve afectada por esta variable.
- **`pf-svc-core` no compila contra esta versión del `bff` hasta que cablee las aristas nuevas:** necesita un adaptador en proceso de `reportes` y los tres métodos de adjuntos en su gemelo de `OperacionPort`. Los de adjuntos dependen a su vez de que `pf-svc-operacion` los exponga en su `ConsultasAPI`, cosa que hoy no hace. `core` fija su propia versión del `bff`, así que no se rompe hasta que la suba.
- `nombre` pasó a ser obligatorio en `IntencionSubidaAdjuntoEntrada` en `tracer.35` (ruptura declarada en contratos): el cuerpo se reenvía tal cual y `operacion` valida.

**Fuera de este PR:** filtro «viajes en curso» del dashboard (DT-10), incidencias y alertas (DT-09), autor del adjunto (DT-11), paginación de adjuntos (DT-08).

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go build ./cmd/api`, `go test ./...` y `arch-test` (v0.1.1) en verde.

**Archivos modificados:**
- `go.mod`, `go.sum`, `bff.go`, `ports.go`, `cmd/api/main.go`
- `internal/agregacion/ports.go`, `internal/agregacion/monitoreo.go`
- `adapters/http/operacion.go`, `adapters/http/reportes.go`
- `bff_test.go`, `internal/agregacion/handlers_test.go`, `internal/agregacion/monitoreo_test.go`
- `adapters/http/passthrough_test.go`, `adapters/http/monitoreo_test.go`
- `CHANGELOG.md`
## 2026:11:02 18:00 — Flujo interno del panel por el bff (bff como única puerta pública)

**Para quién:** el portal interno, que podrá hacer el flujo operativo del viaje por el bff sin llamar las rutas nativas de `operacion`. El Lead decidió que el bff sea la única puerta pública; este es el primer grupo de lo que faltaba, y es requisito para cerrar después el mux de respaldo de core. Para quien mantiene el bff: diez reenvíos delgados a `operacion`, sin lógica de dominio.

**Resumen:** monta diez operaciones internas de `bff.yaml` (pin `tracer.31`) cuyo caso de uso ya existe en `operacion`: `obtenerViajeInterno` (`GET /api/v1/viajes/{id}/detalle`), `fijarEta`, `asignarRecursos`, `listarBitacora`, `registrarEntradaBitacora`, `abrirIncidencia`, `resolverIncidencia`, `listarEstadias`, `abrirEstadia` y `cerrarEstadia`. Cada handler exige audiencia Interna antes de reenviar (un Cliente recibe 403), propaga el Bearer y no recorta la vista. `operacion` sigue siendo la autoridad de rol, estado y conflictos; su 400/401/403/404/409 se propaga tal cual, con el `codigo` de máquina del 409 (`recurso_no_disponible`, `condicion_ya_abierta`, `estadia_ya_cerrada`).

**Cambios:**
- `internal/agregacion/ports.go`, `ports.go`, `bff.go`: `OperacionPort` gana `FijarEta`, `AsignarRecursos`, `RegistrarEntradaBitacora`, `AbrirIncidencia`, `ResolverIncidencia`, `ListarEstadias`, `AbrirEstadia` y `CerrarEstadia`, con la misma firma que la fachada `Consultas()` de `operacion`.
- `adapters/http/operacion.go`: los ocho métodos con el cliente generado, el presupuesto de operacion y el Bearer; el 409 conserva su `codigo`.
- `internal/agregacion/flujo_interno.go` (nuevo): los diez handlers. `fijarEta` y `obtenerViajeInterno` responden el detalle interno (`aViajeDetalle`, como `transicionarViaje`).
- `bff.go`: las diez rutas. No chocan con las de cliente: la vista interna va en `/detalle` porque `GET /api/v1/viajes/{id}` es `seguirViaje`.
- Pruebas: `bff_test.go` (ruta ↔ operationId de las diez), `flujo_interno_test.go` (por handler: 403 con audiencia Cliente sin tocar el puerto, y con audiencia Interna el reenvío del id, el cuerpo y la respuesta; 409 con `codigo`), `passthrough_test.go` (el adaptador propaga el `codigo` del 409 y el Bearer).

**Fuera de este PR (sin caso de uso aún en operacion):** `obtenerFicha`, `guardarFicha`, `completarFechaHora`, `listarIncidencias`, `listarUnidades`, `listarGps`.

**Sin cambio de contrato:** todo existe en el pin `tracer.31`.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go build ./cmd/api`, `go test ./...` y `arch-test` en verde.

**Archivos modificados:**
- `adapters/http/operacion.go`
- `adapters/http/passthrough_test.go`
- `bff.go`
- `bff_test.go`
- `ports.go`
- `internal/agregacion/ports.go`
- `internal/agregacion/flujo_interno.go`
- `internal/agregacion/flujo_interno_test.go`
- `internal/agregacion/handlers_test.go`
- `CHANGELOG.md`

## 2026-10-30 — Completar listarTrabajoBandeja: reenvío real a la bandeja sin {id} (E8-T15)

**Para quién:** el portal interno, que ya puede listar el trabajo de su bandeja (`GET /api/v1/bandeja/trabajo`) contra el bff real. Cierra la última operación que quedaba como stub en E8-T15.

**Resumen:** sube el pin de contratos a `tracer.31` y reemplaza el stub `Roto` de `ListarTrabajoBandeja` (adaptador de mensajeria) por el reenvío real a `mensajeria.listarTrabajoMiBandeja`, la ruta sin `{id}` que resuelve la bandeja del sujeto por su membresía (opción A de E8-T15). mensajeria es la autoridad; el bff propaga el Bearer.

**Cambios:**
- `adapters/http/mensajeria.go`: `ListarTrabajoBandeja` reenvía a `ListarTrabajoMiBandejaWithResponse` (antes devolvía `Roto`). Se retira el import `platformerrors`, ya sin uso.
- `internal/agregacion/ports.go`, `handlers.go`, `emergencia_test.go`: el tipo de params pasa de `ListarTrabajoBandejaParams` a `ListarTrabajoMiBandejaParams` (la operación que de verdad se invoca; mismos campos cursor/desde_revision).
- `go.mod`: pin de `api-client-go` a `v0.1.0-tracer.31`.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test ./...`, `arch-test` en verde. El bump de pin no trajo renombres de enum. El handler y sus pruebas (`bandeja_test.go`) no cambian: ya afirmaban el comportamiento con el fake; ahora el adaptador cumple su reenvío.

**Con esto E8-T15 queda cerrado en sus tres repos:** contrato (`tracer.30` + `tracer.31`), mensajeria (resolución de la bandeja del sujeto) y bff (10 operaciones internas, todas funcionales). Pendiente aparte: la brecha 3 (nombres mostrables y `listarDestinosTransferencia`).

## 2026-10-30 — Superficie interna de bandeja y conversación del pool en el bff (E8-T15)

**Para quién:** el portal interno (`pf-web-frontend-internal`), que ya atiende la conversación del pool por la puerta única del bff (reclamar, liberar, transferir, marcar atendida, recibos y la conversación interna completa), sin llamar a `mensajeria` directo. Para quien mantiene el bff: 10 handlers internos que reenvían a `mensajeria` y mappers que exponen la vista interna completa.

**Resumen:** consume la ola de contrato `tracer.30` (sube el pin de `api-client-go` a `v0.1.0-tracer.30`) y monta la superficie interna de E8-T15. Audiencia interna: un actor Cliente recibe 403 antes de reenviar. A diferencia de la vista de cliente, estos handlers NO recortan la respuesta: la audiencia interna ve el estado canónico, el reclamo, la bandeja y el actor real (DEC-006 invertido). `mensajeria` sigue siendo la única autoridad: autoriza por los claims (membresía efectiva en el pool), valida la concurrencia optimista del reclamo y la ventana de escritura; el bff propaga el Bearer y reenvía.

**Operaciones montadas (9 funcionales + 1 stub):**
- `obtenerConversacion`, `listarMensajes`, `enviarMensaje` (interna, con `version_reclamo_esperada`, sin `motivo_override` por DEC-107), `reclamarConversacion`, `liberarReclamo`, `transferirConversacion`, `marcarAtendida`, `registrarReciboEntregado`, `registrarReciboLeido`: funcionales, por `conversacion_id`.
- `listarTrabajoBandeja` (`GET /api/v1/bandeja/trabajo`, sin `{id}`, cola única DEC-103): handler, ruta, mapper y pruebas completos, pero el **adaptador queda como stub** y responde `Roto`. Motivo: `mensajeria.listarTrabajoBandeja` exige el `{id}` de la bandeja en la ruta y el bff no tiene de dónde sacarlo (los claims no traen `bandeja_id`, DEC-053). El cierre acordado (opción A de E8-T15) es que `mensajeria` exponga una ruta que resuelva la bandeja del pool por la membresía del token; cuando esa ola exista, se completa el reenvío. Marcado con `shortcut:` en el adaptador.

**Reúso (laziness):** `obtenerConversacion`/`listarMensajes`/`enviarMensaje` del puerto `MensajeriaPort` se reutilizan de la conversación de cliente; el adaptador ya devuelve el tipo completo y el recorte vivía solo en el handler de cliente. Se añadieron 7 métodos al puerto, no 10.

**Cambios:**
- `internal/agregacion/ports.go`: 7 métodos nuevos en `MensajeriaPort`.
- `adapters/http/mensajeria.go`: 6 reenvíos nuevos + `ListarTrabajoBandeja` como stub `Roto`.
- `internal/agregacion/handlers.go`: `soloInterno`, 10 handlers internos, mappers `aConversacion`/`aReclamo`/`aTrabajoBandeja`/`aMensaje`/`aPaginaMensajes` (campo a campo, sin recortar), y los helpers de params.
- `bff.go`: 10 rutas montadas (bandeja sin `{id}`).
- `bff_test.go`: 10 entradas nuevas en la prueba de contrato.
- `internal/agregacion/emergencia_test.go`: `fakeMensajeria` ampliado con los 7 métodos.
- `internal/agregacion/bandeja_test.go`: nuevo. 403/401 de audiencia, vista interna sin recorte, propagación de `version_reclamo_esperada`, `version_esperada` obligatoria al liberar.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test ./...`, `arch-test` en verde. Bump de pin tracer.29→.30 sin renombres de enum.

## 2026-10-30 — Cursor de dominio en el bootstrap de la conversación del cliente (E9-T8, ADR 28 §2)

**Para quién:** el portal cliente, que al abrir una conversación recibe ahora `ultima_secuencia` y con ella pide el catch-up (`listarMensajes?despues_de=`), sin derivar el cursor del último mensaje listado.

**Resumen:** sube el pin de contratos a `tracer.29` y mapea `c.UltimaSecuencia` de `mensajeria` al campo `ultima_secuencia` de `ConversacionCliente`, que la vista de cliente recortaba. Es el cursor de dominio que ADR 28 §2 exige en la respuesta de bootstrap. `mensajeria` siempre lo calcula (0 si la conversación no tiene mensajes).

**Contexto:** cierra el gap de §2 de la **opción A de DT-01** (`docs/DEUDA-TECNICA.md` del repo umbral). El push vivo por SSE (opción C) sigue aplazado.

**Cambios:**
- `internal/agregacion/handlers.go`: `aConversacionCliente` mapea `UltimaSecuencia: int64(c.UltimaSecuencia)`; comentario actualizado (ya no "descarta secuencias").
- `internal/agregacion/conversacion_test.go`: `TestObtenerConversacionRecortaYPropagaToken` afirma `ultima_secuencia == 7`.
- `go.mod`/`go.sum`: pin de contratos tracer.28→.29.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test ./...`, `arch-test` en verde. Bump tracer.28→.29 sin renombres de enum (forma aditiva).

## 2026-10-30 — Ruta interna de transición de viaje (E8-T14, cierre del servicio)

**Para quién:** el frontend interno, que ya cierra el viaje contra el bff real (`POST /api/v1/viajes/{id}/transiciones`) en vez de un mock, y completa la matriz end-to-end de la tarea 12 (400 / 401 / 403 / 409 con código / 409 genérico / carrera). Para quien mantiene el bff: una ruta interna espejo de la de cliente, con audiencia invertida y respuesta de detalle interno.

**Resumen:** monta la superficie interna `transicionarViaje` de `bff.yaml` (hasta ahora fuera por scaffolding de fase (a)). Exige audiencia Interna (un actor Cliente recibe 403; los clientes transicionan por `/transiciones-cliente`). `operacion` sigue siendo la única autoridad: valida la arista, la facultad de cierre, el `motivo_cierre` (DEC-113) y los conflictos (409 con código); el bff no replica el grafo. A diferencia de la vista de cliente, la respuesta es el detalle interno (`ViajeDetalle`: estado canónico + condiciones), no la vista de seguimiento que oculta ambos (DEC-006).

**Fix de causa raíz incluido:** `aTransicionOperacion` descartaba `motivo_cierre`. El bug estaba latente porque el cliente nunca cierra; la ruta interna lo destapa. Sin el fix, toda transición a `CERRADO` que pasa por el bff llegaría a `operacion` sin motivo y sería un 400. El adapter es compartido por ambas rutas, así que el fix cubre cualquier cierre futuro.

**Cambios:**
- `internal/agregacion/handlers.go`: handler `TransicionarViaje` (check audiencia Interna, reenvío, detalle interno recompuesto); mapper nuevo `aViajeDetalle` (`opclient.ViajeDetalle` → `bffclient.ViajeDetalle`); `aTransicionOperacion` ahora propaga `MotivoCierre`.
- `bff.go`: ruta montada; comentario de `Deps.Operacion` corregido (ya no dice "sin transiciones internas").
- `internal/agregacion/ports.go`: doc de `OperacionPort` corregido.
- `bff_test.go`: `transicionarViaje` en la prueba de contrato.
- `internal/agregacion/handlers_test.go`: audiencia cliente → 403, sin claims → 401, 200 con detalle interno (estado y condiciones visibles), reenvío de `motivo_cierre`, 409 propagado.

**Alcance:** solo `/transiciones`. `/detalle`, `/eta`, `/asignacion` quedan para sus propias historias.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./... && go build ./cmd/api`, `go test ./...`, `arch-test` en verde. Sin bump de pin de contratos (los tipos ya estaban en `tracer.28`).

## 2026-10-30 — Tipos de servicio para el wizard de solicitud del cliente (E9-T4)

**Para quién:** el portal cliente, que ya puede poblar el selector de tipo de servicio del wizard de solicitud (E1-HU-001) contra el bff real, sin llamar a `catalogos` directo.

**Resumen:** sube el pin de contratos a `tracer.28` y monta `GET /api/v1/catalogos/tipos-servicio` (`listarTiposServicio`). El handler reenvía a `catalogos.listarValoresCatalogo` con el tipo fijo `tipos_servicio` (el cliente no elige familia), filtra a los valores `activo` y recorta a la vista mínima `TipoServicioCliente` (`codigo`, `etiqueta`). Solo audiencia Cliente: un actor interno recibe 403 antes de reenviar.

**Por qué el tipo es fijo:** de las cinco familias de `TipoCatalogo`, solo `tipos_servicio` es de cara al cliente; las otras (`zonas_riesgo`, etc.) son operativas internas. El bff no expone el `{tipo}` genérico al cliente. Por DEC-017, rutas/marcas/kit son texto libre, no catálogo.

**Cambios:**
- `internal/agregacion/ports.go`: `CatalogosPort` gana `ListarTiposServicio`.
- `adapters/http/catalogos.go`: adaptador que fija `catclient.TiposServicio` y reenvía el cursor.
- `internal/agregacion/handlers.go`: handler `ListarTiposServicio` (check audiencia Cliente) y traductor `aTiposServicioCliente` (filtra activos, recorta).
- `bff.go`: ruta montada.
- `bff_test.go`: `listarTiposServicio` en la prueba de contrato.
- `internal/agregacion/catalogos_test.go`: nuevo. Afirma el filtro de inactivos, el recorte y el rechazo de audiencia interna.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./... && go build ./cmd/api`, `go test ./...`, `arch-test` en verde. Bump tracer.27→.28 sin renombres de enum (forma aditiva).

## 2026-10-30 — Ola C: 403 y código de máquina de conflictos propagados al cliente

**Para quién:** el portal cliente y el panel interno, que ahora reciben el código específico del conflicto (no `conflicto` genérico) y un 403 real cuando les falta la facultad. Para quien mantiene el bff: desaparece el tipo `Prohibido` local; el 403 vive en la plataforma.

**Resumen:** sube el pin de `pf-pkg-platform-go` a `v0.1.8` y el de `pf-pkg-contracts` a `v0.1.0-tracer.27`, y adopta la taxonomía de la Ola C. El `Prohibido` local del bff converge a `CategoryProhibido` de la plataforma; el 409 aguas abajo con código de máquina (p. ej. `cierre_anticipado_requiere_incidencia` de operacion, `conversacion_solo_lectura` de mensajeria) se propaga con ese código en vez de aplastarse a `conflicto`.

**Cambios:**
- `internal/errores`: se elimina el tipo `Prohibido`, `NewProhibido`, `EsProhibido` y `CodigoProhibido` (convergen a `platformerrors`). `DeStatus` pasa a delegar en `DeRespuesta(op, status, codigo)`; el 403 usa `platformerrors.NewProhibido` y el 409 con código usa `NewConflictoCodigo`.
- `adapters/http/operacion.go`: `TransicionarViaje` lee `resp.JSON409.Codigo` y lo propaga.
- `adapters/http/mensajeria.go`: `EnviarMensaje` propaga el código del 409 (`conversacion_solo_lectura`).
- `internal/agregacion/handlers.go`: los tres `NewProhibido` locales pasan a `platformerrors.NewProhibido`; `escribirError` se simplifica a `AsCategory` + `CodigoDe` (un solo camino, sin caso especial de 403).
- `internal/errores/errores_test.go`: nuevo. Afirma que el 409 con código lo conserva, el 409 sin código cae en `conflicto`, y el 403 da categoría Prohibido.
- Pin de plataforma a `v0.1.8` y de contratos a `tracer.27` (tracer.26 quedó a medias; .27 es su republicación, forma idéntica).

**Verificación:** `gofmt`, `go vet ./...`, `go build ./... && go build ./cmd/api`, `go test ./...` y `arch-test` en verde. Sin renombres de enum (§8): el bump de contratos .26→.27 no cambió ninguna forma.

## 2026-10-30 — E9-T8 (B.2): conversación del viaje para el portal cliente

**Resumen:** sube el pin de `pf-pkg-contracts` a `v0.1.0-tracer.26` y monta las tres rutas de la conversación del viaje para audiencia Cliente: `GET /api/v1/viajes/{id}/conversacion` (`obtenerConversacionViaje`), `GET` y `POST /api/v1/viajes/{id}/conversacion/mensajes` (`listarMensajesViaje`, `enviarMensajeViaje`). Segunda familia de la arista `bff→mensajeria` tras emergencias. La conversación se identifica por el viaje (DEC-029): el `{id}` de ruta es el viaje, que viaja como id a `mensajeria`.

**Forma de la vista de cliente:** los handlers exigen audiencia Cliente (un actor interno recibe 403 antes de reenviar), propagan el Bearer y recortan la respuesta de `mensajeria` a la vista de cliente:
- `ConversacionCliente`: `viaje_id`, `estado`, `atendida` (derivada de `atendida_en != null`, DEC-014). Descarta `cliente_id`, bandeja, reclamo, pool y secuencias.
- `MensajeCliente`: `id`, `secuencia`, `cuerpo`, `enviado_en` (← `creado_en`), `de_cliente` (derivado de `audiencia_autor == Cliente`). NUNCA `actor_real` ni rol interno; AI27 se presenta como "AI27 Operations" (DEC-021).
- Envío idempotente por `client_message_id`; el bff no manda `version_reclamo_esperada` ni `motivo_override` (superficie interna).

**Paginación por secuencia:** `listarMensajesViaje` reenvía `antes_de`/`despues_de`/`limite` tal cual a `mensajeria.listarMensajes` y conserva `hay_mas` en la respuesta (paginación por secuencia de dominio, no cursor opaco: habilita el catch-up del chat tras reconexión, Addendum §9). Esto es lo que corrigió `tracer.26`.

**Cambios:** `MensajeriaPort` gana `ObtenerConversacion`/`ListarMensajes`/`EnviarMensaje`; adaptador `MensajeriaHTTP` los implementa (mismo patrón de presupuesto/Bearer/traducción de error que emergencias); handlers `ObtenerConversacionViaje`/`ListarMensajesViaje`/`EnviarMensajeViaje` con helper `soloCliente` y mapeos `aConversacionCliente`/`aMensajeCliente`/`aPaginaMensajesCliente`; rutas en `Routes()`; tres entradas en la prueba de contrato `operacionesFaseA`; tests de handler nuevos (`conversacion_test.go`) que cubren el recorte, la propagación de secuencia y el rechazo de audiencia interna.

**Shortcut:** `enviarMensajeViaje` responde 201 también en el reintento idempotente (`mensajeria` distingue 200); el cuerpo es el mismo mensaje. Actualizar si el frontend llega a ramificar sobre 200 vs 201.

**Bump de pin (git-workflow §8):** subir el pin a `tracer.26` revirtió el nombre de las constantes del enum `IncidenciaCurada.estado`: `EnAtencion`/`Resuelta` → `IncidenciaCuradaEstadoEnAtencion`/`...Resuelta` (la ola añadió otro enum que deshizo la colisión de nombre corto). Valor de wire sin cambio. Se actualizaron los dos usos en `internal/tracking/tracking_test.go`. Sin cambio de comportamiento.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./... && go build ./cmd/api`, `go test ./...` y `arch-test` en verde.

## 2026-10-29 — E8-T14: pin de contrato a tracer.24 (motivo_cierre tipado)

**Resumen:** sube el pin de `pf-pkg-contracts` de `tracer.23` a `tracer.24`. La ola trae `motivo_cierre` (enum) en `TransicionEntrada` y los códigos de 409 del cierre. El `bff` no requiere cambios de código: `transicionarViaje` ya reenvía el cuerpo `TransicionEntrada` completo a `operacion`, que valida el motivo (A.1/A.2 de E8-T14); el `bff` solo transporta el campo nuevo.

**Nota:** los códigos de 409 del cierre que el contrato ahora declara (`cierre_anticipado_solo_por_incidencia`, etc.) todavía NO llegan distinguibles al cliente: `internal/errores.DeStatus` aplana el 409 a `conflicto`. Propagarlos es la tarea de plataforma diferida (A3/B1, DEC-111), no esta entrada.

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...`, `go test ./...` en verde tras el bump. Sin renombres de enum (git-workflow §8).

## 2026-10-29 — E9-T7: transición del viaje para audiencia Cliente (cancelar / rechazar)

**Resumen:** sube el pin de `pf-pkg-contracts` de `v0.1.0-tracer.20` a `v0.1.0-tracer.23` y monta la ruta nueva `POST /api/v1/viajes/{id}/transiciones-cliente` (`transicionarViajeCliente`). El handler exige audiencia Cliente (un actor interno recibe 403 antes de reenviar) y delega en `operacion.transicionarViaje`, que es la única autoridad de transición: valida la arista, aplica el aislamiento por tenant (el cliente solo su viaje, DEC-112; viaje ajeno → 404) y la facultad (solo `CANCELADO`/`RECHAZADO_POR_CLIENTE`, DEC-111) más el motivo obligatorio. `operacion.transicionarViaje` devuelve el `Viaje` plano, así que el handler recompone la vista de seguimiento del cliente (`ViajeSeguimiento`) con `ObtenerViaje`, igual que `seguirViaje`; nunca expone el estado canónico ni las condiciones (DEC-006).

**Para quién:** desbloquea E9-T7 en el portal cliente (`pf-web-frontend-client`), que ahora puede construir los botones de cancelar y rechazar sobre la ruta nueva. Cierra la secuencia de tres pasos de DEC-111: guarda en `operacion` (PR #60) → contrato `tracer.23` (PR #82) → esta superficie en el `bff`.

**Cambios:** `OperacionPort` gana `TransicionarViaje`; adaptador `OperacionHTTP` lo implementa (POST con cuerpo, patrón de `CrearViaje`); handler `TransicionarViajeCliente` con check de audiencia y recomposición de la vista; mapeo `aTransicionOperacion` (traduce `a_estado` string del bff a `EstadoViaje` de operacion); ruta en `Routes()` y entrada en la prueba de contrato `operacionesFaseA`.

**Bump de pin (git-workflow §8):** subir el pin renombró las constantes del enum `IncidenciaCurada.estado` en el cliente generado: `IncidenciaCuradaEstadoEnAtencion`/`...Resuelta` → `EnAtencion`/`Resuelta` (el generador dejó el nombre corto al añadirse otros enums con el valor `en_atencion` en olas intermedias). El valor de wire (`"en_atencion"`/`"resuelta"`) no cambió. Se actualizó el único uso afectado, en `internal/tracking/tracking_test.go`. Sin cambio de comportamiento.

**Nota 401 vs 403:** el contrato declara `403` para la arista no permitida, pero `operacion` responde `401` en ese caso (la plataforma aún no tiene un `403` propio; pendiente ratificado, DEC-111). El check de audiencia del propio `bff` sí devuelve 403 (vía `errores.NewProhibido`).

**Verificación:** `gofmt`, `go vet ./...`, `go build ./...` y `go test ./...` en verde. Tests nuevos del handler: audiencia interna → 403, sin claims → 401, cliente cancela → 200 con reenvío traducido y vista de seguimiento, error de operacion (404) propagado.

## 2026-10-27 — tracer.20: `segundo_factor` (TOTP) en el login del `bff` (E8-T5)

**Resumen:** sube el pin de `pf-pkg-contracts` a `v0.1.0-tracer.20` y propaga `segundo_factor` en `iniciarSesion`. tracer.20 agrega `CredencialesEntrada.segundo_factor` (TOTP, `nullable`, opcional V1) al contrato del `bff`, espejo del campo que ya existe en `identidad`. El `bff` lo transporta; el IdP (Keycloak) lo valida (DEC-031/DEC-071, ADR 13).

**Para quién:** para `pf-web-frontend-internal`, que necesita enviar el TOTP en el login (E8-T5). Sin la línea de traducción el campo se descartaría en silencio en el `bff`.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` de `v0.1.0-tracer.17` a `v0.1.0-tracer.20`.
- `internal/agregacion/handlers.go`: `IniciarSesion` copia `cuerpo.SegundoFactor` a `idclient.CredencialesEntrada` (la traducción es campo a campo entre paquetes generados distintos, por eso hay que añadir la línea explícita).

**Nota:** el bump trae también al contrato del `bff` la ruta `listarClientes` y `Asignacion.estado`; ninguno se cablea aquí. `Asignacion.estado` es inerte (el `bff` no proyecta asignación) y `listarClientes` va en su propio carril (depende de que `catalogos` lo implemente).

## 2026-10-27 — tracer.20: selector de clientes `GET /api/v1/clientes` (E8-T11)

**Resumen:** el `bff` proyecta `catalogos.listarClientes` como `GET /api/v1/clientes` para poblar el selector de cliente al crear un viaje por Operación. Reenvía el cursor y propaga el Bearer; `catalogos` devuelve SOLO clientes activos (DEC-101 #1). Mismo patrón de proyección que `listarViajes`→`operacion`.

**Para quién:** para `pf-web-frontend-internal`, que necesita el selector al crear un viaje desde el panel (E8-T11).

**Alcance (DEC-026 #3 / DEC-101 #2):** el filtro de alcance del `jefe_operativo` NO lo aplica `catalogos` (es hoja, sin mecanismo de alcance); DEC-101 #2 lo atribuye al `bff`/`operacion`. Este carril aún NO aplica ese filtro de alcance: reenvía la lista de activos tal cual. Queda como pendiente anotado (el recorte por alcance del operador es trabajo separado); hoy el `bff` no lee rol ni alcance para esta ruta.

**Cambios:**
- `internal/agregacion/ports.go`: puerto `CatalogosPort` (método `ListarClientes(ctx, bearer, params)`) y campo `Catalogos` en `Deps`.
- `ports.go`: alias `CatalogosPort` y `PresupuestoCatalogos`.
- `adapters/http/catalogos.go` (nuevo): adaptador HTTP sobre el cliente generado de `catalogos`, con passthrough del Bearer (`conBearerCatalogos`) y la taxonomía de error de la plataforma.
- `internal/agregacion/handlers.go`: handler `ListarClientes` (reenvía el cursor, propaga el Bearer) y helper `aClientesBff` que traduce `catclient.PaginaClientes`→`bffclient.PaginaClientes` (espejo, paquetes generados distintos).
- `bff.go`: `Catalogos` en `Deps`/`New` y ruta `GET /api/v1/clientes` (protegida).
- `bff_test.go`: `listarClientes` entra en la lista de rutas montadas contra el contrato.
- `go.mod`/`go.sum`: pin de `api-client-go` a `v0.1.0-tracer.20`.

## 2026:10:23 — Passthrough del token hacia operacion e identidad (arreglo del actor de descarga)

**Resumen:** El `bff` ahora propaga el Bearer del usuario aguas abajo en TODAS sus aristas de usuario, no solo en la de `mensajeria`. Antes, los adaptadores HTTP de `operacion` e `identidad` se construían sin propagar el token: toda llamada salía SIN `Authorization`. Esto arregla un bug real en la descarga del expediente (E6-T3, ya en `-d`): `registrarDescargaViaje` deja el actor del rastro de auditoría a partir de `claims.Subject` en `operacion`; sin el token, el actor quedaba vacío o `operacion` respondía 401. El doc-comment del adaptador ya prometía esta propagación; ahora el código la cumple.

**Para quién:** para cualquier usuario cuyo request pase por el `bff` hacia `operacion` (crear/listar/seguir viaje, bitácora, auditoría, registrar descarga) o haga logout en `identidad`. `operacion` deriva rol/alcance/actor del token (DEC-053, E1-T7); sin el Bearer no puede.

**Mecánica — por qué el contexto y no un parámetro del puerto:** la arista `bff→operacion` (e `identidad`) tiene DOS adaptadores del mismo puerto. El HTTP (standalone, I5) cruza un proceso y DEBE reenviar el token como header. El EN PROCESO de `core` NO cruza proceso: los claims ya viajan en el `ctx` de la petición y `operacion` los lee con `auth.ClaimsFromContext`. Meter `bearer string` en la firma del puerto obligaría al adaptador en proceso a aceptar un dato que no usa y tocaría `pf-svc-core` (I4). En su lugar, el handler guarda el Bearer en el `ctx` (`internal/tokenctx`) y el adaptador HTTP lo lee e inyecta con un `RequestEditorFn`; el adaptador en proceso lo ignora. La firma del puerto no cambia y `core` no se toca.

**Qué se propaga y qué no** (verificado contra el servidor, ADR 26 / DEC-053/054):
- `operacion`: las seis (crearViaje, listarViajes, obtenerViaje, listarBitacora, consultarAuditoria, registrarDescargaViaje) → **propagan el Bearer**.
- `identidad`: `revocarSesion` (logout) → **propaga el Bearer**. `emitirSesion`/`refrescarSesion` son públicas. `obtenerSesion`/`listarSesionesRevocadas` son consultas de servicio en background (proyección de revocación, ADR 26 §5): NO hay usuario en ese flujo, así que NO se propaga un token de usuario.

**Cambios:**
- `internal/tokenctx/tokenctx.go` (nuevo): paquete hoja con `Con(ctx, bearer)` y `De(ctx)` para llevar el Bearer en el contexto. Documenta por qué es contexto y no parámetro.
- `internal/agregacion/handlers.go`: `CrearViaje`, `ListarViajes`, `SeguirViaje`, `DescargarViaje` (y sus llamadas en cadena) y `CerrarSesion` envuelven el `ctx` con `tokenctx.Con(r.Context(), r.Header.Get("Authorization"))`.
- `adapters/http/operacion.go`: `conBearerOperacion(ctx)` devuelve un `RequestEditorFn` que reenvía el Bearer del ctx; se pasa en las seis llamadas.
- `adapters/http/identidad.go`: `conBearerIdentidad(ctx)` análogo; se pasa solo en `revocarSesion`.

**Pruebas:**
- `adapters/http/passthrough_test.go` (nuevo): con un `HttpRequestDoer` fake que captura el header, se verifica que `operacion.ObtenerViaje` reenvía el `Authorization` del ctx, que sin Bearer no inventa cabecera, y que `identidad.RevocarSesion` propaga el Bearer.
- `internal/agregacion/handlers_test.go`: `TestSeguirViajePropagaBearerAOperacion` cierra el extremo handler (el `Authorization` del request llega al ctx que recibe el puerto); `fakeOperacion` captura el bearer del ctx.

**Verificado:** `gofmt -l .` limpio, `go build ./...`, `go vet ./...`, `go test ./...` en verde y `arch-test: OK`.

**Decisiones / notas:** (1) La arista a `mensajeria` conserva su `bearer string` explícito: es una arista sin gemelo en proceso, el patrón no aplica ahí. (2) Brecha de contrato reportada (no corregida aquí): `refrescarSesion` es pública en runtime pero `identidad.yaml` no le declara `security: []` (solo `emitirSesion`). Es trabajo de contrato.

## 2026:10:23 — Carril interno de emergencia: panel de atención (E7/tracer.17)

**Resumen:** Se agrega el lado interno de emergencia al `bff`, bajo el prefijo nuevo `/api/v1/panel`. Reacción (y supervisor/coordinador con alcance) ahora puede listar los casos de un viaje con la vista interna completa y ATENDERLOS: reclamar, liberar el reclamo, transferir, resolver y cerrar. Completa el punta-a-punta de E7: el carril cliente (activar/nota/listar) ya existía; este es el carril del operador que atiende.

**Para quién:** para el operador interno que opera la emergencia desde el panel. `bff` propaga el Bearer del usuario y reenvía a `mensajeria`, que autoriza por los claims (`PuedeAtenderEmergencia`, ADR 21 §6) y proyecta la vista interna completa (origen, actor real, reclamo). El cliente no alcanza estas rutas: su token es de audiencia cliente y `mensajeria` responde según audiencia.

**Cambios:**
- `internal/agregacion/ports.go`: `MensajeriaPort` se amplía con `ReclamarEmergencia`, `LiberarReclamoEmergencia`, `TransferirEmergencia`, `ResolverEmergencia` y `CerrarEmergencia`. Cada una recibe el `bearer` como las tres existentes.
- `adapters/http/mensajeria.go`: implementación de los cinco métodos sobre el cliente generado de `mensajeria` (tracer.17), reusando `conBearer`, el presupuesto y la traducción de errores. `LiberarReclamoEmergencia` valida éxito por status 2xx (la respuesta no lleva cuerpo).
- `internal/agregacion/handlers.go`: handlers del panel (`ListarEmergenciasPanel` + las cinco acciones). A diferencia del portal cliente, NO traducen la respuesta: la vista interna es la del contrato de `mensajeria` sin recortar (el contrato de `bff` solo define la vista cliente). `versionEsperadaDe` lee el query `version_esperada` para liberar; `viajeYEmergenciaDe` parsea los path values comunes.
- `bff.go`: `Routes()` monta las seis rutas del panel bajo `/api/v1/panel/viajes/{id}/emergencias...`. El prefijo nuevo existe porque la ruta `.../emergencias` de `/api/v1/viajes` ya la ocupa el portal cliente y un `ServeMux` no admite dos handlers para el mismo patrón.

**Pruebas:**
- `bff_test.go`: `TestRutaNoDeContratoNoMontada` se ajusta: `/api/v1/panel` a secas sigue sin resolver patrón (el panel solo monta subrutas).
- `internal/agregacion/emergencia_test.go`: `fakeMensajeria` extendido con los cinco métodos; `peticionPanel` (claims de audiencia interna, path value `rid` y query). Casos: listar reenvía la vista completa con origen; reclamar propaga `version_esperada` y devuelve el reclamo; liberar lee `version_esperada` del query y responde 204; `version_esperada` no numérica es 400 y no llega al puerto; resolver propaga la nota; cerrar devuelve el caso cerrado.

**Verificado:** `gofmt -l .` limpio, `go build ./...`, `go vet ./...`, `go test ./...` en verde y `arch-test: OK`.

**Decisiones:** (1) El panel propaga el token y deja autorizar a `mensajeria`; `bff` no valida rol, igual que el resto de sus reenvíos. (2) La vista interna reenvía tipos de `mensajeria` sin traductor, porque la vista interna es la completa y no hay recorte que hacer (los traductores cliente existen solo para quitar campos).

**Pendiente (no bloqueante):** unificar el passthrough del token en TODAS las aristas del `bff` (hoy solo `mensajeria` lo propaga; `operacion`/`identidad` siguen con doer nil).

## 2026:10:22 — Descarga del expediente de un viaje (AI27-80 / E6-T3)

**Resumen:** Se implementa `GET /api/v1/viajes/{id}/descarga` (`descargarViaje`), la descarga del expediente de UN viaje para usuarios internos (DEC-022 #7). `bff` compone el expediente —ficha técnica + histórico de bitácora + auditoría relevante— leyendo SIEMPRE de `operacion` (la fuente exacta y actual), NUNCA de `reportes` (analítico y eventualmente consistente). Tras componer con éxito, le pide a `operacion` que DEJE el rastro de auditoría de la descarga vía `registrarDescargaViaje`: el rastro lo escribe `operacion` en su transacción, no `bff` (que no tiene base de datos).

**Para quién:** para el usuario interno (operativo, supervisor, administrador…) que exporta el expediente de un viaje desde el panel. El cliente no puede: recibe `403` antes de que se componga dato alguno. El alcance fino (qué viajes ve cada operativo) lo resuelve `operacion`; `bff` propaga su `403`/`404` tal cual.

**Cambios:**
- `go.mod`/`go.sum`: pin de `api-client-go` en `v0.1.0-tracer.17` (reutilizado de AI27-59). Trae `bff.DescargaViaje`/`FichaTecnicaDescarga`/`EntradaBitacoraDescarga`/`RegistroAuditoriaDescarga` y, en `operacion`, `listarBitacora`, `consultarAuditoria` y `registrarDescargaViaje`.
- `internal/agregacion/ports.go`: `OperacionPort` se amplía con `ListarBitacora`, `ConsultarAuditoria` (ambas por página, con cursor opaco) y `RegistrarDescargaViaje` (sin cuerpo: el actor sale de los claims aguas abajo). `ObtenerViaje` ya existía para la ficha.
- `adapters/http/operacion.go`: adaptador HTTP de los tres métodos nuevos sobre el cliente generado, con el presupuesto de `operacion` y la traducción de errores a la taxonomía de la plataforma.
- `internal/descarga/descarga.go` (nuevo): `Componer` es una función PURA que arma `bff.DescargaViaje` a partir del detalle del viaje, la bitácora y la auditoría ya leídas. Solo serializa campos contratados; las listas nunca son `nil`.
- `internal/agregacion/handlers.go`: handler `DescargarViaje`. Verifica audiencia INTERNA con `ClaimsDe(ctx).Audiencia` ANTES de componer nada (cliente → `403`); agota la paginación de bitácora y auditoría; compone; y llama a `RegistrarDescargaViaje` EXACTAMENTE una vez por descarga exitosa. Si `operacion` falla al dejar el rastro, la descarga no se entrega. Introduce el PRIMER check de audiencia en un handler de `bff`.
- `internal/errores/errores.go`: nuevo error `Prohibido` (403) de `bff` con `NewProhibido`/`EsProhibido`/`CodigoProhibido`. La taxonomía de la plataforma colapsa 403 en 401 (`CategoryNoAutorizado`), pero el contrato de `bff` separa `Prohibido` (403) de `NoAutorizado` (401); `DeStatus(403)` ahora devuelve `Prohibido` y `escribirError` lo mapea a 403.
- `bff.go`: `Routes()` monta `GET /api/v1/viajes/{id}/descarga` envuelta en `protegido`. NO se monta ninguna ruta de lote: la exportación de listados es V2 (DEC-023).
- Exclusiones duras (DEC-009/DEC-039): el expediente NO contiene cuenta espejo ni `clave_amago`. No existen en el modelo V1 de `operacion` ni en el contrato de la descarga, así que no hay nada que filtrar; una prueba a nivel HTTP afirma que el cuerpo nunca los contiene.

**Pruebas:**
- `bff_test.go`: `descargarViaje` añadida a la lista de rutas contratadas (`operacionesFaseA`); se verifica además que no existe ruta de lote (`POST /api/v1/descargas`, `POST /api/v1/viajes/descargas`).
- `internal/agregacion/descarga_test.go`: rechazo por audiencia (cliente → `403`, sin tocar `operacion` ni dejar rastro); `401` sin claims; `403` de alcance y `404` de viaje inexistente propagados desde `operacion`; descarga exitosa que compone el expediente y deja el rastro EXACTAMENTE una vez (verificado en el fake); agotamiento de la paginación de bitácora y auditoría; fallo al registrar → no se entrega el expediente; y la descarga no contiene datos excluidos.
- `internal/descarga/descarga_test.go`: `Componer` puro mapea ficha/bitácora/auditoría, mantiene las listas no-`nil` y nunca serializa datos excluidos.

**Verificado:** `go build ./...`, `go vet ./...` y `go test ./...` en verde. `bff` no tiene base de datos propia: el rastro de auditoría de la descarga lo escribe `operacion`.

**Nota / brecha reportada:** el contrato de `operacion` (`operacion.yaml`) declara `consultarAuditoria` (`GET /api/v1/viajes/{id}/auditoria`) y el cliente generado lo trae, pero el servidor Go de `pf-svc-operacion` todavía NO monta esa ruta (su módulo `auditoria` es solo de escritura por interceptor). `bff` compone contra el contrato (correcto); hasta que `operacion` monte la lectura de auditoría, esa sección del expediente llegará vacía o `operacion` responderá `404`, que `bff` propaga. Es trabajo de `operacion`, no de `bff`.

**Archivos modificados:**
- `go.mod`, `go.sum`
- `internal/agregacion/ports.go`, `internal/agregacion/handlers.go`, `internal/agregacion/handlers_test.go`, `internal/agregacion/descarga_test.go` (nuevo)
- `internal/descarga/descarga.go` (nuevo), `internal/descarga/descarga_test.go` (nuevo)
- `internal/errores/errores.go`
- `adapters/http/operacion.go`
- `bff.go`, `bff_test.go`

## 2026:10:22 18:20

**Resumen:** Se implementa la vista curada de incidencias para el cliente (AI27-59 / E2-T3) en `GET /api/v1/viajes/{id}` (`seguirViaje`). `bff` traduce el tipo interno de cada incidencia activa a una de las cinco categorías del cliente, sin filtrar nunca el término interno (DEC-006). Se cierra así la brecha de contrato que el scaffold dejaba documentada: `operacion` ya expone `incidencias_activas` en `ViajeDetalle` (tracer.16), y `bff` deja de devolver la lista de incidencias vacía a propósito.

**Para quién:** para el `cliente` que sigue su viaje desde el portal, que ahora ve la categoría curada + estado (`en_atencion`/`resuelta`) + marca de tiempo de cada incidencia abierta, sin exponer jamás el nombre técnico del catálogo operativo. Y para quien mantenga `bff`: el mapeo vive en un módulo puro y probado por enumeración del catálogo completo.

**Cambios:**
- `go.mod`/`go.sum`: pin de `api-client-go` de `v0.1.0-tracer.10` a `v0.1.0-tracer.16`. El salto es aditivo para lo que `bff` consume; trae `operacion.ViajeDetalle.incidencias_activas` (`[]IncidenciaActiva` con `tipo_interno`, `estado`, `abierta_en`) y confirma `bff.IncidenciaCurada` + `ViajeSeguimiento.incidencias`.
- `internal/tracking/incidencias.go` (nuevo): módulo de mapeo PURO. Las cinco categorías EXACTAS como constantes (`Incidencia de seguridad`, `Accidente/percance`, `Falla mecánica/de equipo`, `Retraso/desvío en ruta`, `Pérdida de contacto`) y el mapa cerrado `tipo_interno → categoría` según `docs/propuestas/propuesta-clasificacion-estatus-v1.md` §3 (DEC-006). `Categoria` devuelve `(categoría, ok)` y nunca el término interno; `incidenciasCuradas` compone la lista del cliente.
- `internal/tracking/tracking.go`: `Componer` ahora rellena `incidencias` a partir de `ViajeDetalle.incidencias_activas` (categoría mapeada + estado + marca de tiempo). Se eliminó el marcador `incidenciasPendientes()` del scaffold; su brecha quedó cerrada. `impacto_eta` queda `nil`: `operacion` no lo expone por incidencia en tracer.16 (no se inventa).
- La incidencia aparece en cuanto el operador la marca, sin paso extra de "publicar al cliente" (DEC-021): es la misma lectura de `condicion_viaje` vía `operacion`. Al resolverse en `operacion`, sale de `incidencias_activas` y deja de verse en la siguiente lectura, sin acción adicional.
- `internal/tracking/tracking_test.go`: pruebas del módulo puro. Enumera los 18 tipos internos y verifica que cada uno mapea a su categoría y que ninguno se filtra; caso de doble dimensión (`Sabotaje GPS` → una sola `Incidencia de seguridad`, nunca dos entradas ni el nombre técnico); traducción de estado `resuelta`; y la desaparición de la incidencia tras resolverse. Reemplaza al antiguo `TestComponerIncidenciasVacias` (brecha) por `TestComponerSinIncidenciasActivas`.
- `internal/agregacion/handlers_test.go`: pruebas de comportamiento a nivel HTTP vía `httptest`. Para cada tipo interno, confirma que no aparece en el cuerpo JSON crudo del cliente; `Sabotaje GPS` da una sola entrada curada; y tras resolver, la siguiente lectura ya no trae la incidencia.

**Verificado:** `go build ./...`, `go vet ./...` y `go test -count=1 ./...` en verde; `gofmt` limpio en los archivos tocados. Verificación de mutación: cambiar la categoría de `Sabotaje GPS` puso `TestSabotajeGpsEsUnaSolaIncidenciaDeSeguridad` en rojo; mutación revertida. Las pruebas afirman comportamiento, no implementación.

**Archivos modificados:**
- `go.mod`, `go.sum`
- `internal/tracking/incidencias.go` (nuevo)
- `internal/tracking/tracking.go`, `internal/tracking/tracking_test.go`
- `internal/agregacion/handlers_test.go`

## 2026:10:19

**Resumen:** Se sube el pin de `pf-pkg-contracts` de `v0.1.0-tracer.4` a `v0.1.0-tracer.10`. El salto es 100% aditivo en los clientes generados que bff consume (sin líneas eliminadas ni cambios de firma entre las dos olas), así que no toca ningún handler ni tipo existente. Desbloquea de hecho E6-T3 (AI27-80, Gonzalo): la operación `descargarViaje` y sus schemas (`DescargaViaje`, `FichaTecnicaDescarga`, …) entraron al contrato en tracer.11 y recién ahora están en el cliente Go que bff resuelve; sin este bump no se podían consumir. No monta la ruta de descarga (es trabajo de E6-T3, de otro dueño): solo pone el contrato al día.

**Para quién:** para quien tome E6-T3 sobre bff y para cualquier consumo futuro de la superficie de fase (b): el cliente generado deja de estar siete olas atrás del contrato vivo.

**Cambios:**
- `go.mod`/`go.sum`: `api-client-go` a `v0.1.0-tracer.10`.

**Verificado:** `go build`/`vet` en verde, `gofmt` limpio, `go test ./...` en verde, `arch-test@v0.1.1 OK`.

## 2026:10:07 15:37

**Resumen:** Pruebas de comportamiento round-trip para los handlers de agregacion de bff. Cierra el unico hueco de cobertura del scaffold: la capa de handlers tenia solo la prueba de montaje de rutas, que pasaria aunque cada handler devolviera la forma equivocada.

**Para quien:** para quien mantenga bff. Ahora un cambio que rompa el status, la forma de respuesta, el reenvio aguas abajo o la traduccion de error de cualquier operacion de fase (a) sale en rojo en vez de pasar silencioso.

**Cambios:**
- `internal/agregacion/handlers_test.go`: 11 pruebas que llaman a cada handler por una peticion HTTP (como su usuario real) y afirman status y cuerpo JSON decodificado contra valores literales, mas la entrada que recibio el puerto falso.
- Cubre: `iniciarSesion`/`refrescarSesion` (201/200, mapeo de sesion, reenvio de credenciales/token), `cerrarSesion` (204, revoca el sesion_id del token no de un parametro; 401 sin claims), `crearViaje` (201, traduccion bff->operacion sin fijar asignacion), `listarViajes` (200, reenvio de cursor), `seguirViaje` (200, hito compuesto que nunca filtra el token tecnico; 400 id invalido; 404 ausencia genuina).
- Prueba de traduccion de error: aguas-abajo degradado -> 503, nunca 404 (bff.md (d)).
- Puertos falsos `fakeIdentidad` y `fakeOperacion` que registran su entrada.

**Verificado:**
- `gofmt -l .` limpio; `go vet ./...`, `go build ./...`, `go test ./...` pasan (`internal/agregacion` paso de 0 a 11 pruebas).
- `GOFLAGS=-mod=readonly go build ./...`, `go build ./cmd/api` y `arch-test@v0.1.1 .` en verde.
- Verificacion de mutacion: romper `CrearViaje` (201->200) y la etiqueta de hito de `seguirViaje` puso cada prueba en rojo; ambas mutaciones revertidas. Las pruebas afirman comportamiento, no implementacion.

**Archivos modificados:**
- `internal/agregacion/handlers_test.go`

## 2026:10:07 14:54

**Resumen:** Scaffolding inicial del microsistema `bff` (fase a de `bff.yaml`), contrato primero contra `pf-pkg-contracts@v0.1.0-tracer.3` y `pf-pkg-platform-go@v0.1.0`. Compila, prueba y pasa arch-test. Las brechas de contrato se reportan, no se inventan.

**Cambios:**
- `go.mod` (`module github.com/AI27-Tech/pf-svc-bff`, `go 1.27`) con versiones exactas de ambos paquetes; sin `replace` ni `go.work` versionado.
- Superficie del módulo (`bff.go`): `New`/`Routes`/`Workers`. Sin `Consultas()` (bff no tiene aristas entrantes). `Pools` es un struct vacío (bff no es dueño de datos). `Workers()` vacío hasta que la raíz inyecte el bus.
- Puertos de salida de fase (a) en `internal/agregacion/ports.go` (`IdentidadPort`, `OperacionPort`), re-exportados como alias en `ports.go`. Tipados solo con tipos generados del contrato.
- Handlers de las seis operaciones (`iniciarSesion`, `cerrarSesion`, `refrescarSesion`, `crearViaje`, `listarViajes`, `seguirViaje`) en `internal/agregacion`.
- Composición pura de hitos V1 (`internal/tracking`, E2-T2/E2-T3, ADR 27): traducción estado técnico → hito, colapso multi-parada, con pruebas por estado.
- Autorización y revocación (`internal/autorizacion`, ADR 26): envoltura de `auth.Middleware`, proyección de tombstones idempotente que falla cerrado, con pruebas de rechazo de sesión revocada.
- Adaptación de errores aguas abajo a la taxonomía de la plataforma (`internal/errores`): degradado/roto, nunca no encontrado.
- Adaptadores HTTP (`adapters/http/identidad.go`, `operacion.go`) sobre los clientes generados, con presupuesto por dependencia.
- `cmd/api/main.go`: arranque standalone (I5) con adaptadores HTTP, verificador local de JWT, sin BD ni migraciones.
- CI (`.github/workflows/ci.yml`): build/vet/test, build de `cmd/api`, arch-test fijado a `@v0.1.1` (honra `shared_packages` y `roles`).
- `README.md` (español) y `.gitignore`.

**Verificado:**
- `gofmt -l .` limpio; `go vet ./...`, `go build ./...`, `go test ./...` pasan.
- `GOFLAGS=-mod=readonly go build ./...` pasa (go.sum completo).
- `go build ./cmd/api` compila el arranque standalone.
- `arch-test@v0.1.1 .` → OK (aristas a `operacion` e `identidad` permitidas).

**Brechas de contrato reportadas (no resueltas):** `stale` (contradicción E2-T2/ADR 20 vs `operacion.yaml`), incidencia curada (E2-T3, sin superficie en `ViajeDetalle`), `catalogo.actualizado` (consumidor contradictorio), `GET /api/v1/panel` (no existe en el contrato), forma de sesión de los frontends (E8-T3). Ver `README.md`.

**Archivos modificados:**
- `go.mod`, `go.sum`, `bff.go`, `ports.go`, `bff_test.go`, `.gitignore`
- `cmd/api/main.go`
- `adapters/http/identidad.go`, `adapters/http/operacion.go`
- `internal/agregacion/ports.go`, `internal/agregacion/handlers.go`
- `internal/tracking/tracking.go`, `internal/tracking/tracking_test.go`
- `internal/autorizacion/autorizacion.go`, `internal/autorizacion/autorizacion_test.go`
- `internal/errores/errores.go`
- `.github/workflows/ci.yml`, `README.md`

## 2026:10:06 12:55

**Resumen:** Se agregó la plantilla de Pull Request del backend, adaptada al stack Go de AI27.

**Cambios:**
- Se agregó `.github/pull_request_template.md` con secciones de invariantes de arquitectura (I1-I5, contrato primero), base de datos, eventos/bus, verificación (go build/vet/test, arch-test, gofmt), CHANGELOG y checklist de convenciones.

**Archivos modificados:**
- `.github/pull_request_template.md`

## 2026:10:06 12:48

**Resumen:** Se agregó la regla de steering de CHANGELOG y este archivo, antes de que el repo tenga código, para que la convención esté vigente desde el inicio.

**Cambios:**
- Se agregó `.kiro/steering/changelog.md` (`inclusion: always`): toda modificación del repo debe registrarse aquí, en español, con marca de tiempo, resumen, cambios y archivos modificados.
- Se creó `CHANGELOG.md`.

**Archivos modificados:**
- `.kiro/steering/changelog.md`
- `CHANGELOG.md`
