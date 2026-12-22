package agregacion

import (
	"encoding/json"
	"net/http"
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

// Un cliente sin nombre sale solo con id: el panel muestra `nombre ?? id`.
func TestViajeInternoClienteSinNombreSaleConId(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id}}}
	_, raw := clienteDelDetalle(t, detalleConCliente(&id), cat)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m["id"] == nil {
		t.Fatalf("cliente = %s (%v)", raw, err)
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

// Sin catalogos cableado (cmd/api standalone) el detalle sale sin `cliente`.
func TestViajeInternoSinPuertoCatalogosOmiteCliente(t *testing.T) {
	id := uuid.New()
	rec := peticionRol(t, NewHandlers(Deps{Operacion: detalleConCliente(&id)}).ObtenerViajeInterno, http.MethodGet, "/", viajeID, "", "jefe_operativo")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
}

// transicionarViaje, fijarEta y completarFechaHora no lo llenan ni leen catalogos.
func TestViajeInternoOtrasOperacionesNoLlenanCliente(t *testing.T) {
	id := uuid.New()
	cat := &fakeCatalogos{clientes: map[catclient.Id]*catclient.Cliente{id: {Id: id, Nombre: "Cliente Centro"}}}
	h := NewHandlers(Deps{Operacion: detalleConCliente(&id), Catalogos: cat})
	claims := &auth.Claims{SesionID: "s", Subject: "u", Rol: "jefe_operativo", Audiencia: auth.AudienciaInterno}
	casos := map[string]struct {
		h    http.HandlerFunc
		body any
	}{
		"transicionarViaje":  {h.TransicionarViaje, bffclient.TransicionEntrada{AEstado: "EN_DESTINO"}},
		"fijarEta":           {h.FijarEta, bffclient.EtaEntrada{}},
		"completarFechaHora": {h.CompletarFechaHora, bffclient.FechaHoraEntrada{}},
	}
	for nombre, c := range casos {
		t.Run(nombre, func(t *testing.T) {
			rec := hacerPeticionPostConPathID(t, c.h, viajeID, c.body, claims)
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
