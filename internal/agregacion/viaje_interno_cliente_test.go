package agregacion

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// DEC-184: obtenerViajeInterno llena viaje.cliente con la misma lectura por lote
// de catalogos que la bandeja; ninguna otra operación ni la audiencia Cliente.

func detalleConCliente(clienteID *uuid.UUID) *fakeOperacion {
	op := viajeEn(opclient.ENTRANSITO)
	op.detalle.Viaje.ClienteId = clienteID
	op.viaje = &op.detalle.Viaje
	op.transicionarViaje = &op.detalle.Viaje
	return op
}

// clienteDelDetalle sirve obtenerViajeInterno y devuelve el status y el JSON de viaje.cliente.
func clienteDelDetalle(t *testing.T, op *fakeOperacion, cat CatalogosPort) (int, json.RawMessage) {
	t.Helper()
	rec := peticionRol(t, NewHandlers(Deps{Operacion: op, Catalogos: cat}).ObtenerViajeInterno, http.MethodGet, "/", viajeID, "", "jefe_operativo")
	if rec.Code != http.StatusOK {
		return rec.Code, nil
	}
	var d struct {
		Viaje map[string]json.RawMessage `json:"viaje"`
	}
	decodificarCuerpo(t, rec, &d)
	return rec.Code, d.Viaje["cliente"]
}

func TestViajeInternoClienteConNombre(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Centro"}}}
	st, raw := clienteDelDetalle(t, detalleConCliente(&id), cat)
	var c bffclient.ClienteViajeResumen
	if err := json.Unmarshal(raw, &c); st != http.StatusOK || err != nil || c.Id != id || c.Nombre == nil || *c.Nombre != "Cliente Centro" {
		t.Fatalf("status %d, cliente %s (%v)", st, raw, err)
	}
	if len(cat.loteRecibido) != 1 || len(cat.loteRecibido[0]) != 1 || cat.loteRecibido[0][0] != id {
		t.Errorf("se esperaba una sola lectura por lote con el cliente, hubo %v", cat.loteRecibido)
	}
}

// Un nombre vacío en catalogos sale ausente (contrato ClienteViajeResumen: el
// consumidor muestra el id); un "" no caería al id con `nombre ?? id`.
func TestViajeInternoClienteNombreVacioSaleSinNombre(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: ""}}}
	_, raw := clienteDelDetalle(t, detalleConCliente(&id), cat)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m["id"] == nil {
		t.Fatalf("cliente = %s (%v)", raw, err)
	}
	if _, hay := m["nombre"]; hay {
		t.Errorf("nombre vacío debe omitirse, salió %s", raw)
	}
}

// Un cliente que ya no está en catalogos sale solo con su id (como la bandeja).
func TestViajeInternoClienteInexistenteSaleSoloConId(t *testing.T) {
	id := uuid.New()
	_, raw := clienteDelDetalle(t, detalleConCliente(&id), &fakeCatalogos{})
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m["id"] == nil || m["nombre"] != nil {
		t.Fatalf("cliente = %s (%v)", raw, err)
	}
}

// Si catalogos falla, el detalle responde 200 sin `cliente` (conserva `cliente_id`).
func TestViajeInternoCatalogosDegradadoOmiteCliente(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{err: platformerrors.NewDegradado("catalogos caído")}
	st, raw := clienteDelDetalle(t, detalleConCliente(&id), cat)
	if st != http.StatusOK || raw != nil {
		t.Fatalf("status %d, cliente %s; se esperaba 200 sin cliente", st, raw)
	}
}

// Un viaje sin cliente_id no consulta catalogos ni trae `cliente`.
func TestViajeInternoSinClienteNoConsultaCatalogos(t *testing.T) {
	cat := &fakeCatalogos{}
	st, raw := clienteDelDetalle(t, detalleConCliente(nil), cat)
	if st != http.StatusOK || raw != nil || len(cat.loteRecibido) != 0 {
		t.Fatalf("status %d, cliente %s, lotes %v", st, raw, cat.loteRecibido)
	}
}

// Sin catalogos cableado (cmd/api standalone) el detalle sale 200 y sin `cliente`.
func TestViajeInternoSinPuertoCatalogosOmiteCliente(t *testing.T) {
	id := uuid.New()
	st, raw := clienteDelDetalle(t, detalleConCliente(&id), nil)
	if st != http.StatusOK || raw != nil {
		t.Fatalf("status %d, cliente %s; se esperaba 200 sin cliente", st, raw)
	}
}

// Alcance antes que catalogos: si operacion niega el viaje, o el rol no lee viajes,
// catalogos no se llama.
func TestViajeInternoNoLeeCatalogosSiSeNiegaElAlcance(t *testing.T) {
	id := uuid.New()
	for nombre, c := range map[string]struct {
		rol string
		err error
		st  int
	}{
		"operacion 404 por alcance": {"jefe_operativo", platformerrors.NewNoEncontrado("viaje"), http.StatusNotFound},
		"rol ejecutivo":             {"ejecutivo", nil, http.StatusForbidden},
		"audiencia cliente":         {"cliente", nil, http.StatusForbidden},
	} {
		t.Run(nombre, func(t *testing.T) {
			op := detalleConCliente(&id)
			op.err = c.err
			cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Centro"}}}
			rec := peticionRol(t, NewHandlers(Deps{Operacion: op, Catalogos: cat}).ObtenerViajeInterno, http.MethodGet, "/", viajeID, "", c.rol)
			if rec.Code != c.st || len(cat.loteRecibido) != 0 {
				t.Errorf("status %d (se esperaba %d), lecturas a catalogos %v", rec.Code, c.st, cat.loteRecibido)
			}
		})
	}
}

