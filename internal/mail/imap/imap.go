// Package mail_imap conecta cualquier cuenta de correo que hable IMAP
// (Yahoo, iCloud, AOL, Zoho, GMX, dominios propios...) con el correo y una
// contraseña de aplicación.
//
// Responde igual que los proveedores de Gmail y Outlook: las mismas rutas
// devuelven el mismo formato. La bandeja se abre siempre en modo de solo
// lectura (EXAMINE), así que no se marca ni se modifica ningún correo.
package mail_imap

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/dte"
	mail_gmail "github.com/Esau21/Go-smpt-dte/internal/mail/gmail"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/emersion/go-imap/v2"
	"github.com/gin-gonic/gin"
	"github.com/jellydator/ttlcache/v3"
	"github.com/jhillyerd/enmime/v2"
	"golang.org/x/oauth2"
)

const (
	sessionTTL    = 8 * time.Hour
	sessionCookie = "imap_session"
	yahooCookie   = "yahoo_session"
	contextKey    = "internal/mail/imap.session"

	// maxMessageSize limita cuánto se descarga de un correo completo, y
	// maxDTESize el tamaño de un .json que se intenta leer como DTE.
	maxMessageSize = 40 << 20
	maxDTESize     = 5 << 20

	// Intentos de inicio de sesión por dirección IP, para que la API no
	// sirva para adivinar contraseñas.
	maxAttempts    = 10
	attemptsWindow = 15 * time.Minute
)

type session struct {
	email   string
	service string
	pool    *pool
}

type Client struct {
	sessions *ttlcache.Cache[string, *session]
	attempts *ttlcache.Cache[string, int]
	mu       sync.Mutex // protege la cuenta de intentos
	secure   bool
	// cookieName distingue las sesiones con contraseña de las de Yahoo por
	// OAuth, que comparten todo lo demás.
	cookieName string
}

// Setup prepara el proveedor. No necesita credenciales propias: cada
// usuario entra con las de su cuenta.
func Setup(origin string) *Client {
	return newClient(origin, sessionCookie)
}

func newClient(origin, cookieName string) *Client {
	sessions := ttlcache.New(
		ttlcache.WithTTL[string, *session](sessionTTL),
		ttlcache.WithDisableTouchOnHit[string, *session](),
		ttlcache.WithCapacity[string, *session](10000),
	)
	// Al vencer o cerrarse una sesión se cierran sus conexiones.
	sessions.OnEviction(func(_ context.Context, _ ttlcache.EvictionReason, item *ttlcache.Item[string, *session]) {
		item.Value().pool.close()
	})
	go sessions.Start()

	attempts := ttlcache.New(
		ttlcache.WithTTL[string, int](attemptsWindow),
		ttlcache.WithDisableTouchOnHit[string, int](),
		ttlcache.WithCapacity[string, int](100000),
	)
	go attempts.Start()

	return &Client{
		sessions: sessions,
		attempts: attempts,
		secure:     strings.HasPrefix(origin, "https://"),
		cookieName: cookieName,
	}
}

func (ic *Client) cookie(c *gin.Context, value string, seconds int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(ic.cookieName, value, seconds, "/api", "", ic.secure, true)
}

// Providers lista los proveedores con los que se puede iniciar sesión.
func (*Client) Providers() []string {
	return []string{"imap"}
}

/* ---------- sesión ---------- */

// Login y Callback son del flujo OAuth, que IMAP no usa: aquí se inicia
// sesión con PasswordLogin.
func (*Client) Login(c *gin.Context) {
	validations.Fail(c, 400, "password_login_required")
}

func (*Client) Callback(c *gin.Context) {
	validations.Fail(c, 404, "unknown_provider")
}

// tooManyAttempts cuenta un intento de esta IP y dice si ya pasó del límite.
func (ic *Client) tooManyAttempts(ip string) bool {
	ic.mu.Lock()
	defer ic.mu.Unlock()
	count := 1
	if item := ic.attempts.Get(ip); item != nil {
		count = item.Value() + 1
		// Se conserva el vencimiento de la primera vez.
		ic.attempts.Set(ip, count, time.Until(item.ExpiresAt()))
	} else {
		ic.attempts.Set(ip, count, attemptsWindow)
	}
	return count > maxAttempts
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	// Server es opcional: "imap.midominio.com" o "imap.midominio.com:993".
	Server string `json:"server"`
}

