package agregacion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	bffclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/bff"
	catclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/catalogos"
	opclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/operacion"
	procclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/procesamiento"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// umbralFake es el doble del umbral de frescura de catalogos: cuenta lecturas y
// guarda el Bearer y el cuerpo recibidos.
type umbralFake struct {
	umbral     *catclient.UmbralFrescura
	umbralErr  error
	lecturas   int
	escrituras int
	bearerUmb  string
	entrada    catclient.UmbralFrescuraEntrada
}

func (f *umbralFake) ObtenerUmbralFrescura(_ context.Context, bearer string) (*catclient.UmbralFrescura, error) {
	f.lecturas++
	f.bearerUmb = bearer
	return f.umbral, f.umbralErr
}

func (f *umbralFake) FijarUmbralFrescura(_ context.Context, bearer string, body catclient.UmbralFrescuraEntrada) (*catclient.UmbralFrescura, error) {
	f.escrituras++
	f.bearerUmb, f.entrada = bearer, body
	if f.umbralErr != nil {
		return nil, f.umbralErr
	}
	return &catclient.UmbralFrescura{UmbralSegundos: body.UmbralSegundos}, nil
}

// alertaFake es el doble del tiempo de alerta de pérdida de señal (DEC-166 #5).
type alertaFake struct {
	alerta      *catclient.UmbralAlertaSinSenal
	alertaErr   error
	lecturasA   int
	escriturasA int
	bearerA     string
	entradaA    catclient.UmbralAlertaSinSenalEntrada
}

func (f *alertaFake) ObtenerUmbralAlertaSinSenal(_ context.Context, bearer string) (*catclient.UmbralAlertaSinSenal, error) {
	f.lecturasA++
	f.bearerA = bearer
	return f.alerta, f.alertaErr
}

func (f *alertaFake) FijarUmbralAlertaSinSenal(_ context.Context, bearer string, body catclient.UmbralAlertaSinSenalEntrada) (*catclient.UmbralAlertaSinSenal, error) {
	f.escriturasA++
	f.bearerA, f.entradaA = bearer, body
	if f.alertaErr != nil {
		return nil, f.alertaErr
	}
	return &catclient.UmbralAlertaSinSenal{UmbralSegundos: body.UmbralSegundos}, nil
}

var ahoraFijo = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func relojFijo() time.Time { return ahoraFijo }

// posicionesAt arma una respuesta de procesamiento con una posición por cada
// antigüedad dada, en ese orden. La primera lleva rumbo y velocidad en 0.
func posicionesAt(edades ...time.Duration) *procclient.PosicionesViaje {
	cero := 0.0
	out := &procclient.PosicionesViaje{ViajeId: uuid.New()}
	for i, e := range edades {
		p := procclient.PosicionUnidad{
			UnidadId: uuid.New(), Fuente: "motive", Objeto: "unidad",
			Lat: 19.4 + float64(i), Lon: -99.1, LocatedAt: ahoraFijo.Add(-e), ReceivedAt: ahoraFijo,
		}
		if i == 0 {
			p.Rumbo, p.Velocidad = &cero, &cero
		}
		out.Posiciones = append(out.Posiciones, p)
	}
	return out
}

func seguir(t *testing.T, h *Handlers) (*httptest.ResponseRecorder, bffclient.ViajeSeguimiento) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer tok-cliente")
	req.SetPathValue("id", viajeID)
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{SesionID: "s", Subject: "u", Rol: "cliente", Audiencia: auth.AudienciaCliente}))
	rec := httptest.NewRecorder()
	h.SeguirViaje(rec, req)
	var out bffclient.ViajeSeguimiento
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("respuesta inválida: %v", err)
		}
	}
	return rec, out
}

