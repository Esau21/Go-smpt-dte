package mail_imap

import (
	"context"
	"errors"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	mail_gmail "github.com/Esau21/Go-smpt-dte/internal/mail/gmail"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/gin-gonic/gin"
)

// Source lee el buzón IMAP para la sincronización. A diferencia de las
// rutas, no depende de la petición HTTP: solo de la sesión.
type Source struct {
	session  *session
	provider string
}

var _ mailbox.Source = (*Source)(nil)

// SyncSource devuelve el buzón de la sesión de esta petición. También sirve
// a Yahoo por OAuth, que comparte este cliente.
func (ic *Client) SyncSource(c *gin.Context) (mailbox.Source, error) {
	s, ok := sessionOf(c)
	if !ok {
		return nil, errNoSession
	}
	// El proveedor debe coincidir con el de Account, que es con el que se
	// guardan los datos de la cuenta.
	provider := "imap"
	if account, ok := ic.Account(c); ok {
		provider = account.Provider
	}
	return &Source{session: s, provider: provider}, nil
}

// ListDTEMessages devuelve una página de correos con un .json adjunto.
func (s *Source) ListDTEMessages(ctx context.Context, pageToken string, limit int) ([]string, string, error) {
	if limit < 1 || limit > 500 {
		return nil, "", errors.New("invalid page limit")
	}
	var ids []string
	var next string
	err := s.session.pool.use(ctx, func(cn *conn) error {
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

// FetchMessage descarga un correo completo con sus adjuntos.
func (s *Source) FetchMessage(ctx context.Context, id string) (*domain.Message, error) {
	mail, err := s.session.envelope(ctx, id)
	switch {
	case errors.Is(err, errNotFound):
		return nil, mailbox.ErrMessageNotFound
	case errors.Is(err, errUnreadable), errors.Is(err, errTooLarge):
		// Un correo que no se puede leer no trae DTE: se marca como
		// revisado en vez de detener toda la sincronización.
		return &domain.Message{ID: id, Provider: s.provider, DTEIndex: -1}, nil
	case err != nil:
		return nil, err
	}
	return mail_gmail.MessageFromEnvelope(id, "", s.provider, mail), nil
}
