package mail

import (
	"errors"
	"log"
	"strings"

	mail_gmail "github.com/Esau21/Go-smpt-dte/internal/mail/gmail"
	mail_imap "github.com/Esau21/Go-smpt-dte/internal/mail/imap"
	mail_outlook "github.com/Esau21/Go-smpt-dte/internal/mail/outlook"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/gin-gonic/gin"
)

type IMail interface {
	Login(c *gin.Context)
	Callback(c *gin.Context)
	Logout(c *gin.Context)
	WithSession(next gin.HandlerFunc) gin.HandlerFunc
	Me(c *gin.Context)
	ListMessages(c *gin.Context)
	GetMessage(c *gin.Context)
	GetDTE(c *gin.Context)
	GetAttachment(c *gin.Context)

	// Lo que usa el módulo de facturas para leer los DTE del buzón.
	Account(c *gin.Context) (mailbox.Account, bool)
	ListDTEMessages(c *gin.Context, pageToken string, limit int) (ids []string, next string, err error)
	FetchDTE(c *gin.Context, id string) (*mailbox.Message, error)
	FetchAttachment(c *gin.Context, id string, index int) (*mailbox.Attachment, error)
	ErrorStatus(err error) int

	// Providers lista los proveedores con los que se puede iniciar sesión
	// ("gmail", "outlook", "imap"), en el orden en que se ofrecen.
	Providers() []string

	// SyncSource da acceso al buzón para la sincronización con MongoDB.
	SyncSource(c *gin.Context) (mailbox.Source, error)
}

// PasswordLogin lo implementan los proveedores en los que se entra con
// correo y contraseña (IMAP) en vez de redirigir a otra página.
type PasswordLogin interface {
	PasswordLogin(c *gin.Context)
}

var errNoProvider = errors.New("no mail provider for this request")

func NewMail(origin, afterlogin string) (IMail, error) {
	mail, err := validations.RequiredEnv("MAIL_PROVIDER")

	if err != nil {
		return nil, err
	}

	// MAIL_PROVIDER admite uno o varios, separados por coma:
	// "GMAIL,OUTLOOK,YAHOO,IMAP". YAHOO es Yahoo con un clic (OAuth); IMAP
	// cubre Yahoo con contraseña de aplicación, iCloud, AOL, Zoho y cualquier
	// otro servicio que lo ofrezca.
	all := &multi{providers: map[string]provider{}}
	for _, name := range strings.Split(mail, ",") {
		var (
			p   provider
			err error
		)
		name = strings.ToLower(strings.TrimSpace(name))
		switch name {
		case "gmail":
			p, err = mail_gmail.SetupGmail(origin, afterlogin)
		case "outlook":
			p, err = mail_outlook.Setup(origin, afterlogin)
			if err != nil && len(strings.Split(mail, ",")) > 1 {
				// Sin la aplicación registrada en Azure, Outlook queda fuera
				// pero los demás proveedores siguen funcionando.
				log.Println("Warning: Outlook deshabilitado:", err)
				continue
			}
		case "yahoo":
			p, err = mail_imap.SetupYahoo(origin, afterlogin)
			if err != nil && len(strings.Split(mail, ",")) > 1 {
				log.Println("Warning: Yahoo (OAuth) deshabilitado:", err)
				continue
			}
		case "imap":
			p = mail_imap.Setup(origin)
		case "":
			continue
		default:
			return nil, errors.New("Mail provider not supported: " + name)
		}
		if err != nil {
			return nil, err
		}
		if _, repeated := all.providers[name]; !repeated {
			all.names = append(all.names, name)
			all.providers[name] = p
		}
	}

	switch len(all.names) {
	case 0:
		return nil, errors.New("Mail provider not supported")
	case 1:
		// Con un solo proveedor no hace falta repartir nada.
		return all.providers[all.names[0]], nil
	}
	return all, nil
}