func hSeguimiento(estado opclient.EstadoViaje, pr ProcesamientoPort, cat CatalogosPort) *Handlers {
	return NewHandlers(Deps{Operacion: viajeEn(estado), Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
}

// TestUmbralFrescuraRutas: lectura interna para todo rol interno, 403 al
// cliente; escritura solo administrador y coordinador.
func TestUmbralFrescuraRutas(t *testing.T) {
	nuevo := func() (*Handlers, *fakeCatalogos) {
		c := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
		return NewHandlers(Deps{Catalogos: c, Reloj: relojFijo}), c
	}
	lecturas := map[string]int{"monitorista": 200, "jefe_operativo": 200, "ejecutivo": 200, "administrador": 200, "reaccion": 200, "cliente": 403}
	for rol, want := range lecturas {
		t.Run("GET "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.ObtenerUmbralFrescura, http.MethodGet, "/", "", "", rol)
			if rec.Code != want || (want == 403 && c.lecturas != 0) {
				t.Fatalf("status %d, se esperaba %d", rec.Code, want)
			}
		})
	}
	escrituras := map[string]int{"administrador": 200, "coordinador": 200, "supervisor": 403, "monitorista": 403, "jefe_operativo": 403, "reaccion": 403, "cliente": 403}
	for rol, want := range escrituras {
		t.Run("PUT "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":120}`, rol)
			if rec.Code != want {
				t.Fatalf("status %d, se esperaba %d: %s", rec.Code, want, rec.Body)
			}
			if (want == 200) != (c.escrituras == 1) || (want == 200 && c.entrada.UmbralSegundos != 120) {
				t.Fatalf("escrituras %d, entrada %+v", c.escrituras, c.entrada)
			}
		})
	}
}

// TestFijarUmbralPropagaElRechazoDeCatalogos: la validación del valor es de
// catalogos; su 400 llega tal cual al llamador.
func TestFijarUmbralPropagaElRechazoDeCatalogos(t *testing.T) {
	c := &fakeCatalogos{umbralFake: umbralFake{umbralErr: platformerrors.NewValidacion("umbral_segundos debe ser >= 1")}}
	h := NewHandlers(Deps{Catalogos: c, Reloj: relojFijo})
	rec := peticionRol(t, h.FijarUmbralFrescura, http.MethodPut, "/", "", `{"umbral_segundos":0}`, "administrador")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, se esperaba 400: %s", rec.Code, rec.Body)
	}
}

// TestUmbralAlertaSinSenalRutas: lectura interna para todo rol interno, 403 al
// cliente; escritura solo administrador y coordinador, sin llamar a catalogos
// cuando el rol no alcanza, con Bearer y cuerpo reenviados.
func TestUmbralAlertaSinSenalRutas(t *testing.T) {
	nuevo := func() (*Handlers, *fakeCatalogos) {
		c := &fakeCatalogos{alertaFake: alertaFake{alerta: &catclient.UmbralAlertaSinSenal{UmbralSegundos: 60}}}
		return NewHandlers(Deps{Catalogos: c, Reloj: relojFijo}), c
	}
	lecturas := map[string]int{"monitorista": 200, "supervisor": 200, "coordinador": 200, "jefe_operativo": 200, "ejecutivo": 200, "administrador": 200, "reaccion": 200, "cliente": 403}
	for rol, want := range lecturas {
		t.Run("GET "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.ObtenerUmbralAlertaSinSenal, http.MethodGet, "/", "", "", rol)
			if rec.Code != want || (want == 403) != (c.lecturasA == 0) {
				t.Fatalf("status %d (se esperaba %d), lecturas %d", rec.Code, want, c.lecturasA)
			}
		})
	}
	escrituras := map[string]int{"administrador": 200, "coordinador": 200, "supervisor": 403, "ejecutivo": 403, "monitorista": 403, "jefe_operativo": 403, "reaccion": 403, "cliente": 403}
	for rol, want := range escrituras {
		t.Run("PUT "+rol, func(t *testing.T) {
			h, c := nuevo()
			rec := peticionRol(t, h.FijarUmbralAlertaSinSenal, http.MethodPut, "/", "", `{"umbral_segundos":90}`, rol)
			if rec.Code != want {
				t.Fatalf("status %d, se esperaba %d: %s", rec.Code, want, rec.Body)
			}
			if (want == 200) != (c.escriturasA == 1) || (want == 200 && c.entradaA.UmbralSegundos != 90) {
				t.Fatalf("escrituras %d, entrada %+v", c.escriturasA, c.entradaA)
			}
		})
	}
}

