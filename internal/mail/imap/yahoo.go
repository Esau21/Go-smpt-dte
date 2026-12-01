package mail_imap

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/gin-gonic/gin"
	"github.com/jellydator/ttlcache/v3"
	"golang.org/x/oauth2"
)

// YahooCallbackPath es a donde Yahoo devuelve al usuario tras el login. La
// dirección completa (con https) se registra en developer.yahoo.com.
const YahooCallbackPath = "/api/auth/yahoo/callback"

const (
	yahooFlowCookie = "yahoo_flow"
	yahooFlowTTL    = 10 * time.Minute
	yahooUserInfo   = "https://api.login.yahoo.com/openid/v1/userinfo"
)

// YahooClient inicia sesión con Yahoo por OAuth (el usuario escribe su
// clave normal en la página de Yahoo) y después lee el correo por IMAP con
// el token, igual que el proveedor IMAP.
//
// Leer el correo exige el permiso "mail-r", que Yahoo aprueba aparte con el
// formulario de acceso a la Yahoo Mail API.
type YahooClient struct {
	*Client
	oauth      oauth2.Config
	flows      *ttlcache.Cache[string, struct{}]
	afterLogin string
	userInfo   string // reemplazable en las pruebas
	server     server
}

// SetupYahoo necesita YAHOO_CLIENT_ID y YAHOO_CLIENT_SECRET. YAHOO_REDIRECT_URL
// es opcional (por defecto PUBLIC_ORIGIN + /api/auth/yahoo/callback) y debe
// coincidir con la registrada en Yahoo. YAHOO_SCOPES también es opcional.
func SetupYahoo(origin, afterLogin string) (*YahooClient, error) {
	id, err := validations.RequiredEnv("YAHOO_CLIENT_ID")
	if err != nil {
		return nil, err
	}
	secret, err := validations.RequiredEnv("YAHOO_CLIENT_SECRET")
	if err != nil {
		return nil, err
	}
	redirect := strings.TrimSpace(os.Getenv("YAHOO_REDIRECT_URL"))
	if redirect == "" {
		redirect = origin + YahooCallbackPath
	}
	scopes := strings.Fields(os.Getenv("YAHOO_SCOPES"))
	if len(scopes) == 0 {
		scopes = []string{"openid", "email", "mail-r"}
	}

	flows := ttlcache.New(
		ttlcache.WithTTL[string, struct{}](yahooFlowTTL),
		ttlcache.WithCapacity[string, struct{}](10000),
	)
	go flows.Start()

	return &YahooClient{
		Client: newClient(origin, yahooCookie),
		oauth: oauth2.Config{
			ClientID:     id,
			ClientSecret: secret,
			Endpoint: oauth2.Endpoint{
				AuthURL:   "https://api.login.yahoo.com/oauth2/request_auth",
				TokenURL:  "https://api.login.yahoo.com/oauth2/get_token",
				AuthStyle: oauth2.AuthStyleInHeader,
			},
			RedirectURL: redirect,
			Scopes:      scopes,
		},
		flows:      flows,
		afterLogin: afterLogin,
		userInfo:   yahooUserInfo,
		server:     yahoo,
	}, nil
}

func (*YahooClient) Providers() []string {
	return []string{"yahoo"}
}

// PasswordLogin no aplica: con Yahoo por OAuth la clave se escribe en Yahoo.
func (*YahooClient) PasswordLogin(c *gin.Context) {
	validations.Fail(c, 404, "unknown_provider")
}

func (yc *YahooClient) flowCookie(c *gin.Context, value string, seconds int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(yahooFlowCookie, value, seconds, "/api", "", yc.secure, true)
}

func (yc *YahooClient) Login(c *gin.Context) {
	state := rand.Text()
	yc.flows.Set(state, struct{}{}, yahooFlowTTL)
	yc.flowCookie(c, state, int(yahooFlowTTL.Seconds()))
	c.Redirect(http.StatusFound, yc.oauth.AuthCodeURL(state))
}

func (yc *YahooClient) Callback(c *gin.Context) {
	state, err := c.Cookie(yahooFlowCookie)
	if err != nil || state == "" ||
		subtle.ConstantTimeCompare([]byte(state), []byte(c.Query("state"))) != 1 {
		validations.Fail(c, 400, "invalid_oauth_state")
		return
	}
	_, ok := yc.flows.GetAndDelete(state)
	yc.flowCookie(c, "", -1)
	if !ok {
		validations.Fail(c, 400, "expired_or_used_login")
		return
	}
	if reason := c.Query("error"); reason != "" || c.Query("code") == "" {
		// Por ejemplo, si Yahoo todavía no aprobó el permiso mail-r.
		log.Printf("yahoo: autorización no completada: %s %s", reason, c.Query("error_description"))
		validations.Fail(c, 403, "authorization_not_completed")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	token, err := yc.oauth.Exchange(ctx, c.Query("code"))
	if err != nil {
		log.Printf("yahoo: no se pudo canjear el código: %v", err)
		validations.Fail(c, 401, "code_exchange_failed")
		return
	}

	// El token se renueva solo mientras dure la sesión.
	tokens := yc.oauth.TokenSource(context.Background(), token)
	email, err := yc.email(ctx, tokens)
	if err != nil {
		log.Printf("yahoo: no se pudo leer la cuenta: %v", err)
		validations.Fail(c, 401, "invalid_yahoo_identity")
		return
	}

	p := newPool(yc.server, xoauth2Auth(email, tokens))
	if err := p.use(ctx, func(*conn) error { return nil }); err != nil {
		p.close()
		// Lo más probable: la app aún no tiene aprobado el permiso de correo.
		log.Printf("yahoo: el token no sirve para leer el correo: %v", err)
		validations.Fail(c, 403, "yahoo_mail_not_allowed")
		return
	}

	yc.start(c, &session{email: email, service: yc.server.Service, pool: p})
	c.Redirect(http.StatusSeeOther, yc.afterLogin)
}

// email pregunta a Yahoo de quién es el token.
func (yc *YahooClient) email(ctx context.Context, tokens oauth2.TokenSource) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, yc.userInfo, nil)
	if err != nil {
		return "", err
	}
	res, err := oauth2.NewClient(ctx, tokens).Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("userinfo: " + res.Status)
	}
	var info struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		return "", err
	}
	if info.Email == "" {
		return "", errors.New("userinfo sin correo (falta el permiso email)")
	}
	return strings.ToLower(info.Email), nil
}

// xoauth2Auth inicia sesión en IMAP con el token (mecanismo XOAUTH2).
func xoauth2Auth(email string, tokens oauth2.TokenSource) authFunc {
	return func(c *imapclient.Client) error {
		token, err := tokens.Token()
		if err != nil {
			return err
		}
		return c.Authenticate(&xoauth2{user: email, token: token.AccessToken})
	}
}

// xoauth2 implementa el mecanismo SASL XOAUTH2 que usan Yahoo y Google.
type xoauth2 struct{ user, token string }

func (x *xoauth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.user + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

// Next responde vacío al mensaje de error del servidor, que entonces cierra
// la autenticación con NO.
func (x *xoauth2) Next([]byte) ([]byte, error) {
	return []byte{}, nil
}
