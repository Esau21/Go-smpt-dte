package sync

import (
	"context"
	"errors"
	"fmt"

	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

// SyncIDs sincroniza un conjunto de correos.
// También será utilizado por Gmail Watch y Pub/Sub.
func (s *Service) SyncIDs(
	ctx context.Context,
	account mailbox.Account,
	source mailbox.Source,
	ids []string,
) (Result, error) {

	result := Result{
		Scanned: len(ids),
	}

	if err := validateAccount(account); err != nil {
		return result, err
	}

	if source == nil {
		return result, errors.New("mail source unavailable")
	}

	owner := account.Owner()

	known, err := s.messages.KnownMessages(
		ctx,
		owner,
		ids,
	)

	if err != nil {
		return result, fmt.Errorf(
			"check known messages: %w",
			err,
		)
	}

	seen := make(map[string]bool, len(ids))

	for _, id := range ids {

		if err := ctx.Err(); err != nil {
			return result, err
		}

		if known[id] || seen[id] {
			result.Known++
			continue
		}

		seen[id] = true

		message, err := source.FetchMessage(ctx, id)

		if errors.Is(
			err,
			mailbox.ErrMessageNotFound,
		) {
			result.Missing++
			continue
		}

		if err != nil {
			return result, fmt.Errorf(
				"%w: fetch message: %w",
				ErrSource,
				err,
			)
		}

		if message == nil ||
			message.ID != id ||
			message.Provider != account.Provider {

			return result, errors.New(
				"unexpected message identity",
			)
		}

		if !message.HasDTE() {

			err := s.messages.MarkScanned(
				ctx,
				owner,
				id,
				domain.ScanNoDTE,
			)

			if err != nil {
				return result, err
			}

			result.Skipped++
			continue
		}

		imported, err := s.syncMessage(
			ctx,
			owner,
			message,
		)

		if err != nil {
			return result, fmt.Errorf(
				"sync message %s: %w",
				id,
				err,
			)
		}

		result.Synced++

		if imported {
			result.Imported++
		}
	}

	return result, nil
}
