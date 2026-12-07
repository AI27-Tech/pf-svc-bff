package agregacion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// enlaceFake es el doble del enlace de Motive en catalogos: guarda lo recibido,
// responde lo configurado y cuenta las llamadas de lectura.
type enlaceFake struct {
	metodoEnlace string
	vehiculoRecb catclient.Id
	cuerpoRecb   catclient.EnlaceMotiveEntrada
	bearerEnlace string
	enlace       *catclient.EnlaceMotive
	enlaceVeh    *catclient.EnlaceMotiveVehiculo
	errEnlace    error

	// Lista de enlaces por cursor ("" es la primera página).
	enlacesPorCursor map[string]*catclient.PaginaEnlacesMotive
	errListaEnlaces  error
	llamadasEnlaces  int
	paramsEnlaces    []catclient.ListarEnlacesMotiveParams

	// Lista de vehículos por cursor para las sugerencias.
	vehiculosPorCursor map[string]*catclient.PaginaVehiculos
	errListaVehiculos  error
	llamadasVehiculos  int
}

func cursorClave(c *string) string {
	if c == nil {
		return ""
	}
	return *c
}

func (f *enlaceFake) anotar(m, bearer string, id catclient.Id) {
	f.metodoEnlace, f.bearerEnlace, f.vehiculoRecb = m, bearer, id
}

func (f *enlaceFake) ObtenerEnlaceMotiveVehiculo(_ context.Context, bearer string, id catclient.Id) (*catclient.EnlaceMotiveVehiculo, error) {
	f.anotar("Obtener", bearer, id)
	return f.enlaceVeh, f.errEnlace
}

func (f *enlaceFake) CrearEnlaceMotive(_ context.Context, bearer string, id catclient.Id, b catclient.EnlaceMotiveEntrada) (*catclient.EnlaceMotive, error) {
	f.anotar("Crear", bearer, id)
	f.cuerpoRecb = b
	return f.enlace, f.errEnlace
}

func (f *enlaceFake) CambiarEnlaceMotive(_ context.Context, bearer string, id catclient.Id, b catclient.EnlaceMotiveEntrada) (*catclient.EnlaceMotive, error) {
	f.anotar("Cambiar", bearer, id)
	f.cuerpoRecb = b
	return f.enlace, f.errEnlace
}

func (f *enlaceFake) QuitarEnlaceMotive(_ context.Context, bearer string, id catclient.Id) error {
	f.anotar("Quitar", bearer, id)
	return f.errEnlace
}

func (f *enlaceFake) ListarEnlacesMotive(_ context.Context, bearer string, p catclient.ListarEnlacesMotiveParams) (*catclient.PaginaEnlacesMotive, error) {
	f.anotar("Listar", bearer, catclient.Id{})
	f.llamadasEnlaces++
	f.paramsEnlaces = append(f.paramsEnlaces, p)
	if f.enlacesPorCursor == nil {
		return &catclient.PaginaEnlacesMotive{Items: []catclient.EnlaceMotive{}}, f.errListaEnlaces
	}
	return f.enlacesPorCursor[cursorClave(p.Cursor)], f.errListaEnlaces
}

// sinEnlazarFake es el doble de «sin enlazar» de procesamiento.
type sinEnlazarFake struct {
	sinEnlazar    *procclient.PaginaVehiculosMotiveVistos
	errSinEnlazar error
	llamadasSin   int
	paramsSin     procclient.ListarVehiculosMotiveSinEnlazarParams
	bearerSin     string
}

func (f *fakeProcesamiento) ListarVehiculosMotiveSinEnlazar(_ context.Context, bearer string, p procclient.ListarVehiculosMotiveSinEnlazarParams) (*procclient.PaginaVehiculosMotiveVistos, error) {
	f.llamadasSin++
	f.bearerSin, f.paramsSin = bearer, p
	return f.sinEnlazar, f.errSinEnlazar
}

