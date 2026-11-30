package mail_gmail

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"google.golang.org/api/googleapi"
)

func (s *Source) FetchMessage(
	ctx context.Context,
	id string,
) (*domain.Message, error) {

	if strings.TrimSpace(id) == "" {
		return nil, errors.New("message id is required")
	}

	message, err := s.service.Users.Messages.
		Get("me", id).
		Format("raw").
		Fields("id,threadId,internalDate,raw").
		Context(ctx).
		Do()

	if err != nil {
		var apiErr *googleapi.Error

		if errors.As(err, &apiErr) &&
			apiErr.Code == 404 {

			return nil, mailbox.ErrMessageNotFound
		}

		return nil, fmt.Errorf(
			"fetch message %s: %w",
			id,
			err,
		)
	}

	return parseMessage(message)
}
