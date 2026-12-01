package mail_imap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"mime"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/net/html/charset"
)

const (
	dialTimeout = 15 * time.Second
	// opTimeout es lo máximo que puede durar una operación sobre el buzón.
	opTimeout = 60 * time.Second
	// idleTTL: una conexión sin usar más que esto se cierra en vez de
	// reutilizarse (los servidores cortan las conexiones inactivas).
	idleTTL = 4 * time.Minute
	// maxConns por sesión. Los proveedores limitan cuántas conexiones
	// simultáneas acepta una cuenta (Yahoo, unas 5).
	maxConns = 3
)

// loginError es el rechazo del servidor al iniciar sesión, con el texto
// que dio (por ejemplo, que pide una contraseña de aplicación).
type loginError struct{ text string }

func (e *loginError) Error() string { return "invalid_credentials: " + e.text }
func (e *loginError) Unwrap() error { return errBadLogin }

var (
	errBadLogin       = errors.New("invalid_credentials")
	errBlockedAddress = errors.New("imap: dirección de red no permitida")
)

// Solo para las pruebas: permiten conectarse a un servidor local con un
// certificado propio.
var (
	allowPrivate bool
	rootCAs      *x509.CertPool
)

// cgnat es el rango 100.64.0.0/10, que tampoco es una dirección pública.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// publicOnly impide que el servidor se use para alcanzar su propia red: el
// usuario puede escribir cualquier servidor IMAP, así que se rechaza todo lo
// que no sea una dirección pública de Internet.
func publicOnly(_, address string, _ syscall.RawConn) error {
	if allowPrivate {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errBlockedAddress
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || cgnat.Contains(ip) {
		return errBlockedAddress
	}
	return nil
}

// conn es una conexión IMAP ya autenticada y con la bandeja de entrada
// abierta en modo de solo lectura.
type conn struct {
	c        *imapclient.Client
	raw      net.Conn
	validity uint32 // UIDVALIDITY de la bandeja de entrada
	used     time.Time
}

// authFunc inicia sesión en una conexión recién abierta: con contraseña
// (LOGIN) o con un token de OAuth (XOAUTH2).
type authFunc func(c *imapclient.Client) error

func passwordAuth(email, password string) authFunc {
	return func(c *imapclient.Client) error {
		return c.Login(email, password).Wait()
	}
}

func dial(ctx context.Context, srv server, auth authFunc) (*conn, error) {
	host, port, err := net.SplitHostPort(srv.Addr)
	if err != nil {
		return nil, errBadServer
	}
	dialer := &net.Dialer{Timeout: dialTimeout, Control: publicOnly}
	raw, err := dialer.DialContext(ctx, "tcp", srv.Addr)
	if err != nil {
		return nil, err
	}
	raw.SetDeadline(time.Now().Add(opTimeout))
	stop := context.AfterFunc(ctx, func() { raw.SetDeadline(time.Now()) })
	defer stop()

	config := &tls.Config{
		ServerName: host,
		RootCAs:    rootCAs,
		MinVersion: tls.VersionTLS12,
		NextProtos: []string{"imap"},
	}
	options := &imapclient.Options{
		TLSConfig:   config,
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.NewReaderLabel},
	}

	var c *imapclient.Client
	if port == "143" {
		// Puerto clásico: se exige STARTTLS antes de mandar la contraseña.
		if c, err = imapclient.NewStartTLS(raw, options); err != nil {
			return nil, err
		}
	} else {
		secure := tls.Client(raw, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			raw.Close()
			return nil, err
		}
		c = imapclient.New(secure, options)
		if err := c.WaitGreeting(); err != nil {
			c.Close()
			return nil, err
		}
	}

	if err := auth(c); err != nil {
		c.Close()
		var imapErr *imap.Error
		if errors.As(err, &imapErr) {
			text := strings.TrimSpace(imapErr.Text)
			if imapErr.Code != "" {
				text = "[" + string(imapErr.Code) + "] " + text
			}
			return nil, &loginError{text: text}
		}
		return nil, err
	}

	// EXAMINE: el servidor garantiza que nada cambia, ni siquiera la marca
	// de "leído".
	data, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		c.Close()
		return nil, err
	}

	raw.SetDeadline(time.Time{})
	return &conn{c: c, raw: raw, validity: data.UIDValidity, used: time.Now()}, nil
}

// pool guarda unas pocas conexiones abiertas por sesión, para no iniciar
// sesión en el servidor en cada petición.
type pool struct {
	dial  func(ctx context.Context) (*conn, error)
	slots chan struct{}

	mu     sync.Mutex
	idle   []*conn
	closed bool
}

func newPool(srv server, auth authFunc) *pool {
	return &pool{
		dial: func(ctx context.Context) (*conn, error) {
			return dial(ctx, srv, auth)
		},
		slots: make(chan struct{}, maxConns),
	}
}

func (p *pool) take() *conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	for len(p.idle) > 0 {
		cn := p.idle[len(p.idle)-1]
		p.idle = p.idle[:len(p.idle)-1]
		if time.Since(cn.used) < idleTTL {
			return cn
		}
		go cn.c.Close()
	}
	return nil
}

func (p *pool) put(cn *conn) {
	cn.used = time.Now()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		go cn.c.Close()
		return
	}
	p.idle = append(p.idle, cn)
}

// close cierra las conexiones libres; las que están en uso se cierran al
// devolverse.
func (p *pool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for _, cn := range p.idle {
		go cn.c.Close()
	}
	p.idle = nil
}

// use presta una conexión a fn. Si una conexión reutilizada resulta estar
// cortada, se reintenta una vez con una nueva (todas las operaciones son de
// lectura, así que repetirlas no tiene efectos).
func (p *pool) use(ctx context.Context, fn func(*conn) error) error {
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.slots }()

	cn := p.take()
	reused := cn != nil
	for {
		if cn == nil {
			var err error
			if cn, err = p.dial(ctx); err != nil {
				return err
			}
		}
		err := p.run(ctx, cn, fn)
		if err == nil || isServerAnswer(err) {
			p.put(cn)
			return err
		}
		go cn.c.Close()
		if !reused || ctx.Err() != nil {
			return err
		}
		cn, reused = nil, false
	}
}

func (p *pool) run(ctx context.Context, cn *conn, fn func(*conn) error) error {
	deadline := time.Now().Add(opTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	cn.raw.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { cn.raw.SetDeadline(time.Now()) })
	err := fn(cn)
	if !stop() && err == nil {
		err = ctx.Err()
	}
	cn.raw.SetDeadline(time.Time{})
	return err
}

// isServerAnswer dice si el error es una respuesta del servidor (o una
// decisión nuestra) y no un fallo de la conexión: en ese caso la conexión
// sigue sirviendo.
func isServerAnswer(err error) bool {
	var imapErr *imap.Error
	return errors.As(err, &imapErr) ||
		errors.Is(err, errNotFound) ||
		errors.Is(err, errBadPage) ||
		errors.Is(err, errTooLarge)
}