func llamadasCatalogo(f *fakeCatalogos) int {
	return f.llamadasEnlaces + f.llamadasVehiculos + btoi(f.metodoEnlace != "")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

type rutaEnlace struct {
	nombre  string
	metodo  string
	cuerpo  string
	handler func(*Handlers) http.HandlerFunc
	id      string
}

func rutasEnlace(id string) []rutaEnlace {
	cuerpo := `{"vehicle_id":"M-1"}`
	return []rutaEnlace{
		{"obtener", http.MethodGet, "", func(h *Handlers) http.HandlerFunc { return h.ObtenerEnlaceMotiveVehiculo }, id},
		{"crear", http.MethodPost, cuerpo, func(h *Handlers) http.HandlerFunc { return h.CrearEnlaceMotive }, id},
		{"cambiar", http.MethodPut, cuerpo, func(h *Handlers) http.HandlerFunc { return h.CambiarEnlaceMotive }, id},
		{"quitar", http.MethodDelete, "", func(h *Handlers) http.HandlerFunc { return h.QuitarEnlaceMotive }, id},
		{"listar", http.MethodGet, "", func(h *Handlers) http.HandlerFunc { return h.ListarEnlacesMotive }, ""},
		{"sin-enlazar", http.MethodGet, "", func(h *Handlers) http.HandlerFunc { return h.ListarVehiculosMotiveSinEnlazar }, ""},
	}
}

// TestEnlaceMotiveGuardaDeRol: solo administrador, coordinador y jefe_operativo
// pasan en las seis rutas; el resto de los roles internos y el cliente reciben
// 403 sin llamar a catalogos ni a procesamiento (DEC-163 #3).
func TestEnlaceMotiveGuardaDeRol(t *testing.T) {
	casos := map[string]int{
		"administrador": 200, "coordinador": 200, "jefe_operativo": 200,
		"monitorista": 403, "supervisor": 403, "ejecutivo": 403, "reaccion": 403, "cotizacion": 403, "cliente": 403,
	}
	id := uuid.New()
	for _, ruta := range rutasEnlace(id.String()) {
		for rol, want := range casos {
			t.Run(ruta.nombre+"/"+rol, func(t *testing.T) {
				cat := &fakeCatalogos{}
				cat.enlace = &catclient.EnlaceMotive{Id: uuid.New()}
				cat.enlaceVeh = &catclient.EnlaceMotiveVehiculo{VehiculoId: id, Historia: []catclient.EnlaceMotive{}}
				pr := &fakeProcesamiento{}
				pr.sinEnlazar = &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{}}
				h := NewHandlers(Deps{Catalogos: cat, Procesamiento: pr})
				rec := peticionRol(t, ruta.handler(h), ruta.metodo, "/", ruta.id, ruta.cuerpo, rol)
				ok := rec.Code == 200 || rec.Code == 201 || rec.Code == 204
				if (want == 200) != ok {
					t.Fatalf("status %d, se esperaba %d; cuerpo: %s", rec.Code, want, rec.Body)
				}
				if want == 403 && (llamadasCatalogo(cat) != 0 || pr.llamadasSin != 0) {
					t.Errorf("un 403 no debe llamar aguas abajo: catalogos %d, procesamiento %d", llamadasCatalogo(cat), pr.llamadasSin)
				}
			})
		}
	}
}

