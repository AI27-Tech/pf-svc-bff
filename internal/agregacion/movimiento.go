package agregacion

import (
	"strings"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
)

// toleranciaVelocidad es lo que se considera «velocidad 0» por ruido de GPS: una
// velocidad <= a este valor cuenta como detenida.
// shortcut: 0 (sin tolerancia) porque la API real de Motive reporta 0 al estar
// parado; subirla si se observa ruido en producción.
const toleranciaVelocidad = 0.0

// movimiento calcula `movimiento` de una posición de la escolta (DEC-165 #2),
// aparte de `frescura`. Implementa tal cual la tabla de `MovimientoEscolta` en
// bff.yaml (tracer.54); la primera regla que aplica gana:
//
//  1. estado `off` y velocidad 0: estacionado, con cualquier antigüedad.
//  2. sin umbral: nil (no se puede decidir sin_senal, en_marcha ni detenido).
//  3. antigüedad > umbral: sin_senal, con cualquier estado y velocidad.
//  4. estado `moving` o velocidad > 0: en_marcha.
//  5. velocidad 0: detenido.
//  6. otro caso (velocidad nula sin `moving`): nil.
//
// Devuelve nil cuando el campo no debe viajar. El estado se compara en
// minúsculas y sin espacios en los extremos; cualquier valor que no sea `on`,
// `off` ni `moving` cuenta como ausente. «Dentro del umbral» es antigüedad <=
// umbral, el mismo borde que `frescura`.
// Una velocidad negativa no es lectura válida: se trata como nula.
func movimiento(estado *string, velocidad *float64, antiguedad, umbral time.Duration, hayUmbral bool) *bffclient.MovimientoEscolta {
	est := ""
	if estado != nil {
		est = strings.ToLower(strings.TrimSpace(*estado))
	}
	var parado, enMovimiento bool // velocidad 0 / velocidad > 0; ambas false si es nula
	if velocidad != nil && *velocidad >= 0 {
		parado = *velocidad <= toleranciaVelocidad
		enMovimiento = !parado
	}
	var m bffclient.MovimientoEscolta
	switch {
	case est == "off" && parado:
		m = bffclient.MovimientoEstacionado
	case !hayUmbral:
		return nil
	case antiguedad > umbral:
		m = bffclient.MovimientoSinSenal
	case est == "moving" || enMovimiento:
		m = bffclient.MovimientoEnMarcha
	case parado:
		m = bffclient.MovimientoDetenido
	default:
		return nil
	}
	return &m
}
