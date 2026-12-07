package agregacion

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/roles"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
)

// --- Enlace de vehículos de Motive (E2-T12, DEC-163, E5-HU-039) --------------
//
// Cinco rutas reenvían a catalogos (el enlace, que él valida y versiona) y la
// lista «sin enlazar» a procesamiento. El bff no calcula la unidad ni valida el
// enlace: aplica la guarda de rol, arma las sugerencias por número económico y
// traduce errores. Ni catalogos ni procesamiento revisan rol.

// rolesEnlaceMotive crean, cambian, quitan y leen el enlace (DEC-163 #3). La
// lectura por otros roles internos es un pendiente de DEC-163.
var rolesEnlaceMotive = map[roles.Rol]bool{
	roles.RolAdministrador: true,
	roles.RolCoordinador:   true,
	roles.RolJefeOperativo: true,
}

// maxPaginasCatalogo acota las llamadas a catalogos por recorrido. Catalogos
// pagina de 50 y ~100 vehículos son 2 páginas, así que 40 cubre 2000 con holgura.
// Un cursor repetido se corta antes, sin esperar al tope.
const maxPaginasCatalogo = 40

// enlaceMotiveVehiculo exige audiencia Interna, rol y lee el {id} del vehículo.
// Se evalúa antes de llamar a catalogos: un rol sin permiso no distingue si el
// vehículo existe.
func (h *Handlers) enlaceMotiveVehiculo(w http.ResponseWriter, r *http.Request, op string) (catclient.Id, bool) {
	if !h.soloInterno(w, r, op) {
		return catclient.Id{}, false
	}
	return h.recursoConRol(w, r, op, rolesEnlaceMotive)
}

// ObtenerEnlaceMotiveVehiculo reenvía a catalogos.obtenerEnlaceMotiveVehiculo.
func (h *Handlers) ObtenerEnlaceMotiveVehiculo(w http.ResponseWriter, r *http.Request) {
	id, ok := h.enlaceMotiveVehiculo(w, r, "obtenerEnlaceMotiveVehiculo")
	if !ok {
		return
	}
	e, err := h.deps.Catalogos.ObtenerEnlaceMotiveVehiculo(r.Context(), r.Header.Get("Authorization"), id)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, e)
}

// CrearEnlaceMotive reenvía a catalogos.crearEnlaceMotive (201). Las reglas del
// enlace (400, 404, 409) son de catalogos y se propagan.
func (h *Handlers) CrearEnlaceMotive(w http.ResponseWriter, r *http.Request) {
	const op = "crearEnlaceMotive"
	id, ok := h.enlaceMotiveVehiculo(w, r, op)
	if !ok {
		return
	}
	var c bffclient.EnlaceMotiveEntrada
	if err := decodificarEstricto(r, &c); err != nil {
		escribirError(w, err)
		return
	}
	e, err := h.deps.Catalogos.CrearEnlaceMotive(r.Context(), r.Header.Get("Authorization"), id, catclient.EnlaceMotiveEntrada{VehicleId: c.VehicleId})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusCreated, e)
}

// CambiarEnlaceMotive reenvía a catalogos.cambiarEnlaceMotive (200).
func (h *Handlers) CambiarEnlaceMotive(w http.ResponseWriter, r *http.Request) {
	const op = "cambiarEnlaceMotive"
	id, ok := h.enlaceMotiveVehiculo(w, r, op)
	if !ok {
		return
	}
	var c bffclient.EnlaceMotiveEntrada
	if err := decodificarEstricto(r, &c); err != nil {
		escribirError(w, err)
		return
	}
	e, err := h.deps.Catalogos.CambiarEnlaceMotive(r.Context(), r.Header.Get("Authorization"), id, catclient.EnlaceMotiveEntrada{VehicleId: c.VehicleId})
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, e)
}