// TestEnlaceMotiveReenvio: cuerpo, id y Bearer llegan a catalogos y cada método
// responde su código (201 crear, 200 cambiar y obtener, 204 quitar).
func TestEnlaceMotiveReenvio(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{}
	cat.enlace = &catclient.EnlaceMotive{Id: uuid.New(), VehicleId: "M-1", VehiculoId: id, Fuente: "motive"}
	cat.enlaceVeh = &catclient.EnlaceMotiveVehiculo{VehiculoId: id, Vigente: cat.enlace, Historia: []catclient.EnlaceMotive{}}
	h := NewHandlers(Deps{Catalogos: cat})
	quiere := map[string]struct {
		code   int
		metodo string
	}{"obtener": {200, "Obtener"}, "crear": {201, "Crear"}, "cambiar": {200, "Cambiar"}, "quitar": {204, "Quitar"}}
	for _, ruta := range rutasEnlace(id.String())[:4] {
		rec := peticionRol(t, ruta.handler(h), ruta.metodo, "/", ruta.id, ruta.cuerpo, "jefe_operativo")
		q := quiere[ruta.nombre]
		if rec.Code != q.code || cat.metodoEnlace != q.metodo || cat.vehiculoRecb != id || cat.bearerEnlace != "Bearer tok-roster" {
			t.Fatalf("%s: status %d método %q id %v bearer %q", ruta.nombre, rec.Code, cat.metodoEnlace, cat.vehiculoRecb, cat.bearerEnlace)
		}
		if (ruta.nombre == "crear" || ruta.nombre == "cambiar") && cat.cuerpoRecb.VehicleId != "M-1" {
			t.Errorf("%s: cuerpo reenviado %+v", ruta.nombre, cat.cuerpoRecb)
		}
		if ruta.nombre == "quitar" && rec.Body.Len() != 0 {
			t.Errorf("204 sin cuerpo, llegó %q", rec.Body)
		}
	}
}

// TestEnlaceMotiveErroresDeCatalogos: 400, 404 y 409 de catalogos salen con su
// status y el código de máquina del 409.
func TestEnlaceMotiveErroresDeCatalogos(t *testing.T) {
	casos := map[string]struct {
		err    error
		status int
		codigo string
	}{
		"400": {platformerrors.NewValidacion("vehicle_id vacío"), 400, ""},
		"404": {platformerrors.NewNoEncontrado("vehículo"), 404, ""},
		"409": {platformerrors.NewConflictoCodigo("vehicle_id_ya_enlazado", "ya enlazado"), 409, "vehicle_id_ya_enlazado"},
		"502": {platformerrors.NewDegradado("catalogos caído"), 503, ""},
	}
	id := uuid.New().String()
	for nombre, c := range casos {
		for _, ruta := range rutasEnlace(id)[:4] {
			t.Run(nombre+"/"+ruta.nombre, func(t *testing.T) {
				cat := &fakeCatalogos{}
				cat.errEnlace = c.err
				rec := peticionRol(t, rutaHandler(ruta, NewHandlers(Deps{Catalogos: cat})), ruta.metodo, "/", ruta.id, ruta.cuerpo, "administrador")
				if rec.Code != c.status {
					t.Fatalf("status %d, se esperaba %d", rec.Code, c.status)
				}
				var e bffclient.Error
				_ = json.Unmarshal(rec.Body.Bytes(), &e)
				if c.codigo != "" && e.Codigo != c.codigo {
					t.Errorf("código %q, se esperaba %q", e.Codigo, c.codigo)
				}
			})
		}
	}
}

func rutaHandler(r rutaEnlace, h *Handlers) http.HandlerFunc { return r.handler(h) }

// TestEnlaceMotiveEntradaInvalida: id que no es UUID y cuerpo con propiedades
// ajenas son 400 sin llamar a catalogos.
func TestEnlaceMotiveEntradaInvalida(t *testing.T) {
	cat := &fakeCatalogos{}
	h := NewHandlers(Deps{Catalogos: cat})
	rec := peticionRol(t, h.CrearEnlaceMotive, http.MethodPost, "/", "no-uuid", `{"vehicle_id":"M-1"}`, "administrador")
	if rec.Code != 400 {
		t.Errorf("id inválido: %d", rec.Code)
	}
	rec = peticionRol(t, h.CambiarEnlaceMotive, http.MethodPut, "/", uuid.NewString(), `{"vehicle_id":"M-1","vehiculo_id":"x"}`, "administrador")
	if rec.Code != 400 || llamadasCatalogo(cat) != 0 {
		t.Errorf("cuerpo con extras: %d, llamadas %d", rec.Code, llamadasCatalogo(cat))
	}
}

