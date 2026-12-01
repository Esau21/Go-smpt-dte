package mail_imap

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/gin-gonic/gin"
)

const dteJSON = `{"identificacion":{"tipoDte":"01","codigoGeneracion":"A1B2C3D4-0000-4000-8000-000000000002","fecEmi":"2026-11-21"},` +
	`"emisor":{"nit":"06140101001010","nombre":"Proveedor de Prueba"},"resumen":{"totalPagar":11.3},"selloRecibido":"2026SELLO"}`

func wrap(s string) string {
	var out strings.Builder
	for len(s) > 76 {
		out.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	return out.String() + s
}

// Los correos del buzón de prueba, del más viejo al más nuevo.
var testMessages = []string{
	"From: Tienda <ventas@tienda.com>\r\nTo: ana@example.com\r\nSubject: Hola\r\n" +
		"Date: Mon, 23 Nov 2026 10:00:00 -0600\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nSin adjuntos.\r\n",

	"From: Siman <dte@siman.com>\r\nTo: ana@example.com\r\nSubject: =?UTF-8?Q?Su_factura_electr=C3=B3nica?=\r\n" +
		"Date: Tue, 24 Nov 2026 10:00:00 -0600\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"b1\"\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nAdjuntamos su DTE.\r\n" +
		"--b1\r\nContent-Type: application/json; name=\"factura.json\"\r\nContent-Disposition: attachment; filename=\"factura.json\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + wrap(base64.StdEncoding.EncodeToString([]byte(dteJSON))) + "\r\n" +
		"--b1\r\nContent-Type: application/pdf; name=\"factura.pdf\"\r\nContent-Disposition: attachment; filename=\"factura.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 prueba")) + "\r\n" +
		"--b1--\r\n",

	"From: Banco <avisos@banco.com>\r\nTo: ana@example.com\r\nSubject: Estado de cuenta\r\n" +
		"Date: Wed, 25 Nov 2026 10:00:00 -0600\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"b2\"\r\n\r\n" +
		"--b2\r\nContent-Type: text/plain\r\n\r\nSu estado.\r\n" +
		"--b2\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=\"estado.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\nJVBERi0=\r\n--b2--\r\n",
}

type literal struct{ *bytes.Reader }

func (l literal) Size() int64 { return int64(l.Len()) }

// startServer levanta un servidor IMAP con TLS en memoria y devuelve su
// dirección.
func startServer(t *testing.T) string {
	t.Helper()

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)

	rootCAs, allowPrivate = roots, true
	t.Cleanup(func() { rootCAs, allowPrivate = nil, false })

	user := imapmemserver.NewUser("ana@example.com", "clave-de-app")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	for i, m := range testMessages {
		date := time.Date(2026, 11, 23+i, 16, 0, 0, 0, time.UTC)
		if _, err := user.Append("INBOX", literal{bytes.NewReader([]byte(m))}, &imap.AppendOptions{Time: date}); err != nil {
			t.Fatal(err)
		}
	}
	memory := imapmemserver.New()
	memory.AddUser(user)

	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return memory.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}},
		InsecureAuth: true,
		Logger:       nopLogger{},
	})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	})
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return net.JoinHostPort("127.0.0.1", port)
}

type nopLogger struct{}

func (nopLogger) Printf(string, ...any) {}

