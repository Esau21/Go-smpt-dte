package mail_gmail

import (
	"context"
	"errors"

	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/gin-gonic/gin"
	"google.golang.org/api/gmail/v1"
)

type Source struct {
	service *gmail.Service
}

var _ mailbox.Source = (*Source)(nil)

func NewSource(service *gmail.Service) *Source {
	return &Source{
		service: service,
	}
}

func (*GmailClient) SyncSource(
	c *gin.Context,
) (mailbox.Source, error) {

	s, ok := sessionOf(c)

	if !ok || s.gmail == nil {
		return nil, errNoSession
	}

	return NewSource(s.gmail), nil
}

func (s *Source) ListDTEMessages(
	ctx context.Context,
	pageToken string,
	limit int,
) ([]string, string, error) {

	if limit < 1 || limit > 500 {
		return nil, "", errors.New("invalid page limit")
	}

	page, err := s.service.Users.Messages.
		List("me").
		Q(dteQuery).
		MaxResults(int64(limit)).
		PageToken(pageToken).
		Context(ctx).
		Do()

	if err != nil {
		return nil, "", err
	}

	ids := make([]string, 0, len(page.Messages))

	for _, message := range page.Messages {
		ids = append(ids, message.Id)
	}

	return ids, page.NextPageToken, nil
}
