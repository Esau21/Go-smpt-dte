package mailbox

import (
	"context"
	"errors"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
)

var ErrMessageNotFound = errors.New("mail message not found")

type Source interface {
	ListDTEMessages(
		ctx context.Context,
		pageToken string,
		limit int,
	) (ids []string, next string, err error)

	FetchMessage(
		ctx context.Context,
		id string,
	) (*domain.Message, error)
}