func TestProvider(t *testing.T) {
	addr := startServer(t)
	resolveServer = func(ctx context.Context, email, custom string) (server, error) {
		if strings.HasSuffix(email, "@gmail.com") {
			return server{}, errUseGoogle
		}
		return server{Addr: addr, Service: "Correo de prueba"}, nil
	}
	t.Cleanup(func() { resolveServer = resolve })

	ic := Setup("http://localhost:5173")
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/login", ic.PasswordLogin)
	r.DELETE("/session", ic.Logout)
	r.GET("/me", ic.WithSession(ic.Me))
	r.GET("/messages", ic.WithSession(ic.ListMessages))
	r.GET("/messages/:id", ic.WithSession(ic.GetMessage))
	r.GET("/messages/:id/attachments/:index", ic.WithSession(ic.GetAttachment))
	r.GET("/dte", ic.WithSession(func(c *gin.Context) {
		ids, next, err := ic.ListDTEMessages(c, "", 50)
		if err != nil || len(ids) != 1 || next != "" {
			c.String(500, "list: %v %v %q", err, ids, next)
			return
		}
		m, err := ic.FetchDTE(c, ids[0])
		if err != nil || m == nil {
			c.String(500, "fetch: %v", err)
			return
		}
		c.String(200, "%s|%s|%s", m.From, m.Subject, m.DTE)
	}))

	var cookie *http.Cookie
	call := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	type page struct {
		Messages []struct {
			ID, From, Subject, Date string
			Unread                  bool
		}
		NextPageToken string
	}
	list := func(query string) page {
		t.Helper()
		w := call("GET", "/messages?"+query, "")
		var p page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
			t.Fatalf("listar %q: %d %s", query, w.Code, w.Body)
		}
		return p
	}

	// Inicio de sesión
	if w := call("POST", "/login", `{"email":"ana@example.com","password":"otra"}`); w.Code != 401 || !strings.Contains(w.Body.String(), "invalid_credentials") {
		t.Errorf("contraseña equivocada: %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/login", `{"email":"ana@gmail.com","password":"x"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "use_google") {
		t.Errorf("cuenta de Gmail: %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/login", `{"email":"no es correo","password":"x"}`); w.Code != 400 {
		t.Errorf("correo inválido: %d %s", w.Code, w.Body)
	}
	w := call("POST", "/login", `{"email":"Ana@Example.com","password":"clave-de-app"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"imap"`) {
		t.Fatalf("inicio de sesión: %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly {
		t.Fatal("falta la cookie de sesión")
	}
	if w := call("GET", "/me", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "ana@example.com") {
		t.Errorf("me: %d %s", w.Code, w.Body)
	}

	// Listado: del más nuevo al más viejo
	all := list("")
	if len(all.Messages) != 3 || all.Messages[0].Subject != "Estado de cuenta" || all.Messages[2].Subject != "Hola" {
		t.Fatalf("listado: %+v", all)
	}
	if all.Messages[1].Subject != "Su factura electrónica" || all.Messages[1].From != "Siman <dte@siman.com>" || !all.Messages[1].Unread {
		t.Errorf("datos del correo: %+v", all.Messages[1])
	}

	// Paginación
	first := list("limit=2")
	if len(first.Messages) != 2 || first.NextPageToken == "" {
		t.Fatalf("primera página: %+v", first)
	}
	second := list("limit=2&pageToken=" + first.NextPageToken)
	if len(second.Messages) != 1 || second.NextPageToken != "" || second.Messages[0].Subject != "Hola" {
		t.Errorf("segunda página: %+v", second)
	}
	if w := call("GET", "/messages?pageToken=basura", ""); w.Code != 400 {
		t.Errorf("página inválida: %d", w.Code)
	}

	// Búsquedas
	checks := map[string][]string{
		"q=filename:json":               {"Su factura electrónica"},
		"q=filename:pdf":                {"Estado de cuenta", "Su factura electrónica"},
		"q=has:attachment":              {"Estado de cuenta", "Su factura electrónica"},
		"q=from:(siman)":                {"Su factura electrónica"},
		"q=subject:(estado)":            {"Estado de cuenta"},
		"q=after:2026/11/25":            {"Estado de cuenta"},
		"q=before:2026/11/24":           {"Hola"},
		"q=filename:json+filename:pdf":  {"Su factura electrónica"},
		"q=filename:json+from:(tienda)": {},
	}
	for query, want := range checks {
		var got []string
		for _, m := range list(query).Messages {
			got = append(got, m.Subject)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: obtuve %q, esperaba %q", query, got, want)
		}
	}

	// Ver un correo y sus adjuntos
	id := all.Messages[1].ID
	w = call("GET", "/messages/"+id, "")
	var detail struct {
		Subject     string
		Attachments []struct{ Filename string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &detail) != nil || len(detail.Attachments) != 2 || detail.Attachments[1].Filename != "factura.pdf" {
		t.Fatalf("detalle: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/messages/"+id+"/attachments/1", ""); w.Code != 200 || w.Body.String() != "%PDF-1.4 prueba" {
		t.Errorf("adjunto: %d %q", w.Code, w.Body)
	}
	if w := call("GET", "/messages/1.999", ""); w.Code != 404 {
		t.Errorf("correo inexistente: %d", w.Code)
	}

	// Lo que usa la sincronización de facturas
	if w := call("GET", "/dte", ""); w.Code != 200 || w.Body.String() != "Siman <dte@siman.com>|Su factura electrónica|"+dteJSON {
		t.Errorf("DTE: %d %s", w.Code, w.Body)
	}

	// Solo lectura: abrir el correo no lo marca como leído.
	if !list("").Messages[1].Unread {
		t.Error("el correo quedó marcado como leído")
	}

	// Cerrar sesión
	if w := call("DELETE", "/session", ""); w.Code != http.StatusNoContent {
		t.Errorf("cerrar sesión: %d", w.Code)
	}
	if w := call("GET", "/me", ""); w.Code != 401 {
		t.Errorf("después de cerrar sesión: %d", w.Code)
	}
}

func TestTooManyAttempts(t *testing.T) {
	ic := Setup("")
	for i := 0; i < maxAttempts; i++ {
		if ic.tooManyAttempts("1.2.3.4") {
			t.Fatalf("intento %d bloqueado antes de tiempo", i+1)
		}
	}
	if !ic.tooManyAttempts("1.2.3.4") {
		t.Error("debería bloquear al pasar del límite")
	}
	if ic.tooManyAttempts("5.6.7.8") {
		t.Error("otra IP no debería estar bloqueada")
	}
}

func TestResolve(t *testing.T) {
	mx := map[string]string{
		"empresa.com.sv": "aspmx.l.google.com.",
		"tienda.com":     "tienda-com.mail.protection.outlook.com.",
		"negocio.com":    "mx-biz.mail.am0.yahoodns.net.",
		"propio.com":     "mail.propio.com.",
	}
	lookupMX = func(_ context.Context, domain string) ([]*net.MX, error) {
		if host, ok := mx[domain]; ok {
			return []*net.MX{{Host: host}}, nil
		}
		return nil, errors.New("sin MX")
	}
	t.Cleanup(func() {
		lookupMX = func(ctx context.Context, domain string) ([]*net.MX, error) {
			return net.DefaultResolver.LookupMX(ctx, domain)
		}
	})

	cases := []struct {
		email, custom, addr string
		err                 error
	}{
		{"ana@yahoo.com", "", "imap.mail.yahoo.com:993", nil},
		{"ana@yahoo.es", "", "imap.mail.yahoo.com:993", nil},
		{"ana@icloud.com", "", "imap.mail.me.com:993", nil},
		{"ana@aol.com", "", "imap.aol.com:993", nil},
		{"ana@gmail.com", "", "", errUseGoogle},
		{"ana@hotmail.com", "", "", errUseMicrosoft},
		{"ana@outlook.es", "", "", errUseMicrosoft},
		{"ana@empresa.com.sv", "", "", errUseGoogle},
		{"ana@tienda.com", "", "", errUseMicrosoft},
		{"ana@negocio.com", "", "imap.mail.yahoo.com:993", nil},
		{"ana@propio.com", "", "imap.propio.com:993", nil},
		{"ana@sinmx.com", "", "imap.sinmx.com:993", nil},
		{"ana@propio.com", "Mail.Propio.com:143", "mail.propio.com:143", nil},
		{"ana@propio.com", "mail.propio.com:22", "", errBadServer},
		{"ana@propio.com", "localhost", "", errBadServer},
		{"ana@propio.com", "a b.com", "", errBadServer},
	}
	for _, c := range cases {
		got, err := resolve(context.Background(), c.email, c.custom)
		if !errors.Is(err, c.err) || (c.err == nil && got.Addr != c.addr) {
			t.Errorf("resolve(%q, %q) = %q, %v; esperaba %q, %v", c.email, c.custom, got.Addr, err, c.addr, c.err)
		}
	}
}

func TestPublicOnly(t *testing.T) {
	blocked := []string{"127.0.0.1:993", "10.0.0.5:993", "192.168.1.1:993", "169.254.169.254:993", "100.64.0.1:993", "[::1]:993", "0.0.0.0:993"}
	for _, addr := range blocked {
		if publicOnly("tcp", addr, nil) == nil {
			t.Errorf("%s debería bloquearse", addr)
		}
	}
	if err := publicOnly("tcp", "74.6.143.25:993", nil); err != nil {
		t.Errorf("una dirección pública no debería bloquearse: %v", err)
	}
}

func TestDecode(t *testing.T) {
	cases := []struct{ in, encoding, want string }{
		{"eyJhIjoxfQ==", "base64", `{"a":1}`},
		{"eyJhIjox\r\nfQ", "base64", `{"a":1}`},
		{`{"a":"=C3=B1"}`, "quoted-printable", `{"a":"ñ"}`},
		{`{"a":1}`, "7bit", `{"a":1}`},
	}
	for _, c := range cases {
		got, err := decode([]byte(c.in), c.encoding)
		if err != nil || string(got) != c.want {
			t.Errorf("decode(%q, %s) = %q, %v", c.in, c.encoding, got, err)
		}
	}
}

func TestParseQuery(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	q := parseQuery(`siman from:(almacenes siman) filename:json has:attachment newer_than:7d before:2026/12/01 "x"`, now)
	if strings.Join(q.criteria.Text, ",") != "siman,x" {
		t.Errorf("texto: %v", q.criteria.Text)
	}
	if len(q.criteria.Header) != 2 || q.criteria.Header[1].Value != "siman" {
		t.Errorf("remitente: %v", q.criteria.Header)
	}
	if strings.Join(q.files, ",") != "json," {
		t.Errorf("adjuntos: %q", q.files)
	}
	if !q.criteria.Since.Equal(now.AddDate(0, 0, -7)) || q.criteria.Before.Format("2006-01-02") != "2026-12-01" {
		t.Errorf("fechas: %v %v", q.criteria.Since, q.criteria.Before)
	}
}