// PasswordLogin inicia sesión con el correo y una contraseña de aplicación.
// Prueba la conexión antes de crear la sesión.
func (ic *Client) PasswordLogin(c *gin.Context) {
	var body loginBody
	if err := c.ShouldBindJSON(&body); err != nil {
		validations.Fail(c, 400, "invalid_request")
		return
	}
	address, err := mail.ParseAddress(strings.TrimSpace(body.Email))
	if err != nil || address.Address != strings.TrimSpace(body.Email) || body.Password == "" ||
		len(body.Password) > 512 {
		validations.Fail(c, 400, "invalid_login")
		return
	}
	email := strings.ToLower(address.Address)

	if ic.tooManyAttempts(c.ClientIP()) {
		validations.Fail(c, 429, "too_many_attempts")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()

	srv, err := resolveServer(ctx, email, body.Server)
	if err != nil {
		validations.Fail(c, 400, err.Error())
		return
	}
	if srv.Service == "" {
		srv.Service = srv.host()
	}
	password := body.Password
	if srv == yahoo {
		// Las contraseñas de aplicación de Yahoo son 16 letras; al copiarlas
		// a veces se cuelan espacios.
		password = strings.Join(strings.Fields(password), "")
	}

	p := newPool(srv, passwordAuth(email, password))
	if err := p.use(ctx, func(*conn) error { return nil }); err != nil {
		p.close()
		var rejected *loginError
		switch {
		case errors.As(err, &rejected):
			// Lo que dijo el servidor ayuda a saber qué falta. Nunca lleva la
			// contraseña.
			log.Printf("imap: %s rechazó el inicio de sesión: %s", srv.host(), rejected.text)
			detail := rejected.text
			if len(detail) > 300 {
				detail = detail[:300]
			}
			c.AbortWithStatusJSON(401, gin.H{"error": "invalid_credentials", "detail": detail})
		case errors.Is(err, errBadLogin):
			validations.Fail(c, 401, "invalid_credentials")
		case errors.Is(err, errBlockedAddress), errors.Is(err, errBadServer):
			validations.Fail(c, 400, "invalid_server")
		default:
			log.Printf("imap: no se pudo conectar con %s: %v", srv.Addr, err)
			validations.Fail(c, 502, "imap_unreachable")
		}
		return
	}

	s := ic.start(c, &session{email: email, service: srv.Service, pool: p})
	c.JSON(200, s.me())
}

// start guarda la sesión nueva (cerrando la anterior, si había) y deja la
// cookie.
func (ic *Client) start(c *gin.Context, s *session) *session {
	if old, _ := c.Cookie(ic.cookieName); old != "" {
		ic.sessions.Delete(old)
	}
	id := rand.Text()
	ic.sessions.Set(id, s, sessionTTL)
	ic.cookie(c, id, int(sessionTTL.Seconds()))
	return s
}

func (s *session) me() gin.H {
	return gin.H{"id": s.email, "email": s.email, "provider": "imap", "service": s.service}
}

func (ic *Client) Logout(c *gin.Context) {
	if id, _ := c.Cookie(ic.cookieName); id != "" {
		ic.sessions.Delete(id)
	}
	ic.cookie(c, "", -1)
	c.Status(http.StatusNoContent)
}

// HasSession dice si esta petición trae una sesión IMAP vigente.
func (ic *Client) HasSession(c *gin.Context) bool {
	id, _ := c.Cookie(ic.cookieName)
	return id != "" && ic.sessions.Get(id) != nil
}

func (ic *Client) WithSession(next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, _ := c.Cookie(ic.cookieName)
		entry := ic.sessions.Get(id)
		if entry == nil {
			validations.Fail(c, 401, "login_required")
			return
		}
		c.Set(contextKey, entry.Value())
		next(c)
		// La contraseña ya no sirve (se revocó o se cambió).
		if c.Writer.Status() == http.StatusUnauthorized {
			ic.sessions.Delete(id)
		}
	}
}

var errNoSession = errors.New("no mail session")

// resolveServer se puede reemplazar en las pruebas.
var resolveServer = resolve

func sessionOf(c *gin.Context) (*session, bool) {
	value, _ := c.Get(contextKey)
	s, ok := value.(*session)
	return s, ok
}

// need devuelve la sesión o responde 401.
func need(c *gin.Context) (*session, bool) {
	s, ok := sessionOf(c)
	if !ok {
		c.Abort()
		validations.Fail(c, http.StatusUnauthorized, "login_required")
	}
	return s, ok
}

/* ---------- errores ---------- */

var errUnreadable = errors.New("unreadable message")