// capturaLog redirige slog a un buffer durante la prueba.
func capturaLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	anterior := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(anterior) })
	return &buf
}

// 401/403 de catalogos es configuración o permisos rotos: 200 sin cliente pero a
// nivel Error; timeouts y 5xx siguen en Warn. El log no lleva la URL interna con el
// cliente_id (los errores de net/http la incluyen), ni token ni nombre.
func TestViajeInternoCatalogosFalloNivelDeLog(t *testing.T) {
	id := uuid.New()
	url := "Get \"http://catalogos.interno/api/v1/clientes?ids=" + id.String() + "\": Bearer token-secreto"
	for nombre, c := range map[string]struct {
		err    error
		nivel  string
		status string
	}{
		"401":     {platformerrors.NewNoAutorizado("%s", url), "level=ERROR", "status=401"},
		"403":     {platformerrors.NewProhibido("%s", url), "level=ERROR", "status=403"},
		"timeout": {platformerrors.NewDegradado("%s", url), "level=WARN", "status=503"},
		"5xx":     {platformerrors.NewRoto("%s", url), "level=WARN", "status=502"},
	} {
		t.Run(nombre, func(t *testing.T) {
			buf := capturaLog(t)
			cat := &fakeCatalogos{err: c.err, clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Secreto SA"}}}
			st, raw := clienteDelDetalle(t, detalleConCliente(&id), cat)
			if st != http.StatusOK || raw != nil {
				t.Fatalf("status %d, cliente %s; se esperaba 200 sin cliente", st, raw)
			}
			log := buf.String()
			if !strings.Contains(log, c.nivel) || !strings.Contains(log, c.status) || !strings.Contains(log, "componente=catalogos") || !strings.Contains(log, "viaje_id="+viajeID) {
				t.Errorf("log sin nivel/status/componente esperados (%s %s): %s", c.nivel, c.status, log)
			}
			if c.nivel == "level=ERROR" && !strings.Contains(log, "catalogos rechazó la lectura de clientes del detalle") {
				t.Errorf("falta el mensaje estable de rechazo: %s", log)
			}
			for _, prohibido := range []string{"catalogos.interno", id.String(), "token-secreto", "Cliente Secreto"} {
				if strings.Contains(log, prohibido) {
					t.Errorf("el log filtra %q: %s", prohibido, log)
				}
			}
		})
	}
}

// transicionarViaje, fijarEta y completarFechaHora no lo llenan ni leen catalogos.
func TestViajeInternoOtrasOperacionesNoLlenanCliente(t *testing.T) {
	id := uuid.New()
	claims := &auth.Claims{SesionID: "s", Subject: "u", Rol: "jefe_operativo", Audiencia: auth.AudienciaInterno}
	casos := map[string]struct {
		h    func(*Handlers) http.HandlerFunc
		body any
	}{
		"transicionarViaje":  {func(h *Handlers) http.HandlerFunc { return h.TransicionarViaje }, bffclient.TransicionEntrada{AEstado: "EN_DESTINO"}},
		"fijarEta":           {func(h *Handlers) http.HandlerFunc { return h.FijarEta }, bffclient.EtaEntrada{}},
		"completarFechaHora": {func(h *Handlers) http.HandlerFunc { return h.CompletarFechaHora }, bffclient.FechaHoraEntrada{}},
	}
	for nombre, c := range casos {
		t.Run(nombre, func(t *testing.T) {
			// Un doble por subprueba: sin estado compartido entre operaciones.
			cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Centro"}}}
			h := NewHandlers(Deps{Operacion: detalleConCliente(&id), Catalogos: cat})
			rec := hacerPeticionPostConPathID(t, c.h(h), viajeID, c.body, claims)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body)
			}
			var d struct {
				Viaje map[string]json.RawMessage `json:"viaje"`
			}
			decodificarCuerpo(t, rec, &d)
			if _, hay := d.Viaje["cliente"]; hay || len(cat.loteRecibido) != 0 {
				t.Errorf("cliente presente (%v) o catalogos consultado (%v)", hay, cat.loteRecibido)
			}
		})
	}
}

// La audiencia Cliente no ve el campo: seguirViaje no lo trae y no resuelve nombres.
func TestSeguirViajeNoTraeCliente(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Centro"}}}
	h := NewHandlers(Deps{Operacion: detalleConCliente(&id), Catalogos: cat, Procesamiento: &fakeProcesamiento{}, Reloj: relojFijo})
	rec, _ := seguir(t, h)
	var m map[string]json.RawMessage
	decodificarCuerpo(t, rec, &m)
	if _, hay := m["cliente"]; hay || len(cat.loteRecibido) != 0 {
		t.Errorf("seguirViaje filtró cliente (%v) o leyó el lote (%v): %s", hay, cat.loteRecibido, rec.Body)
	}
}
