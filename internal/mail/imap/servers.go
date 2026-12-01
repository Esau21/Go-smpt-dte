package mail_imap

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// server es el servidor IMAP de una cuenta y el nombre con el que se muestra.
type server struct {
	Addr    string // host:puerto
	Service string // "Yahoo Mail", "iCloud Mail", ... o "" si no se conoce
}

func (s server) host() string {
	host, _, _ := net.SplitHostPort(s.Addr)
	return host
}

var (
	// Estas cuentas tienen su propio botón: Google y Microsoft ya no aceptan
	// contraseñas por IMAP (o piden pasos extra), y con OAuth funcionan mejor.
	errUseGoogle    = errors.New("use_google")
	errUseMicrosoft = errors.New("use_microsoft")
	errBadServer    = errors.New("invalid_server")
)

var (
	yahoo  = server{"imap.mail.yahoo.com:993", "Yahoo Mail"}
	aol    = server{"imap.aol.com:993", "AOL Mail"}
	icloud = server{"imap.mail.me.com:993", "iCloud Mail"}
	zoho   = server{"imap.zoho.com:993", "Zoho Mail"}
)

// known son los dominios de correo gratuito más comunes.
var known = map[string]server{
	"ymail.com":      yahoo,
	"rocketmail.com": yahoo,
	"aol.com":        aol,
	"aim.com":        aol,
	"icloud.com":     icloud,
	"me.com":         icloud,
	"mac.com":        icloud,
	"zoho.com":       zoho,
	"zohomail.com":   zoho,
	"gmx.com":        {"imap.gmx.com:993", "GMX"},
	"gmx.net":        {"imap.gmx.net:993", "GMX"},
	"gmx.es":         {"imap.gmx.com:993", "GMX"},
	"mail.com":       {"imap.mail.com:993", "Mail.com"},
	"yandex.com":     {"imap.yandex.com:993", "Yandex Mail"},
	"yandex.ru":      {"imap.yandex.com:993", "Yandex Mail"},
	"fastmail.com":   {"imap.fastmail.com:993", "Fastmail"},
}

// byMX reconoce, por sus servidores de correo entrante (MX), los dominios
// propios que viven en un proveedor conocido.
var byMX = []struct {
	suffix string
	server server
	err    error
}{
	{"google.com.", server{}, errUseGoogle},
	{"googlemail.com.", server{}, errUseGoogle},
	{"outlook.com.", server{}, errUseMicrosoft},
	{"hotmail.com.", server{}, errUseMicrosoft},
	{"yahoodns.net.", yahoo, nil},
	{"icloud.com.", icloud, nil},
	{"zoho.com.", zoho, nil},
	{"zoho.eu.", server{"imap.zoho.eu:993", "Zoho Mail"}, nil},
	{"messagingengine.com.", server{"imap.fastmail.com:993", "Fastmail"}, nil},
	{"secureserver.net.", server{"imap.secureserver.net:993", "GoDaddy"}, nil},
	{"hostinger.com.", server{"imap.hostinger.com:993", "Hostinger"}, nil},
}

// lookupMX se puede reemplazar en las pruebas.
var lookupMX = func(ctx context.Context, domain string) ([]*net.MX, error) {
	return net.DefaultResolver.LookupMX(ctx, domain)
}

var hostname = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// customServer valida el servidor que el usuario escribió a mano:
// "imap.midominio.com" o "imap.midominio.com:993". Solo se aceptan los
// puertos de IMAP: 993 (TLS) y 143 (STARTTLS).
func customServer(value string) (server, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	host, port := value, "993"
	if h, p, err := net.SplitHostPort(value); err == nil {
		host, port = h, p
	}
	if n, err := strconv.Atoi(port); err != nil || (n != 993 && n != 143) {
		return server{}, errBadServer
	}
	if len(host) > 253 || !hostname.MatchString(host) {
		return server{}, errBadServer
	}
	return server{Addr: net.JoinHostPort(host, port)}, nil
}

// resolve decide a qué servidor IMAP conectarse para una dirección de correo.
// Si el usuario indicó uno, se usa ese; si no, se deduce del dominio.
func resolve(ctx context.Context, email, custom string) (server, error) {
	domain := strings.ToLower(email[strings.LastIndexByte(email, '@')+1:])

	switch {
	case domain == "gmail.com" || domain == "googlemail.com":
		return server{}, errUseGoogle
	case domain == "msn.com" || domain == "passport.com" ||
		strings.HasPrefix(domain, "hotmail.") ||
		strings.HasPrefix(domain, "outlook.") ||
		strings.HasPrefix(domain, "live."):
		return server{}, errUseMicrosoft
	}

	if strings.TrimSpace(custom) != "" {
		return customServer(custom)
	}
	if s, ok := known[domain]; ok {
		return s, nil
	}
	if strings.HasPrefix(domain, "yahoo.") {
		return yahoo, nil
	}

	// Dominio propio: se mira dónde recibe el correo.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if records, err := lookupMX(ctx, domain); err == nil {
		for _, mx := range records {
			host := strings.ToLower(mx.Host)
			if !strings.HasSuffix(host, ".") {
				host += "."
			}
			for _, rule := range byMX {
				if strings.HasSuffix(host, "."+rule.suffix) || host == rule.suffix {
					return rule.server, rule.err
				}
			}
		}
	}
	return customServer("imap." + domain)
}