// ErrorStatus traduce un error del proveedor al código HTTP que le corresponde.
func (*Client) ErrorStatus(err error) int {
	var imapErr *imap.Error
	var netErr net.Error
	var tokenErr *oauth2.RetrieveError
	switch {
	case errors.Is(err, errNoSession), errors.Is(err, errBadLogin), errors.As(err, &tokenErr):
		return 401
	case errors.Is(err, errNotFound):
		return 404
	case errors.Is(err, errBadPage):
		return 400
	case errors.Is(err, errTooLarge):
		return 413
	case errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout():
		return 504
	case errors.As(err, &imapErr):
		switch imapErr.Code {
		case imap.ResponseCodeAuthenticationFailed, imap.ResponseCodeExpired:
			return 401
		case imap.ResponseCodeLimit, imap.ResponseCodeInUse:
			return 429
		}
	}
	return 502
}

func (ic *Client) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errUnreadable):
		validations.Fail(c, 422, "unreadable_message")
	case errors.Is(err, errTooLarge):
		validations.Fail(c, 413, "message_too_large")
	default:
		status := ic.ErrorStatus(err)
		validations.Fail(c, status, http.StatusText(status))
	}
}

/* ---------- lectura del buzón ---------- */

// envelope descarga un correo completo y lo interpreta.
func (s *session) envelope(ctx context.Context, id string) (*enmime.Envelope, error) {
	var raw []byte
	err := s.pool.use(ctx, func(cn *conn) error {
		uid, err := cn.uidOf(id)
		if err != nil {
			return err
		}
		m, err := cn.fetchOne(uid, &imap.FetchOptions{RFC822Size: true})
		if err != nil {
			return err
		}
		if m.RFC822Size > maxMessageSize {
			return errTooLarge
		}
		section := &imap.FetchItemBodySection{Peek: true}
		m, err = cn.fetchOne(uid, &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}})
		if err != nil {
			return err
		}
		raw = m.FindBodySection(section)
		return nil
	})
	if err != nil {
		return nil, err
	}
	mail, err := enmime.ReadEnvelope(strings.NewReader(string(raw)))
	if err != nil {
		return nil, errUnreadable
	}
	return mail, nil
}

/* ---------- rutas del correo ---------- */

func (*Client) Me(c *gin.Context) {
	if s, ok := need(c); ok {
		c.JSON(200, s.me())
	}
}