// TestListarEnlacesMotiveReenvia: cursor y solo_vigentes llegan a catalogos; un
// valor no booleano es 400.
func TestListarEnlacesMotiveReenvia(t *testing.T) {
	cat := &fakeCatalogos{}
	h := NewHandlers(Deps{Catalogos: cat})
	rec := peticionRol(t, h.ListarEnlacesMotive, http.MethodGet, "/?cursor=abc&solo_vigentes=false", "", "", "coordinador")
	p := cat.paramsEnlaces[0]
	if rec.Code != 200 || p.Cursor == nil || *p.Cursor != "abc" || p.SoloVigentes == nil || *p.SoloVigentes {
		t.Fatalf("status %d params %+v", rec.Code, p)
	}
	peticionRol(t, h.ListarEnlacesMotive, http.MethodGet, "/", "", "", "coordinador")
	if cat.paramsEnlaces[1].SoloVigentes != nil {
		t.Error("sin query no se manda solo_vigentes (catalogos usa true)")
	}
	if rec := peticionRol(t, h.ListarEnlacesMotive, http.MethodGet, "/?solo_vigentes=quizas", "", "", "coordinador"); rec.Code != 400 {
		t.Errorf("solo_vigentes inválido: %d", rec.Code)
	}
}

// --- Sugerencias --------------------------------------------------------------

func sp(s string) *string { return &s }

func motive(vehicleID string, number *string) procclient.VehiculoMotiveVisto {
	t := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return procclient.VehiculoMotiveVisto{Fuente: "motive", VehicleId: vehicleID, Number: number, PrimeraMuestraEn: t, UltimaMuestraEn: t}
}

func veh(eco string, estado catclient.VehiculoEstado) catclient.Vehiculo {
	return catclient.Vehiculo{Id: uuid.New(), Economico: sp(eco), Estado: estado, Tipo: "coche"}
}

func sinEnlazar(t *testing.T, cat *fakeCatalogos, pr *fakeProcesamiento, query string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	h := NewHandlers(Deps{Catalogos: cat, Procesamiento: pr})
	req := httptest.NewRequest(http.MethodGet, "/"+query, bytes.NewBufferString(""))
	req.Header.Set("Authorization", "Bearer tok-roster")
	rec := peticionRol(t, h.ListarVehiculosMotiveSinEnlazar, http.MethodGet, "/"+query, "", "", "jefe_operativo")
	_ = req
	return rec, rec.Body.String()
}

func decodificarSin(t *testing.T, rec *httptest.ResponseRecorder) bffclient.PaginaVehiculosMotiveSinEnlazar {
	t.Helper()
	var out bffclient.PaginaVehiculosMotiveSinEnlazar
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("status %d err %v cuerpo %s", rec.Code, err, rec.Body)
	}
	return out
}

