package http

import (
	"context"
	"fmt"
	"net/http"
	"time"

	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	bff "github.com/AI27-Tech/pf-svc-bff"
	"github.com/AI27-Tech/pf-svc-bff/internal/agregacion"
	"github.com/AI27-Tech/pf-svc-bff/internal/errores"
)

// ProcesamientoHTTP implementa bff.ProcesamientoPort con el cliente generado de
// procesamiento. Respeta bff.PresupuestoProcesamiento (el mismo que debe usar el
// adaptador en proceso de core, I3): presupuesto corto, sin reintento ciego.
// Traduce los errores a la taxonomía de la plataforma.
type ProcesamientoHTTP struct {
	cli         *procclient.ClientWithResponses
	presupuesto time.Duration
}

var _ agregacion.ProcesamientoPort = (*ProcesamientoHTTP)(nil)

// NewProcesamientoHTTP crea el adaptador apuntando a la URL base de procesamiento.
func NewProcesamientoHTTP(baseURL string, doer procclient.HttpRequestDoer) (*ProcesamientoHTTP, error) {
	opts := []procclient.ClientOption{}
	if doer != nil {
		opts = append(opts, procclient.WithHTTPClient(doer))
	}
	cli, err := procclient.NewClientWithResponses(baseURL, opts...)
	if err != nil {
		return nil, fmt.Errorf("bff: crear cliente de procesamiento: %w", err)
	}
	return &ProcesamientoHTTP{cli: cli, presupuesto: bff.PresupuestoProcesamiento}, nil
}

// conBearerProcesamiento propaga el Bearer del usuario hacia procesamiento.
// Bearer vacío no añade cabecera (procesamiento responderá 401).
func conBearerProcesamiento(bearer string) procclient.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		if bearer != "" {
			req.Header.Set("Authorization", bearer)
		}
		return nil
	}
}

// ListarPosicionesViaje reenvía a procesamiento.listarPosicionesViaje.
func (a *ProcesamientoHTTP) ListarPosicionesViaje(ctx context.Context, bearer string, viajeID procclient.Id) (*procclient.PosicionesViaje, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ListarPosicionesViajeWithResponse(ctx, viajeID, conBearerProcesamiento(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarPosicionesViaje", err)
	}
	if resp.JSON200 == nil {
		return nil, errores.DeStatus("ListarPosicionesViaje", resp.StatusCode())
	}
	return resp.JSON200, nil
}

// ListarVehiculosMotiveSinEnlazar reenvía a
// procesamiento.listarVehiculosMotiveSinEnlazar (DEC-163 #15).
func (a *ProcesamientoHTTP) ListarVehiculosMotiveSinEnlazar(ctx context.Context, bearer string, params procclient.ListarVehiculosMotiveSinEnlazarParams) (*procclient.PaginaVehiculosMotiveVistos, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ListarVehiculosMotiveSinEnlazarWithResponse(ctx, &params, conBearerProcesamiento(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarVehiculosMotiveSinEnlazar", err)
	}
	if resp.JSON200 == nil {
		return nil, errores.DeStatus("ListarVehiculosMotiveSinEnlazar", resp.StatusCode())
	}
	return resp.JSON200, nil
}

// ObtenerCanalViaje reenvía a procesamiento.obtenerCanalViaje (DEC-170 #17). Decide
// por StatusCode: un 5xx también deja JSON200 nulo y no debe leerse como 204.
func (a *ProcesamientoHTTP) ObtenerCanalViaje(ctx context.Context, bearer string, viajeID procclient.Id) (*procclient.CanalSenal, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ObtenerCanalViajeWithResponse(ctx, viajeID, conBearerProcesamiento(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ObtenerCanalViaje", err)
	}
	switch resp.StatusCode() {
	case http.StatusOK:
		if resp.JSON200 == nil { // 200 sin Content-Type JSON: no es un aviso válido
			e := platformerrors.NewRoto("bff: ObtenerCanalViaje: 200 sin JSON aguas abajo")
			e.Codigo = agregacion.CodigoCanalSinJSON
			return nil, e
		}
		return resp.JSON200, nil
	case http.StatusNoContent:
		return nil, nil
	}
	return nil, errores.DeStatus("ObtenerCanalViaje", resp.StatusCode())
}

// ListarEstadoVivoFlota reenvía a procesamiento.listarEstadoVivoFlota (DEC-179).
// Un 200 sin JSON no es una lectura válida: sale como error, no como página vacía.
func (a *ProcesamientoHTTP) ListarEstadoVivoFlota(ctx context.Context, bearer string, params procclient.ListarEstadoVivoFlotaParams) (*procclient.EstadoVivoFlota, error) {
	ctx, cancel := context.WithTimeout(ctx, a.presupuesto)
	defer cancel()

	resp, err := a.cli.ListarEstadoVivoFlotaWithResponse(ctx, &params, conBearerProcesamiento(bearer))
	if err != nil {
		return nil, errores.DeTransporte("ListarEstadoVivoFlota", err)
	}
	if resp.JSON200 == nil {
		return nil, errores.DeStatus("ListarEstadoVivoFlota", resp.StatusCode())
	}
	return resp.JSON200, nil
}