func (ic *Client) ListMessages(c *gin.Context) {
	s, ok := need(c)
	if !ok {
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if err != nil || limit < 1 || limit > 25 {
		validations.Fail(c, 400, "limit_must_be_1_to_25")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()

	q := parseQuery(c.Query("q"), time.Now())
	items := []gin.H{}
	var next string
	err = s.pool.use(ctx, func(cn *conn) error {
		uids, token, err := cn.page(q, c.Query("pageToken"), limit)
		if err != nil || len(uids) == 0 {
			next = token
			return err
		}
		messages, err := cn.c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{
			UID: true, Envelope: true, Flags: true, InternalDate: true,
		}).Collect()
		if err != nil {
			return err
		}
		byUID := map[imap.UID]gin.H{}
		for _, m := range messages {
			item := gin.H{
				"id":       messageID(cn.validity, m.UID),
				"threadId": messageID(cn.validity, m.UID),
				"date":     m.InternalDate.Format(time.RFC3339),
				"snippet":  "",
				"unread":   !hasFlag(m.Flags, imap.FlagSeen),
			}
			if m.Envelope != nil {
				item["from"] = formatAddress(m.Envelope.From)
				item["subject"] = m.Envelope.Subject
				if m.InternalDate.IsZero() {
					item["date"] = m.Envelope.Date.Format(time.RFC3339)
				}
			}
			byUID[m.UID] = item
		}
		// Del más nuevo al más viejo, como los entrega page.
		for _, uid := range uids {
			if item, ok := byUID[uid]; ok {
				items = append(items, item)
			}
		}
		next = token
		return nil
	})
	if err != nil {
		ic.fail(c, err)
		return
	}
	c.JSON(200, gin.H{"messages": items, "nextPageToken": next})
}

func hasFlag(flags []imap.Flag, flag imap.Flag) bool {
	for _, f := range flags {
		if strings.EqualFold(string(f), string(flag)) {
			return true
		}
	}
	return false
}

func (ic *Client) GetMessage(c *gin.Context) {
	s, ok := need(c)
	if !ok {
		return
	}
	mail, err := s.envelope(c.Request.Context(), c.Param("id"))
	if err != nil {
		ic.fail(c, err)
		return
	}
	c.JSON(200, mail_gmail.EnvelopeJSON(c.Param("id"), c.Param("id"), mail))
}

func (ic *Client) GetDTE(c *gin.Context) {
	s, ok := need(c)
	if !ok {
		return
	}
	mail, err := s.envelope(c.Request.Context(), c.Param("id"))
	if err != nil {
		ic.fail(c, err)
		return
	}
	content, found := mail_gmail.FindDTE(mail)
	if !found {
		validations.Fail(c, 404, "dte_not_found")
		return
	}
	doc, err := dte.Parse(content)
	if err != nil {
		validations.Fail(c, 422, "invalid_dte")
		return
	}
	c.JSON(200, doc)
}

func (ic *Client) GetAttachment(c *gin.Context) {
	s, ok := need(c)
	if !ok {
		return
	}
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil || index < 0 {
		validations.Fail(c, 400, "invalid_attachment")
		return
	}
	mail, err := s.envelope(c.Request.Context(), c.Param("id"))
	if err != nil {
		ic.fail(c, err)
		return
	}
	mail_gmail.ServeAttachment(c, mail, index)
}

/* ---------- lo que usa el módulo de facturas ---------- */

func (*Client) Account(c *gin.Context) (mailbox.Account, bool) {
	s, ok := sessionOf(c)
	if !ok {
		return mailbox.Account{}, false
	}
	return mailbox.Account{Provider: "imap", ID: s.email, Email: s.email}, true
}

var dteQuery = query{files: []string{"json"}}

// ListDTEMessages devuelve una página de correos con un .json adjunto.
func (*Client) ListDTEMessages(c *gin.Context, pageToken string, limit int) ([]string, string, error) {
	s, ok := sessionOf(c)
	if !ok {
		return nil, "", errNoSession
	}
	var ids []string
	var next string
	err := s.pool.use(c.Request.Context(), func(cn *conn) error {
		uids, token, err := cn.page(dteQuery, pageToken, limit)
		if err != nil {
			return err
		}
		ids = make([]string, len(uids))
		for i, uid := range uids {
			ids[i] = messageID(cn.validity, uid)
		}
		next = token
		return nil
	})
	return ids, next, err
}

// FetchDTE devuelve el .json adjunto de un correo, o nil si no trae ninguno.
// Igual que con Gmail, no baja el correo entero: mira su estructura y
// descarga solo el .json.
func (*Client) FetchDTE(c *gin.Context, id string) (*mailbox.Message, error) {
	s, ok := sessionOf(c)
	if !ok {
		return nil, errNoSession
	}
	var message *mailbox.Message
	err := s.pool.use(c.Request.Context(), func(cn *conn) error {
		uid, err := cn.uidOf(id)
		if err != nil {
			return err
		}
		m, err := cn.fetchOne(uid, &imap.FetchOptions{
			Envelope:      true,
			BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
		})
		if err != nil {
			return err
		}
		var target *attachment
		for _, a := range attachments(m.BodyStructure) {
			if a.is("json") && a.size <= maxDTESize*2 { // base64 ocupa más
				target = &a
				break
			}
		}
		if target == nil {
			return nil
		}

		section := &imap.FetchItemBodySection{Part: target.part, Peek: true}
		body, err := cn.fetchOne(uid, &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}})
		if err != nil {
			return err
		}
		content, err := decode(body.FindBodySection(section), target.encoding)
		if err != nil || len(content) == 0 || len(content) > maxDTESize {
			return nil
		}
		message = &mailbox.Message{ID: id, DTE: content}
		if m.Envelope != nil {
			message.From = formatAddress(m.Envelope.From)
			message.Subject = m.Envelope.Subject
		}
		return nil
	})
	return message, err
}

// FetchAttachment descarga un adjunto con los datos del correo del que salió.
func (*Client) FetchAttachment(c *gin.Context, id string, index int) (*mailbox.Attachment, error) {
	s, ok := sessionOf(c)
	if !ok {
		return nil, errNoSession
	}
	mail, err := s.envelope(c.Request.Context(), id)
	if errors.Is(err, errUnreadable) || errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	parts := mail_gmail.Files(mail)
	if index < 0 || index >= len(parts) {
		return nil, nil
	}
	return &mailbox.Attachment{
		MessageID: id,
		Filename:  parts[index].FileName,
		Content:   parts[index].Content,
		From:      mail.GetHeader("From"),
		Subject:   mail.GetHeader("Subject"),
	}, nil
}
