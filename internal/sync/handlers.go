package sync

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/Esau21/Go-smpt-dte/internal/mailbox"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/gin-gonic/gin"
)

type MailSession interface {
	Account(
		c *gin.Context,
	) (mailbox.Account, bool)

	SyncSource(
		c *gin.Context,
	) (mailbox.Source, error)

	ErrorStatus(err error) int
}

type Handlers struct {
	Service *Service
	Mail    MailSession
}

func (h *Handlers) Sync(c *gin.Context) {

	if h.Service == nil || h.Mail == nil {
		validations.Fail(
			c,
			http.StatusServiceUnavailable,
			"sync_unavailable",
		)
		return
	}

	account, ok := h.Mail.Account(c)

	if !ok {
		validations.Fail(
			c,
			http.StatusUnauthorized,
			"login_required",
		)
		return
	}

	limit, err := strconv.Atoi(
		c.DefaultQuery("limit", "10"),
	)

	if err != nil ||
		limit < 1 ||
		limit > MaxPageSize {

		validations.Fail(
			c,
			http.StatusBadRequest,
			"invalid_limit",
		)
		return
	}

	source, err := h.Mail.SyncSource(c)

	if err != nil {
		validations.Fail(
			c,
			h.Mail.ErrorStatus(err),
			"mail_source_unavailable",
		)
		return
	}

	ctx, cancel := context.WithTimeout(
		c.Request.Context(),
		120*time.Second,
	)
	defer cancel()

	result, err := h.Service.SyncPage(
		ctx,
		account,
		source,
		c.Query("pageToken"),
		limit,
	)

	if err != nil {

		log.Printf("mail sync failed: %v", err)

		status := http.StatusInternalServerError

		switch {
		case errors.Is(err, context.DeadlineExceeded):
			status = http.StatusGatewayTimeout

		case errors.Is(err, ErrSource):
			status = h.Mail.ErrorStatus(err)
		}

		validations.Fail(
			c,
			status,
			"sync_failed",
		)
		return
	}

	c.JSON(http.StatusOK, result)
}