// TestSugerenciasPorEconomico cubre coincidencia, mayúsculas y espacios,
// económicos repetidos, vehículo con enlace vigente, vehículo inactivo, y
// Motive sin number. Verifica además que `sugerencias` es [] y nunca null.
func TestSugerenciasPorEconomico(t *testing.T) {
	a1, a2 := veh("B2710", catclient.VehiculoEstadoActiva), veh("b2710", catclient.VehiculoEstadoActiva)
	enlazado := veh("B2711", catclient.VehiculoEstadoActiva)
	inactivo := veh("B2712", catclient.VehiculoEstadoInactiva)
	espacios := veh("  P-9 ", catclient.VehiculoEstadoActiva)
	otro := veh("Z-1", catclient.VehiculoEstadoActiva)
	sinEco := catclient.Vehiculo{Id: uuid.New(), Estado: catclient.VehiculoEstadoActiva, Tipo: "coche"}

	cat := &fakeCatalogos{}
	cat.vehiculosPorCursor = map[string]*catclient.PaginaVehiculos{"": {Items: []catclient.Vehiculo{a1, a2, enlazado, inactivo, espacios, otro, sinEco}}}
	cat.enlacesPorCursor = map[string]*catclient.PaginaEnlacesMotive{"": {Items: []catclient.EnlaceMotive{{Id: uuid.New(), VehiculoId: enlazado.Id}}}}
	pr := &fakeProcesamiento{}
	pr.sinEnlazar = &procclient.PaginaVehiculosMotiveVistos{CursorSiguiente: sp("sig"), Items: []procclient.VehiculoMotiveVisto{
		motive("v1", sp(" B2710 ")), // coincide con a1 y a2 (repetido, sin distinguir mayúsculas)
		motive("v2", sp("B2711")),   // su vehículo ya tiene enlace vigente
		motive("v3", sp("B2712")),   // su vehículo está inactivo
		motive("v4", sp("p-9")),     // el económico del catálogo trae espacios
		motive("v5", nil),           // Motive sin number
		motive("v6", sp("   ")),     // number en blanco no coincide con nada
		motive("v7", sp("NOEXISTE")),
	}}
	rec, cuerpo := sinEnlazar(t, cat, pr, "?cursor=c0")
	out := decodificarSin(t, rec)
	if pr.paramsSin.Cursor == nil || *pr.paramsSin.Cursor != "c0" || out.CursorSiguiente == nil || *out.CursorSiguiente != "sig" || pr.bearerSin != "Bearer tok-roster" {
		t.Errorf("el cursor y el bearer deben pasar tal cual: %+v siguiente %v bearer %q", pr.paramsSin, out.CursorSiguiente, pr.bearerSin)
	}
	ids := func(i int) []uuid.UUID {
		var r []uuid.UUID
		for _, s := range out.Items[i].Sugerencias {
			r = append(r, s.VehiculoId)
		}
		return r
	}
	if g := ids(0); len(g) != 2 || g[0] != a1.Id || g[1] != a2.Id {
		t.Errorf("v1 debe traer las dos coincidencias, trajo %v", g)
	}
	if out.Items[0].Sugerencias[1].Economico != "b2710" {
		t.Errorf("la sugerencia lleva el económico del catálogo: %+v", out.Items[0].Sugerencias[1])
	}
	if g := ids(3); len(g) != 1 || g[0] != espacios.Id {
		t.Errorf("v4 (espacios en el catálogo): %v", g)
	}
	for _, i := range []int{1, 2, 4, 5, 6} {
		if len(out.Items[i].Sugerencias) != 0 {
			t.Errorf("item %d no debe sugerir: %+v", i, out.Items[i].Sugerencias)
		}
	}
	if n := strings.Count(cuerpo, `"sugerencias":[]`); n != 5 || strings.Contains(cuerpo, `"sugerencias":null`) {
		t.Errorf("sugerencias debe ser [] y nunca null (vacíos %d): %s", n, cuerpo)
	}
	// Los enlaces se piden solo vigentes.
	if p := cat.paramsEnlaces[0]; p.SoloVigentes == nil || !*p.SoloVigentes {
		t.Errorf("enlaces: solo_vigentes debe ir true, fue %+v", p)
	}
}

// TestSugerenciasPaginaHastaAgotarSinNMasUno: el catálogo y los enlaces se
// recorren completos con una llamada por página, sin importar cuántos
// vehículos de Motive haya en la lista.
func TestSugerenciasPaginaHastaAgotarSinNMasUno(t *testing.T) {
	v1, v2, v3 := veh("A-1", catclient.VehiculoEstadoActiva), veh("A-2", catclient.VehiculoEstadoActiva), veh("A-3", catclient.VehiculoEstadoActiva)
	cat := &fakeCatalogos{}
	cat.vehiculosPorCursor = map[string]*catclient.PaginaVehiculos{
		"":   {Items: []catclient.Vehiculo{v1}, CursorSiguiente: sp("p2")},
		"p2": {Items: []catclient.Vehiculo{v2}, CursorSiguiente: sp("p3")},
		"p3": {Items: []catclient.Vehiculo{v3}},
	}
	cat.enlacesPorCursor = map[string]*catclient.PaginaEnlacesMotive{
		"":   {Items: []catclient.EnlaceMotive{{VehiculoId: v1.Id}}, CursorSiguiente: sp("e2")},
		"e2": {Items: []catclient.EnlaceMotive{{VehiculoId: v3.Id}}},
	}
	pr := &fakeProcesamiento{}
	pr.sinEnlazar = &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{
		motive("m1", sp("A-1")), motive("m2", sp("A-2")), motive("m3", sp("A-3")), motive("m4", sp("a-2")), motive("m5", sp("a-9")),
	}}
	rec, _ := sinEnlazar(t, cat, pr, "")
	out := decodificarSin(t, rec)
	if cat.llamadasVehiculos != 3 || cat.llamadasEnlaces != 2 || pr.llamadasSin != 1 {
		t.Errorf("llamadas: vehículos %d (3), enlaces %d (2), procesamiento %d (1)", cat.llamadasVehiculos, cat.llamadasEnlaces, pr.llamadasSin)
	}
	cuenta := []int{0, 1, 0, 1, 0} // A-1 y A-3 tienen enlace; solo A-2 se sugiere (dos veces)
	for i, n := range cuenta {
		if len(out.Items[i].Sugerencias) != n {
			t.Errorf("item %d: %d sugerencias, se esperaban %d", i, len(out.Items[i].Sugerencias), n)
		}
	}
}

