package errores

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
)

// TestDeRespuestaPropagaCodigoDeConflicto: un 409 aguas abajo con código de
// máquina (p. ej. el cierre de operacion) conserva ese código, que es lo que el
// cliente observa en el cuerpo. Antes de la Ola C se aplastaba a "conflicto".
func TestDeRespuestaPropagaCodigoDeConflicto(t *testing.T) {
	err := DeRespuesta("TransicionarViaje", http.StatusConflict, "cierre_anticipado_requiere_incidencia")
	if got := platformerrors.AsCategory(err); got != platformerrors.CategoryConflicto {
		t.Errorf("categoria = %d, se esperaba Conflicto", got)
	}
	if got := platformerrors.CodigoDe(err); got != "cierre_anticipado_requiere_incidencia" {
		t.Errorf("codigo = %q, se esperaba cierre_anticipado_requiere_incidencia", got)
	}
}

// TestDeRespuestaConflictoSinCodigo: un 409 sin código cae en el genérico
// "conflicto" (comportamiento previo intacto para quien no propaga código).
func TestDeRespuestaConflictoSinCodigo(t *testing.T) {
	err := DeRespuesta("X", http.StatusConflict, "")
	if got := platformerrors.CodigoDe(err); got != "conflicto" {
		t.Errorf("codigo = %q, se esperaba conflicto", got)
	}
}

// TestDeRespuesta403EsProhibido: un 403 aguas abajo se traduce a la categoría
// Prohibido de plataforma (403), no a NoAutorizado (401).
func TestDeRespuesta403EsProhibido(t *testing.T) {
	err := DeRespuesta("X", http.StatusForbidden, "")
	if got := platformerrors.AsCategory(err); got != platformerrors.CategoryProhibido {
		t.Errorf("categoria = %d, se esperaba Prohibido", got)
	}
	if got := platformerrors.CodigoDe(err); got != "prohibido" {
		t.Errorf("codigo = %q, se esperaba prohibido", got)
	}
}

// TestDeRespuesta403ConservaCodigo: un 403 con código de máquina (el
// `autoescalamiento` de identidad) lo conserva; sin código sigue siendo el
// genérico `prohibido` (TestDeRespuesta403EsProhibido).
func TestDeRespuesta403ConservaCodigo(t *testing.T) {
	err := DeRespuesta("FijarRolSujeto", http.StatusForbidden, "autoescalamiento")
	if got := platformerrors.AsCategory(err); got != platformerrors.CategoryProhibido {
		t.Errorf("categoria = %d, se esperaba Prohibido", got)
	}
	if got := platformerrors.CodigoDe(err); got != "autoescalamiento" {
		t.Errorf("codigo = %q, se esperaba autoescalamiento", got)
	}
}

// TestDeStatusEsDeRespuestaSinCodigo: DeStatus sigue siendo DeRespuesta con
// código vacío (no se tocó a los call sites sin código).
func TestDeStatusEsDeRespuestaSinCodigo(t *testing.T) {
	if platformerrors.CodigoDe(DeStatus("X", http.StatusNotFound)) != "no_encontrado" {
		t.Error("DeStatus 404 debe dar no_encontrado")
	}
}

// El error de net/http trae la URL completa (ids, cursor) y el host: DeTransporte
// no los conserva en la cadena, pero sí distingue plazo y cancelación.
func TestDeTransporteNoConservaLaURL(t *testing.T) {
	ue := &url.Error{Op: "Get", URL: "http://10.0.0.7:9/x?cliente_id=SECRETO&cursor=SECRETO", Err: errors.New("connection refused 10.0.0.7")}
	err := DeTransporte("Op", ue)
	if s := fmt.Sprintf("%v %+v", err, err); strings.Contains(s, "SECRETO") || strings.Contains(s, "10.0.0.7") {
		t.Errorf("la URL o el host sobreviven: %s", s)
	}
	if platformerrors.AsCategory(err) != platformerrors.CategoryDegradado {
		t.Errorf("categoría %v", platformerrors.AsCategory(err))
	}
	if e := DeTransporte("Op", &url.Error{Op: "Get", URL: "http://h/?a=SECRETO", Err: context.DeadlineExceeded}); !errors.Is(e, context.DeadlineExceeded) || strings.Contains(e.Error(), "SECRETO") {
		t.Errorf("el plazo debe conservarse sin URL: %v", e)
	}
	if e := DeTransporte("Op", &url.Error{Op: "Get", URL: "http://h/", Err: context.Canceled}); !errors.Is(e, context.Canceled) {
		t.Errorf("la cancelación debe conservarse: %v", e)
	}
}
