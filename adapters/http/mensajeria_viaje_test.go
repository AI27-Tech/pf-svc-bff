package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	msgclient "github.com/AI27-Tech/pf-pkg-contracts/packages/api-client-go/mensajeria"
	"github.com/AI27-Tech/pf-pkg-platform-go/auth"
	platformerrors "github.com/AI27-Tech/pf-pkg-platform-go/errors"
	"github.com/google/uuid"
)

// peticion registra método, ruta y Authorization de lo que recibe mensajeria.
type peticion struct{ metodo, ruta, auth string }

// falsoMensajeria atiende la resolución del viaje (responde resolver) y el resto
// de rutas (responde resto), y registra cada petición.
func falsoMensajeria(t *testing.T, viajeID uuid.UUID, resolver func(w http.ResponseWriter), resto int) (*MensajeriaHTTP, *[]peticion) {
	t.Helper()
	var mu sync.Mutex
	vistas := &[]peticion{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*vistas = append(*vistas, peticion{r.Method, r.URL.Path, r.Header.Get("Authorization")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/viajes/"+viajeID.String()+"/conversacion" {
			resolver(w)
			return
		}
		w.WriteHeader(resto)
		_, _ = w.Write([]byte(`{"id":"` + uuid.NewString() + `","items":[],"hay_mas":false}`))
	}))
	t.Cleanup(srv.Close)
	a, err := NewMensajeriaHTTP(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewMensajeriaHTTP: %v", err)
	}
	return a, vistas
}

func ctxAudiencia(aud auth.Audiencia) context.Context {
	return auth.ContextWithClaims(context.Background(), &auth.Claims{Subject: "u", Audiencia: aud})
}

// operaciones por viaje del portal: cada una recibe el id y devuelve el error.
func operaciones(a *MensajeriaHTTP) map[string]func(ctx context.Context, id uuid.UUID) error {
	return map[string]func(context.Context, uuid.UUID) error{
		"ObtenerConversacion": func(ctx context.Context, id uuid.UUID) error {
			_, err := a.ObtenerConversacion(ctx, "Bearer t", id)
			return err
		},
		"ListarMensajes": func(ctx context.Context, id uuid.UUID) error {
			_, err := a.ListarMensajes(ctx, "Bearer t", id, msgclient.ListarMensajesParams{})
			return err
		},
		"EnviarMensaje": func(ctx context.Context, id uuid.UUID) error {
			_, err := a.EnviarMensaje(ctx, "Bearer t", id, msgclient.EnviarMensajeEntrada{Cuerpo: "hola"})
			return err
		},
	}
}

var nombresOps = []string{"ObtenerConversacion", "ListarMensajes", "EnviarMensaje"}

func resolverOK(convID uuid.UUID) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": convID})
	}
}

// Cliente: el viaje_id se resuelve y la petición siguiente lleva el
// conversacion_id y el Bearer; la resolución también lleva el Bearer.
func TestConversacionDeViajeParaCliente(t *testing.T) {
	viaje, conv := uuid.New(), uuid.New()
	rutas := map[string]string{
		"ObtenerConversacion": "/api/v1/conversaciones/" + conv.String(),
		"ListarMensajes":      "/api/v1/conversaciones/" + conv.String() + "/mensajes",
		"EnviarMensaje":       "/api/v1/conversaciones/" + conv.String() + "/mensajes",
	}
	for nombre := range rutas {
		t.Run(nombre, func(t *testing.T) {
			a, vistas := falsoMensajeria(t, viaje, resolverOK(conv), http.StatusOK)
			_ = operaciones(a)[nombre](ctxAudiencia(auth.AudienciaCliente), viaje)
			if len(*vistas) != 2 {
				t.Fatalf("peticiones = %+v, quiere resolución + operación", *vistas)
			}
			if got := (*vistas)[0]; got.ruta != "/api/v1/viajes/"+viaje.String()+"/conversacion" || got.auth != "Bearer t" {
				t.Errorf("resolución = %+v", got)
			}
			if got := (*vistas)[1]; got.ruta != rutas[nombre] || got.auth != "Bearer t" {
				t.Errorf("operación = %+v, quiere ruta %s con Bearer", got, rutas[nombre])
			}
		})
	}
}

// Interno y sin claims: el id pasa sin cambio y no hay resolución.
func TestConversacionInternaSinResolucion(t *testing.T) {
	id := uuid.New()
	for nombre, ctx := range map[string]context.Context{
		"interno":    ctxAudiencia(auth.AudienciaInterno),
		"sin claims": context.Background(),
	} {
		for _, op := range nombresOps {
			t.Run(nombre+"/"+op, func(t *testing.T) {
				a, vistas := falsoMensajeria(t, id, resolverOK(uuid.New()), http.StatusOK)
				_ = operaciones(a)[op](ctx, id)
				if len(*vistas) != 1 || (*vistas)[0].ruta[:len("/api/v1/conversaciones/"+id.String())] != "/api/v1/conversaciones/"+id.String() {
					t.Fatalf("peticiones = %+v, quiere una sola a /conversaciones/%s", *vistas, id)
				}
			})
		}
	}
}

// Cliente: un 404 de la resolución sale 404 y no se llama a la operación; un
// 503 o un fallo de transporte salen Degradado y tampoco.
func TestResolucionDelViajeFalla(t *testing.T) {
	viaje := uuid.New()
	casos := []struct {
		nombre   string
		resolver func(http.ResponseWriter)
		quiere   platformerrors.Category
	}{
		{"404", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"codigo":"no_encontrado"}`))
		}, platformerrors.CategoryNoEncontrado},
		{"503", func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{}`))
		}, platformerrors.CategoryDegradado},
		{"cierra conexión", func(w http.ResponseWriter) { panic(http.ErrAbortHandler) }, platformerrors.CategoryDegradado},
	}
	for _, c := range casos {
		for _, op := range nombresOps {
			t.Run(c.nombre+"/"+op, func(t *testing.T) {
				a, vistas := falsoMensajeria(t, viaje, c.resolver, http.StatusOK)
				err := operaciones(a)[op](ctxAudiencia(auth.AudienciaCliente), viaje)
				if got := platformerrors.AsCategory(err); got != c.quiere {
					t.Fatalf("categoría = %d (err %v), quiere %d", got, err, c.quiere)
				}
				if len(*vistas) != 1 {
					t.Fatalf("peticiones = %+v, no debe seguir tras fallar la resolución", *vistas)
				}
			})
		}
	}
}

// 502/503/504 de mensajeria (o de lo que haya delante) son Degradado, en una
// operación interna (sin resolución); 500 sigue siendo Roto.
func TestMensajeria5xxDegradado(t *testing.T) {
	casos := map[int]platformerrors.Category{
		http.StatusBadGateway:          platformerrors.CategoryDegradado,
		http.StatusServiceUnavailable:  platformerrors.CategoryDegradado,
		http.StatusGatewayTimeout:      platformerrors.CategoryDegradado,
		http.StatusInternalServerError: platformerrors.CategoryRoto,
	}
	for status, quiere := range casos {
		for _, op := range nombresOps {
			t.Run(http.StatusText(status)+"/"+op, func(t *testing.T) {
				a, _ := falsoMensajeria(t, uuid.New(), nil, status)
				err := operaciones(a)[op](ctxAudiencia(auth.AudienciaInterno), uuid.New())
				if got := platformerrors.AsCategory(err); got != quiere {
					t.Fatalf("categoría = %d (err %v), quiere %d", got, err, quiere)
				}
			})
		}
	}
}