// TestSugerenciasNoLlamaACatalogosSinNumber: si ningún elemento trae number no
// hay nada que sugerir y catalogos no se toca.
func TestSugerenciasNoLlamaACatalogosSinNumber(t *testing.T) {
	cat := &fakeCatalogos{}
	pr := &fakeProcesamiento{}
	pr.sinEnlazar = &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{motive("m1", nil)}}
	rec, cuerpo := sinEnlazar(t, cat, pr, "")
	decodificarSin(t, rec)
	if llamadasCatalogo(cat) != 0 || !strings.Contains(cuerpo, `"sugerencias":[]`) {
		t.Errorf("llamadas a catalogos %d, cuerpo %s", llamadasCatalogo(cat), cuerpo)
	}
}

// TestSugerenciasDegradaSiCatalogosFalla: un fallo al leer vehículos o enlaces
// (o un cursor que no termina) devuelve la lista con `sugerencias: []`, 200.
func TestSugerenciasDegradaSiCatalogosFalla(t *testing.T) {
	casos := map[string]func(*fakeCatalogos){
		"vehículos": func(c *fakeCatalogos) { c.errListaVehiculos = errors.New("catalogos caído") },
		"enlaces":   func(c *fakeCatalogos) { c.errListaEnlaces = errors.New("catalogos caído") },
		"cursor que no termina": func(c *fakeCatalogos) {
			c.vehiculosPorCursor[""] = &catclient.PaginaVehiculos{Items: []catclient.Vehiculo{}, CursorSiguiente: sp("x")}
			c.vehiculosPorCursor["x"] = &catclient.PaginaVehiculos{Items: []catclient.Vehiculo{}, CursorSiguiente: sp("x")}
		},
	}
	for nombre, rompe := range casos {
		t.Run(nombre, func(t *testing.T) {
			cat := &fakeCatalogos{}
			cat.vehiculosPorCursor = map[string]*catclient.PaginaVehiculos{"": {Items: []catclient.Vehiculo{veh("A-1", catclient.VehiculoEstadoActiva)}}}
			rompe(cat)
			pr := &fakeProcesamiento{}
			pr.sinEnlazar = &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{motive("m1", sp("A-1"))}}
			rec, cuerpo := sinEnlazar(t, cat, pr, "")
			out := decodificarSin(t, rec)
			if len(out.Items) != 1 || !strings.Contains(cuerpo, `"sugerencias":[]`) {
				t.Errorf("debe salir la lista con sugerencias vacías: %s", cuerpo)
			}
		})
	}
}

