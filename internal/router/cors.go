package router

import (
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/gin-contrib/cors"
)

// originOf devuelve el origen ("https://dominio" o "http://host:puerto") de
// una dirección absoluta, o "" si no lo es.
func originOf(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

// allowedOrigins lista desde qué páginas el navegador puede llamar a la API:
//
//   - PUBLIC_ORIGIN, el dominio público de la aplicación.
//   - El origen de AFTER_LOGIN_PATH cuando es una dirección completa: es la
//     página a la que se vuelve después del login, o sea, el front-end.
//   - CORS_ORIGINS, una lista opcional separada por comas.
//
// El front-end llega a través de un proxy que no conserva la cabecera Host,
// así que para la API sus peticiones vienen "de otro origen": si el suyo no
// está aquí, todo POST, PATCH y DELETE del navegador se rechaza con 403.
func allowedOrigins() []string {
	origins := []string{"http://localhost:8080"}
	candidates := append(
		[]string{os.Getenv("PUBLIC_ORIGIN"), os.Getenv("AFTER_LOGIN_PATH")},
		strings.Split(os.Getenv("CORS_ORIGINS"), ",")...,
	)
	for _, candidate := range candidates {
		if origin := originOf(candidate); origin != "" && !slices.Contains(origins, origin) {
			origins = append(origins, origin)
		}
	}
	return origins
}

func (r *Routes) SetupCors() {
	config := cors.DefaultConfig()
	config.AllowOrigins = allowedOrigins()
	config.AllowMethods = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"}
	config.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization", "Access-Control-Allow-Origin"}
	config.ExposeHeaders = []string{"Content-Length"}
	config.AllowCredentials = true
	config.MaxAge = 12 * 60 * 60
	r.Routes.Use(cors.New(config))
}