// QuitarEnlaceMotive reenvía a catalogos.quitarEnlaceMotive (204).
func (h *Handlers) QuitarEnlaceMotive(w http.ResponseWriter, r *http.Request) {
	id, ok := h.enlaceMotiveVehiculo(w, r, "quitarEnlaceMotive")
	if !ok {
		return
	}
	if err := h.deps.Catalogos.QuitarEnlaceMotive(r.Context(), r.Header.Get("Authorization"), id); err != nil {
		escribirError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListarEnlacesMotive reenvía a catalogos.listarEnlacesMotive. `solo_vigentes`
// por defecto es true en catalogos: si el query no lo trae no se manda. Un valor
// que no es booleano es 400.
func (h *Handlers) ListarEnlacesMotive(w http.ResponseWriter, r *http.Request) {
	const op = "listarEnlacesMotive"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesEnlaceMotive) {
		return
	}
	params := catclient.ListarEnlacesMotiveParams{Cursor: cursorDe(r)}
	if s := r.URL.Query().Get("solo_vigentes"); s != "" {
		switch s {
		case "true", "false":
			v := s == "true"
			params.SoloVigentes = &v
		default:
			escribirError(w, platformerrors.NewValidacion("bff: %s: solo_vigentes debe ser true o false", op))
			return
		}
	}
	p, err := h.deps.Catalogos.ListarEnlacesMotive(r.Context(), r.Header.Get("Authorization"), params)
	if err != nil {
		escribirError(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, p)
}

// ListarVehiculosMotiveSinEnlazar pide a procesamiento los vehículos de Motive
// vistos sin enlace vigente y le agrega a cada uno `sugerencias`. Las
// sugerencias son degradables (bff.md (d)): si catalogos falla, la lista sale
// con `sugerencias: []`. Si procesamiento falla, es error de dependencia.
func (h *Handlers) ListarVehiculosMotiveSinEnlazar(w http.ResponseWriter, r *http.Request) {
	const op = "listarVehiculosMotiveSinEnlazar"
	if !h.soloInterno(w, r, op) || !h.soloRoles(w, r, op, rolesEnlaceMotive) {
		return
	}
	if h.deps.Procesamiento == nil {
		escribirError(w, platformerrors.NewDegradado("bff: %s: procesamiento no está configurado", op))
		return
	}
	bearer := r.Header.Get("Authorization")
	pag, err := h.deps.Procesamiento.ListarVehiculosMotiveSinEnlazar(r.Context(), bearer, procclient.ListarVehiculosMotiveSinEnlazarParams{Cursor: cursorDe(r)})
	if err != nil {
		escribirError(w, err)
		return
	}
	if pag == nil {
		escribirError(w, platformerrors.NewRoto("bff: %s: procesamiento respondió vacío", op))
		return
	}
	sug := h.sugerenciasPorEconomico(r.Context(), bearer, pag.Items)
	out := bffclient.PaginaVehiculosMotiveSinEnlazar{
		CursorSiguiente: pag.CursorSiguiente,
		Items:           make([]bffclient.VehiculoMotiveSinEnlazar, 0, len(pag.Items)),
	}
	for _, v := range pag.Items {
		s := []bffclient.SugerenciaEnlaceMotive{} // nunca null en el JSON
		if v.Number != nil {
			s = append(s, sug[claveEconomico(*v.Number)]...)
		}
		out.Items = append(out.Items, bffclient.VehiculoMotiveSinEnlazar{
			Fuente: v.Fuente, VehicleId: v.VehicleId, Number: v.Number, Vin: v.Vin,
			PrimeraMuestraEn: v.PrimeraMuestraEn, UltimaMuestraEn: v.UltimaMuestraEn,
			Sugerencias: s,
		})
	}
	escribirJSON(w, http.StatusOK, out)
}

// claveEconomico es la regla de comparación del número económico (DEC-163 #5):
// sin distinguir mayúsculas y sin espacios en los extremos. Es regla del bff, no
// del contrato. La clave vacía no coincide con nada.
func claveEconomico(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// sugerenciasPorEconomico devuelve, por clave de económico, los vehículos del
// catálogo activos y sin enlace vigente que coinciden con algún `number` de la
// página. Recorre el catálogo de vehículos y los enlaces vigentes UNA vez por
// petición (no por vehículo de Motive) y solo si algún elemento trae `number`.
// Ante cualquier fallo de catalogos devuelve nil: la lista sale sin sugerencias.
func (h *Handlers) sugerenciasPorEconomico(ctx context.Context, bearer string, items []procclient.VehiculoMotiveVisto) map[string][]bffclient.SugerenciaEnlaceMotive {
	claves := map[string]bool{}
	for _, v := range items {
		if v.Number != nil && claveEconomico(*v.Number) != "" {
			claves[claveEconomico(*v.Number)] = true
		}
	}
	if len(claves) == 0 || h.deps.Catalogos == nil {
		return nil
	}
	enlazados := map[catclient.Id]bool{}
	err := recorrerPaginas(func(cursor *string) ([]catclient.EnlaceMotive, *string, error) {
		solo := true
		p, err := h.deps.Catalogos.ListarEnlacesMotive(ctx, bearer, catclient.ListarEnlacesMotiveParams{Cursor: cursor, SoloVigentes: &solo})
		if err != nil {
			return nil, nil, err
		}
		if p == nil {
			return nil, nil, errors.New("respuesta vacía")
		}
		return p.Items, p.CursorSiguiente, nil
	}, func(e catclient.EnlaceMotive) {
		if e.VigenteHasta == nil { // un enlace cerrado no ocupa al vehículo
			enlazados[e.VehiculoId] = true
		}
	})
	if err != nil {
		slog.WarnContext(ctx, "bff: sin sugerencias de enlace, enlaces vigentes no disponibles", slog.Any("error", err))
		return nil
	}
	out := map[string][]bffclient.SugerenciaEnlaceMotive{}
	vistos := map[catclient.Id]bool{} // una inserción durante la paginación puede repetir un vehículo
	err = recorrerPaginas(func(cursor *string) ([]catclient.Vehiculo, *string, error) {
		p, err := h.deps.Catalogos.ListarVehiculos(ctx, bearer, catclient.ListarVehiculosParams{Cursor: cursor})
		if err != nil {
			return nil, nil, err
		}
		if p == nil {
			return nil, nil, errors.New("respuesta vacía")
		}
		return p.Items, p.CursorSiguiente, nil
	}, func(v catclient.Vehiculo) {
		if v.Estado != catclient.VehiculoEstadoActiva || v.Economico == nil || enlazados[v.Id] || vistos[v.Id] {
			return
		}
		vistos[v.Id] = true
		if k := claveEconomico(*v.Economico); claves[k] {
			out[k] = append(out[k], bffclient.SugerenciaEnlaceMotive{VehiculoId: v.Id, Economico: *v.Economico})
		}
	})
	if err != nil {
		slog.WarnContext(ctx, "bff: sin sugerencias de enlace, catálogo de vehículos no disponible", slog.Any("error", err))
		return nil
	}
	return out
}

// recorrerPaginas pide páginas hasta que el cursor siguiente sea nulo o vacío y
// pasa cada elemento a cada. Falla si el cursor siguiente ya se pidió (repetido
// o ciclo) o si superan maxPaginasCatalogo.
func recorrerPaginas[T any](pagina func(cursor *string) ([]T, *string, error), cada func(T)) error {
	var cursor *string
	pedidos := map[string]bool{}
	for i := 0; i < maxPaginasCatalogo; i++ {
		items, sig, err := pagina(cursor)
		if err != nil {
			return err
		}
		for _, it := range items {
			cada(it)
		}
		if sig == nil || *sig == "" {
			return nil
		}
		if pedidos[*sig] {
			return errors.New("el cursor se repite")
		}
		pedidos[*sig] = true
		cursor = sig
	}
	return errors.New("el cursor no termina")
}