// TestSinEnlazarFallaProcesamiento: error de dependencia como el resto del bff;
// sin procesamiento configurado, 503.
func TestSinEnlazarFallaProcesamiento(t *testing.T) {
	cat := &fakeCatalogos{}
	pr := &fakeProcesamiento{}
	pr.errSinEnlazar = platformerrors.NewDegradado("procesamiento caído")
	if rec, _ := sinEnlazar(t, cat, pr, ""); rec.Code != http.StatusServiceUnavailable || llamadasCatalogo(cat) != 0 {
		t.Errorf("status %d, llamadas a catalogos %d", rec.Code, llamadasCatalogo(cat))
	}
	pr = &fakeProcesamiento{}
	pr.errSinEnlazar = platformerrors.NewRoto("procesamiento 500")
	if rec, _ := sinEnlazar(t, cat, pr, ""); rec.Code != http.StatusBadGateway && rec.Code != http.StatusInternalServerError {
		t.Errorf("roto: status %d", rec.Code)
	}
	h := NewHandlers(Deps{Catalogos: cat})
	if rec := peticionRol(t, h.ListarVehiculosMotiveSinEnlazar, http.MethodGet, "/", "", "", "administrador"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("sin procesamiento: %d", rec.Code)
	}
}

// TestEnlaceMotiveGuardaConClaimsExplicitos: la audiencia no se deriva del rol.
// Cliente con un rol permitido, rol interno desconocido o vacío y sin claims no
// pasan, y el 403/401 gana sobre un id o cuerpo inválidos sin llamar aguas abajo.
func TestEnlaceMotiveGuardaConClaimsExplicitos(t *testing.T) {
	casos := []struct {
		nombre string
		claims *auth.Claims
		status int
	}{
		{"cliente con administrador", &auth.Claims{Rol: "administrador", Audiencia: auth.AudienciaCliente}, 403},
		{"cliente con coordinador", &auth.Claims{Rol: "coordinador", Audiencia: auth.AudienciaCliente}, 403},
		{"cliente con jefe_operativo", &auth.Claims{Rol: "jefe_operativo", Audiencia: auth.AudienciaCliente}, 403},
		{"interno con rol desconocido", &auth.Claims{Rol: "inventado", Audiencia: auth.AudienciaInterno}, 403},
		{"interno con rol vacío", &auth.Claims{Rol: "", Audiencia: auth.AudienciaInterno}, 403},
		{"sin claims", nil, 401},
	}
	for _, c := range casos {
		for _, ruta := range rutasEnlace("no-uuid") { // id inválido: el 403 debe ganar al 400
			t.Run(c.nombre+"/"+ruta.nombre, func(t *testing.T) {
				cat, pr := &fakeCatalogos{}, &fakeProcesamiento{}
				h := NewHandlers(Deps{Catalogos: cat, Procesamiento: pr})
				cuerpo := ruta.cuerpo
				if cuerpo != "" {
					cuerpo = `{"roto":` // cuerpo inválido
				}
				rec := peticionClaims(t, ruta.handler(h), ruta.metodo, "/?solo_vigentes=quizas", ruta.id, cuerpo, c.claims)
				if rec.Code != c.status {
					t.Fatalf("status %d, se esperaba %d: %s", rec.Code, c.status, rec.Body)
				}
				if llamadasCatalogo(cat) != 0 || pr.llamadasSin != 0 {
					t.Errorf("llamadas aguas abajo: catalogos %d, procesamiento %d", llamadasCatalogo(cat), pr.llamadasSin)
				}
			})
		}
	}
}