// TestFijarUmbralAlertaSinSenalPropagaElRechazoDeCatalogos: el 400 de
// catalogos llega tal cual al llamador.
func TestFijarUmbralAlertaSinSenalPropagaElRechazoDeCatalogos(t *testing.T) {
	c := &fakeCatalogos{alertaFake: alertaFake{alertaErr: platformerrors.NewValidacion("umbral_segundos debe ser >= 1")}}
	h := NewHandlers(Deps{Catalogos: c, Reloj: relojFijo})
	rec := peticionRol(t, h.FijarUmbralAlertaSinSenal, http.MethodPut, "/", "", `{"umbral_segundos":0}`, "administrador")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d, se esperaba 400: %s", rec.Code, rec.Body)
	}
}

// TestClienteNoRecibePosicionDeLaEscolta (DEC-172 #5): con claims de Cliente,
// seguirViaje y transicionarViajeCliente no llaman a procesamiento ni al umbral
// y el JSON crudo no trae posicion, posiciones ni nada derivado de ellas, en
// ningún estado del viaje (en curso incluido).
func TestClienteNoRecibePosicionDeLaEscolta(t *testing.T) {
	estados := []opclient.EstadoViaje{opclient.ENEMBARQUE, opclient.ENTRANSITO, opclient.ENDESTINO, opclient.ENDESCARGA, opclient.ASIGNADO, opclient.CERRADO}
	claims := &auth.Claims{SesionID: "s", Subject: "u", Rol: "cliente", Audiencia: auth.AudienciaCliente}
	prohibidos := []string{`"posicion"`, `"posiciones"`, `"frescura"`, `"movimiento"`, `"rumbo"`, `"velocidad"`, `"lat"`, `"lon"`, `"direccion"`, `"canal"`}
	for _, estado := range estados {
		for _, ruta := range []string{"seguirViaje", "transicionarViajeCliente"} {
			t.Run(string(estado)+"/"+ruta, func(t *testing.T) {
				pr := &fakeProcesamiento{resp: posicionesAt(time.Second)}
				cat := &fakeCatalogos{umbralFake: umbralFake{umbral: &catclient.UmbralFrescura{UmbralSegundos: 300}}}
				op := viajeEn(estado)
				h := NewHandlers(Deps{Operacion: op, Procesamiento: pr, Catalogos: cat, Reloj: relojFijo})
				var rec *httptest.ResponseRecorder
				if ruta == "seguirViaje" {
					rec, _ = seguir(t, h)
				} else {
					rec = hacerPeticionPostConPathID(t, h.TransicionarViajeCliente, viajeID,
						bffclient.TransicionEntrada{AEstado: "CANCELADO_POR_CLIENTE", Causa: ptr("x")}, claims)
				}
				if rec.Code != http.StatusOK {
					t.Fatalf("status %d: %s", rec.Code, rec.Body)
				}
				if pr.llamadas != 0 || pr.llamadasCanal != 0 || cat.lecturas != 0 {
					t.Fatalf("llamó a procesamiento (posiciones %d, canal %d) o al umbral (%d)", pr.llamadas, pr.llamadasCanal, cat.lecturas)
				}
				// `posicion` es obsoleto y nullable; el cliente Go generado lo escribe como
				// `null` sin omitempty. Un `null` no lleva dato: solo se prohíbe con valor.
				cuerpo := strings.ReplaceAll(rec.Body.String(), `"posicion":null`, "")
				for _, p := range prohibidos {
					if strings.Contains(cuerpo, p) {
						t.Errorf("el JSON del cliente contiene %s: %s", p, rec.Body)
					}
				}
			})
		}
	}
}
