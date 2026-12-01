package router

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAllowedOriginsComeFromTheEnvironment(t *testing.T) {
	t.Setenv("PUBLIC_ORIGIN", "https://www.ejemplo.com")
	t.Setenv("AFTER_LOGIN_PATH", "http://localhost:5173/")
	t.Setenv("CORS_ORIGINS", " https://otro.ejemplo.com/ruta , no-es-una-url,")

	got := allowedOrigins()
	want := []string{
		"http://localhost:8080",
		"https://www.ejemplo.com",
		"http://localhost:5173",
		"https://otro.ejemplo.com",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("orígenes permitidos = %v, se esperaba %v", got, want)
	}
}

func TestRelativeAfterLoginPathAddsNoOrigin(t *testing.T) {
	t.Setenv("PUBLIC_ORIGIN", "https://www.ejemplo.com")
	t.Setenv("AFTER_LOGIN_PATH", "/")
	t.Setenv("CORS_ORIGINS", "")

	if got := allowedOrigins(); !slices.Equal(got, []string{"http://localhost:8080", "https://www.ejemplo.com"}) {
		t.Fatalf("orígenes permitidos = %v", got)
	}
}

// El front-end llama a la API a través de un proxy que cambia la cabecera
// Host: un POST del navegador llega con un Origin distinto al Host.
func TestPostThroughTheFrontEndProxyIsNotRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("PUBLIC_ORIGIN", "https://www.ejemplo.com")
	t.Setenv("AFTER_LOGIN_PATH", "/")
	t.Setenv("CORS_ORIGINS", "")

	routes := &Routes{Routes: gin.New()}
	routes.SetupCors()
	routes.Routes.POST("/api/v1/mail/sync", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	post := func(origin string) int {
		request := httptest.NewRequest(http.MethodPost, "http://api.interna:8080/api/v1/mail/sync", nil)
		request.Header.Set("Origin", origin)
		response := httptest.NewRecorder()
		routes.Routes.ServeHTTP(response, request)
		return response.Code
	}

	if code := post("https://www.ejemplo.com"); code != http.StatusNoContent {
		t.Errorf("POST desde el front-end: HTTP %d, se esperaba 204", code)
	}
	if code := post("https://sitio-ajeno.com"); code != http.StatusForbidden {
		t.Errorf("POST desde otro sitio: HTTP %d, se esperaba 403", code)
	}
}