// TestRecorridoPorCursorCorta: un cursor repetido hace como máximo 2 llamadas;
// uno que avanza sin fin se corta en el tope.
func TestRecorridoPorCursorCorta(t *testing.T) {
	casos := map[string]struct {
		sig func(c *string) string
		max int
	}{
		"repetido": {func(*string) string { return "x" }, 2},
		"ciclo": {func(c *string) string {
			if c != nil && *c == "a" {
				return "b"
			}
			return "a"
		}, 3},
		"sin fin": {func(*string) string { return uuid.NewString() }, maxPaginasCatalogo},
	}
	for nombre, c := range casos {
		t.Run(nombre, func(t *testing.T) {
			llamadas := 0
			err := recorrerPaginas(func(cur *string) ([]int, *string, error) {
				llamadas++
				s := c.sig(cur)
				return nil, &s, nil
			}, func(int) {})
			if err == nil || llamadas > c.max || llamadas < 2 {
				t.Errorf("err %v, llamadas %d (máximo %d)", err, llamadas, c.max)
			}
		})
	}
	// De punta a punta: la petición degrada y no pasa de 2 llamadas a catalogos.
	cat := &fakeCatalogos{enlacesPorCursor: map[string]*catclient.PaginaEnlacesMotive{
		"": {Items: []catclient.EnlaceMotive{}, CursorSiguiente: sp("x")}, "x": {Items: []catclient.EnlaceMotive{}, CursorSiguiente: sp("x")}}}
	pr := &fakeProcesamiento{sinEnlazar: &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{motive("m1", sp("A-1"))}}}
	rec, cuerpo := sinEnlazar(t, cat, pr, "")
	decodificarSin(t, rec)
	if cat.llamadasEnlaces != 2 || !strings.Contains(cuerpo, `"sugerencias":[]`) {
		t.Errorf("llamadas a enlaces %d (2), cuerpo %s", cat.llamadasEnlaces, cuerpo)
	}
}

// TestSugerenciasComparacionDelEconomico (DEC-163 #5): sin distinguir
// mayúsculas y sin espacios en los extremos; los internos no se colapsan.
// Deduplica por vehiculo_id y descarta enlaces cerrados.
func TestSugerenciasComparacionDelEconomico(t *testing.T) {
	enie := veh("Ñandú-1", catclient.VehiculoEstadoActiva)
	nbsp := veh("\u00a0N-2\u00a0", catclient.VehiculoEstadoActiva)
	mixto := veh("aBc-3", catclient.VehiculoEstadoActiva)
	interno := veh("B 2710", catclient.VehiculoEstadoActiva)
	cerrado := veh("C-4", catclient.VehiculoEstadoActiva)
	cierre := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cat := &fakeCatalogos{}
	cat.vehiculosPorCursor = map[string]*catclient.PaginaVehiculos{
		"":   {Items: []catclient.Vehiculo{enie, nbsp, mixto, interno, cerrado}, CursorSiguiente: sp("p2")},
		"p2": {Items: []catclient.Vehiculo{mixto}}, // repetido por una inserción durante la paginación
	}
	cat.enlacesPorCursor = map[string]*catclient.PaginaEnlacesMotive{"": {Items: []catclient.EnlaceMotive{{VehiculoId: cerrado.Id, VigenteHasta: &cierre}}}}
	pr := &fakeProcesamiento{sinEnlazar: &procclient.PaginaVehiculosMotiveVistos{Items: []procclient.VehiculoMotiveVisto{
		motive("m1", sp("ñANDÚ-1")), motive("m2", sp("\u00a0n-2 ")), motive("m3", sp("ABC-3")),
		motive("m4", sp("B2710")), motive("m5", sp("B  2710")), motive("m6", sp("c-4")),
	}}}
	rec, _ := sinEnlazar(t, cat, pr, "")
	out := decodificarSin(t, rec)
	quiere := []int{1, 1, 1, 0, 0, 1} // m4 y m5: los espacios internos no se colapsan
	for i, n := range quiere {
		if len(out.Items[i].Sugerencias) != n {
			t.Errorf("item %d: %d sugerencias, se esperaban %d", i, len(out.Items[i].Sugerencias), n)
		}
	}
}

// TestCambiarEnlaceMotiveConserva409: como crear, el código del 409 sale tal cual.
func TestCambiarEnlaceMotiveConserva409(t *testing.T) {
	cat := &fakeCatalogos{errEnlace: platformerrors.NewConflictoCodigo("vehicle_id_ya_enlazado", "ya enlazado")}
	rec := peticionRol(t, NewHandlers(Deps{Catalogos: cat}).CambiarEnlaceMotive, http.MethodPut, "/", uuid.NewString(), `{"vehicle_id":"M-1"}`, "administrador")
	var e bffclient.Error
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != 409 || e.Codigo != "vehicle_id_ya_enlazado" {
		t.Errorf("status %d código %q", rec.Code, e.Codigo)
	}
}
