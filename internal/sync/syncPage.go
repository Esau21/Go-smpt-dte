package sync

import (
	"context"
	"errors"
	"fmt"

	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

func (s *Service) SyncPage(
	ctx context.Context,
	account mailbox.Account,
	source mailbox.Source,
	pageToken string,
	limit int,
) (Result, error) {

	var result Result

	if err := validateAccount(account); err != nil {
		return result, err
	}

	if limit < 1 || limit > MaxPageSize {
		return result, ErrInvalidLimit
	}

	if source == nil {
		return result, errors.New("mail source unavailable")
	}

	ids, next, err := source.ListDTEMessages(
		ctx,
		pageToken,
		limit,
	)

	if err != nil {
		return result, fmt.Errorf(
			"%w: list messages: %w",
			ErrSource,
			err,
		)
	}

	result, err = s.SyncIDs(
		ctx,
		account,
		source,
		ids,
	)

	if err != nil {
		return result, err
	}

	result.NextPageToken = next
	result.Done = next == ""

	return result, nil
}
