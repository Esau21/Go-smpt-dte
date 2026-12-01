package mail_imap

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestXOAuth2(t *testing.T) {
	mech, ir, err := (&xoauth2{user: "ana@yahoo.com", token: "tok"}).Start()
	if err != nil || mech != "XOAUTH2" || string(ir) != "user=ana@yahoo.com\x01auth=Bearer tok\x01\x01" {
		t.Errorf("XOAUTH2: %s %q %v", mech, ir, err)
	}
}

func TestYahoo(t *testing.T) {
	t.Setenv("YAHOO_CLIENT_ID", "cliente")
	t.Setenv("YAHOO_CLIENT_SECRET", "secreto")
	t.Setenv("YAHOO_REDIRECT_URL", "")
	t.Setenv("YAHOO_SCOPES", "")

	// Yahoo de mentira: canjea el código y dice de quién es el token.
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if user, pass, _ := r.BasicAuth(); user != "cliente" || pass != "secreto" || r.FormValue("code") != "buen-codigo" {
				http.Error(w, `{"error":"invalid_grant"}`, 400)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"access_token":"tok","token_type":"bearer","expires_in":3600,"refresh_token":"r"}`))
		case "/userinfo":
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "no", 401)
				return
			}
			w.Write([]byte(`{"sub":"1","email":"Ana@Yahoo.com"}`))
		}
	}))
	defer fake.Close()

	yc, err := SetupYahoo("https://bookeep.example", "https://bookeep.example/")
	if err != nil {
		t.Fatal(err)
	}
	if yc.oauth.RedirectURL != "https://bookeep.example"+YahooCallbackPath {
		t.Errorf("redirect: %s", yc.oauth.RedirectURL)
	}
	yc.oauth.Endpoint.TokenURL = fake.URL + "/token"
	yc.userInfo = fake.URL + "/userinfo"
	// El servidor IMAP de prueba no acepta XOAUTH2: así se prueba el caso
	// en que Yahoo aún no aprobó el permiso de correo.
	yc.server = server{Addr: startServer(t), Service: "Yahoo Mail"}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/auth", yc.Login)
	r.GET(YahooCallbackPath, yc.Callback)

	// Login: lleva a Yahoo con el permiso de correo y deja el estado.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/auth", nil))
	target, _ := url.Parse(w.Header().Get("Location"))
	q := target.Query()
	if w.Code != 302 || target.Host != "api.login.yahoo.com" || q.Get("client_id") != "cliente" ||
		q.Get("scope") != "openid email mail-r" || q.Get("state") == "" {
		t.Fatalf("login: %d %s", w.Code, target)
	}
	var flow *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == yahooFlowCookie {
			flow = c
		}
	}
	if flow == nil || flow.Value != q.Get("state") {
		t.Fatal("falta la cookie del estado")
	}

	callback := func(query string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", YahooCallbackPath+"?"+query, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := callback("state=otro&code=buen-codigo", flow); w.Code != 400 {
		t.Errorf("estado distinto: %d", w.Code)
	}
	if w := callback("state="+flow.Value+"&code=buen-codigo", nil); w.Code != 400 {
		t.Errorf("sin cookie: %d", w.Code)
	}
	if w := callback("state="+flow.Value+"&code=buen-codigo", flow); w.Code != 403 ||
		!strings.Contains(w.Body.String(), "yahoo_mail_not_allowed") {
		t.Errorf("sin permiso de correo: %d %s", w.Code, w.Body)
	}
	// El estado es de un solo uso.
	if w := callback("state="+flow.Value+"&code=buen-codigo", flow); w.Code != 400 {
		t.Errorf("estado reutilizado: %d", w.Code)
	}

	// El usuario canceló en Yahoo.
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/auth", nil))
	for _, c := range w.Result().Cookies() {
		if c.Name == yahooFlowCookie {
			flow = c
		}
	}
	if w := callback("state="+flow.Value+"&error=access_denied", flow); w.Code != 403 {
		t.Errorf("cancelado: %d", w.Code)
	}
}
