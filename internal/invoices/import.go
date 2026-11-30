package invoices

import (
	"context"
	"errors"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
)

func (h *Handlers) ImportDTE(
	ctx context.Context,
	owner string,
	message *mailbox.Message,
) (bool, error) {

	if h.Store == nil {
		return false, errors.New(
			"invoice database unavailable",
		)
	}

	invoice, ok := toInvoice(message)

	if !ok {
		return false, errors.New("invalid DTE")
	}

	invoice.CodigoGeneracion = strings.TrimSpace(
		invoice.CodigoGeneracion,
	)

	if invoice.CodigoGeneracion == "" {
		return false, errors.New(
			"invalid generation code",
		)
	}

	return h.Store.Upsert(ctx, owner, invoice)
}
