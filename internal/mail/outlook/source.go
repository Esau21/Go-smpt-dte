package mail_outlook

import (
	"context"
	"errors"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	mail_gmail "github.com/Esau21/Go-smpt-dte/internal/mail/gmail"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/gin-gonic/gin"
)

// Source lee el buzón de Outlook para la sincronización. A diferencia de las
// rutas, no depende de la petición HTTP: solo de la sesión.
type Source struct {
	session session
}

var _ mailbox.Source = (*Source)(nil)

// SyncSource devuelve el buzón de la sesión de esta petición.
func (*Client) SyncSource(c *gin.Context) (mailbox.Source, error) {
	s, ok := sessionOf(c)
	if !ok {
		return nil, errNoSession
	}
	return &Source{session: s}, nil
}

// ListDTEMessages devuelve una página de correos con un .json adjunto.
func (s *Source) ListDTEMessages(ctx context.Context, pageToken string, limit int) ([]string, string, error) {
	if limit < 1 || limit > 500 {
		return nil, "", errors.New("invalid page limit")
	}
	page, err := s.session.page(ctx, "filename:json", pageToken, limit)
	if err != nil {
		return nil, "", err
	}
	ids := make([]string, len(page.Value))
	for i, m := range page.Value {
		ids[i] = m.ID
	}
	return ids, encodePage(page.NextLink), nil
}

// FetchMessage descarga un correo completo con sus adjuntos.
func (s *Source) FetchMessage(ctx context.Context, id string) (*domain.Message, error) {
	mail, err := s.session.envelope(ctx, id)
	var graphErr *graphError
	switch {
	case errors.As(err, &graphErr) && graphErr.status == 404:
		return nil, mailbox.ErrMessageNotFound
	case errors.Is(err, errUnreadable):
		// Un correo que no se puede interpretar no trae DTE: se marca como
		// revisado en vez de detener toda la sincronización.
		return &domain.Message{ID: id, Provider: "outlook", DTEIndex: -1}, nil
	case err != nil:
		return nil, err
	}
	return mail_gmail.MessageFromEnvelope(id, "", "outlook", mail), nil
}
