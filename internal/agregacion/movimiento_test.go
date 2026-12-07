package agregacion

import (
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
)

const (
	enMarcha    = bffclient.MovimientoEnMarcha
	detenido    = bffclient.MovimientoDetenido
	estacionado = bffclient.MovimientoEstacionado
	sinSenal    = bffclient.MovimientoSinSenal
)

// vel y est arman las entradas; nil es «velocidad nula» / «estado ausente».
func vel(v float64) *float64 { return &v }
func est(s string) *string   { return &s }

// omitido marca en las tablas que `movimiento` no viaja.
const omitido bffclient.MovimientoEscolta = ""

// TestMovimientoTablaDelContrato copia literal la tabla de `MovimientoEscolta`
// de bff.yaml (tracer.54): 15 filas de estado × velocidad, cada una con su
// salida dentro y fuera del umbral (30 combinaciones).
func TestMovimientoTablaDelContrato(t *testing.T) {
	const umbral = 300 * time.Second
	dentro, fuera := 60*time.Second, 301*time.Second
	filas := []struct {
		nombre            string
		estado            *string
		velocidad         *float64
		enDentro, enFuera bffclient.MovimientoEscolta
	}{
		{"on/0", est("on"), vel(0), detenido, sinSenal},
		{"on/>0", est("on"), vel(10), enMarcha, sinSenal},
		{"on/null", est("on"), nil, omitido, sinSenal},
		{"off/0", est("off"), vel(0), estacionado, estacionado},
		{"off/>0", est("off"), vel(10), enMarcha, sinSenal},
		{"off/null", est("off"), nil, omitido, sinSenal},
		{"moving/0", est("moving"), vel(0), enMarcha, sinSenal},
		{"moving/>0", est("moving"), vel(10), enMarcha, sinSenal},
		{"moving/null", est("moving"), nil, enMarcha, sinSenal},
		{"ausente/0", nil, vel(0), detenido, sinSenal},
		{"ausente/>0", nil, vel(10), enMarcha, sinSenal},
		{"ausente/null", nil, nil, omitido, sinSenal},
		{"desconocido/0", est("parked"), vel(0), detenido, sinSenal},
		{"desconocido/>0", est("parked"), vel(10), enMarcha, sinSenal},
		{"desconocido/null", est("parked"), nil, omitido, sinSenal},
	}
	for _, f := range filas {
		t.Run(f.nombre+"/dentro", func(t *testing.T) {
			verificarMovimiento(t, movimiento(f.estado, f.velocidad, dentro, umbral, true), f.enDentro)
		})
		t.Run(f.nombre+"/fuera", func(t *testing.T) {
			verificarMovimiento(t, movimiento(f.estado, f.velocidad, fuera, umbral, true), f.enFuera)
		})
	}
}

func verificarMovimiento(t *testing.T, got *bffclient.MovimientoEscolta, want bffclient.MovimientoEscolta) {
	t.Helper()
	switch {
	case want == omitido && got != nil:
		t.Errorf("movimiento = %q, se esperaba omitido", *got)
	case want != omitido && got == nil:
		t.Errorf("movimiento omitido, se esperaba %q", want)
	case want != omitido && *got != want:
		t.Errorf("movimiento = %q, se esperaba %q", *got, want)
	}
}

// TestMovimientoBordeDelUmbral: antigüedad == umbral es dentro (<=), un
// nanosegundo más es fuera; igual que `frescura`.
func TestMovimientoBordeDelUmbral(t *testing.T) {
	const umbral = 300 * time.Second
	verificarMovimiento(t, movimiento(est("on"), vel(0), umbral, umbral, true), detenido)
	verificarMovimiento(t, movimiento(est("on"), vel(0), umbral+1, umbral, true), sinSenal)
}

// TestMovimientoEstadoSeNormaliza: mayúsculas y espacios en los extremos no
// cambian el estado; un valor desconocido (o vacío) cuenta como ausente.
func TestMovimientoEstadoSeNormaliza(t *testing.T) {
	const umbral = 300 * time.Second
	casos := []struct {
		estado    string
		velocidad *float64
		edad      time.Duration
		want      bffclient.MovimientoEscolta
	}{
		{"OFF", vel(0), 24 * time.Hour, estacionado},
		{"  Off ", vel(0), time.Second, estacionado},
		{"MOVING", nil, time.Second, enMarcha},
		{" Moving", nil, 301 * time.Second, sinSenal},
		{"ON", vel(0), time.Second, detenido},
		{"", vel(0), time.Second, detenido},        // vacío = ausente
		{"offline", vel(0), time.Second, detenido}, // no es `off`: sin coincidencia parcial
		{"desconocido", nil, time.Second, omitido},
	}
	for _, c := range casos {
		t.Run(c.estado, func(t *testing.T) {
			verificarMovimiento(t, movimiento(&c.estado, c.velocidad, c.edad, umbral, true), c.want)
		})
	}
}

// TestMovimientoSinUmbral: sin umbral solo sale `estacionado`; el resto se
// omite, incluso con una muestra reciente.
func TestMovimientoSinUmbral(t *testing.T) {
	casos := []struct {
		estado    *string
		velocidad *float64
		want      bffclient.MovimientoEscolta
	}{
		{est("off"), vel(0), estacionado},
		{est("on"), vel(0), omitido},
		{est("on"), vel(10), omitido},
		{est("moving"), nil, omitido},
		{nil, vel(0), omitido},
		{est("off"), vel(10), omitido},
	}
	for _, edad := range []time.Duration{time.Second, 24 * time.Hour} {
		for _, c := range casos {
			verificarMovimiento(t, movimiento(c.estado, c.velocidad, edad, 0, false), c.want)
		}
	}
}

// TestMovimientoSinSenalNuncaConOffYVelocidadCero: `off` con velocidad 0 jamás
// sale `sin_senal`, con cualquier antigüedad y con o sin umbral.
func TestMovimientoSinSenalNuncaConOffYVelocidadCero(t *testing.T) {
	for _, edad := range []time.Duration{0, time.Second, 300 * time.Second, 301 * time.Second, time.Hour, 365 * 24 * time.Hour} {
		for _, hay := range []bool{true, false} {
			got := movimiento(est("off"), vel(0), edad, 300*time.Second, hay)
			if got == nil || *got != estacionado {
				t.Fatalf("off/0 edad %v umbral %v: %v, se esperaba estacionado", edad, hay, got)
			}
		}
	}
}

// TestMovimientoVelocidadNegativaEsNula: una velocidad negativa no es lectura
// válida; se trata como nula (fuera de la tabla del contrato).
func TestMovimientoVelocidadNegativaEsNula(t *testing.T) {
	verificarMovimiento(t, movimiento(est("on"), vel(-1), time.Second, time.Minute, true), omitido)
	verificarMovimiento(t, movimiento(est("off"), vel(-1), time.Second, time.Minute, true), omitido)
}
