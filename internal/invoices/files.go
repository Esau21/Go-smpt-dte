package invoices

import (
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/Esau21/Go-smpt-dte/internal/bucket"
	"github.com/Esau21/Go-smpt-dte/internal/store"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) SaveFile(c *gin.Context) {

	owner, ok := h.owner(c)

	if !ok {
		return
	}

	if h.Bucket == nil {
		validations.Fail(
			c,
			http.StatusServiceUnavailable,
			"bucket_unavailable",
		)
		return
	}

	var body struct {
		MessageID string `json:"messageId"`
		Index     *int   `json:"index"`
	}

	if err := c.ShouldBindJSON(&body); err != nil ||
		body.MessageID == "" ||
		body.Index == nil ||
		*body.Index < 0 {

		validations.Fail(
			c,
			http.StatusBadRequest,
			"invalid_body",
		)
		return
	}

	file, err := h.Store.SaveFile(
		c.Request.Context(),
		owner,
		body.MessageID,
		*body.Index,
	)

	if errors.Is(err, store.ErrNotFound) {
		validations.Fail(
			c,
			http.StatusNotFound,
			"attachment_not_synced",
		)
		return
	}

	if err != nil {
		validations.Fail(
			c,
			http.StatusInternalServerError,
			"database_error",
		)
		return
	}

	c.JSON(http.StatusCreated, file)
}

func (h *Handlers) ListFiles(c *gin.Context) {

	owner, ok := h.owner(c)

	if !ok {
		return
	}

	files, err := h.Store.ListFiles(
		c.Request.Context(),
		owner,
		c.Query("messageId"),
	)

	if err != nil {
		validations.Fail(
			c,
			http.StatusInternalServerError,
			"database_error",
		)
		return
	}

	account, _ := h.Mail.Account(c)

	bucketName := ""

	if h.Bucket != nil {
		bucketName = h.Bucket.Name()
	}

	c.JSON(http.StatusOK, gin.H{
		"files":   files,
		"bucket":  bucketName,
		"account": account.Email,
	})
}

func fileID(c *gin.Context) (int64, bool) {

	id, err := strconv.ParseInt(
		c.Param("id"),
		10,
		64,
	)

	if err != nil || id <= 0 {
		validations.Fail(
			c,
			http.StatusBadRequest,
			"invalid_id",
		)
		return 0, false
	}

	return id, true
}

func (h *Handlers) DownloadFile(c *gin.Context) {

	owner, ok := h.owner(c)

	if !ok {
		return
	}

	id, ok := fileID(c)

	if !ok {
		return
	}

	if h.Bucket == nil {
		validations.Fail(
			c,
			http.StatusServiceUnavailable,
			"bucket_unavailable",
		)
		return
	}

	ctx := c.Request.Context()

	file, err := h.Store.GetFile(
		ctx,
		owner,
		id,
	)

	if errors.Is(err, store.ErrNotFound) {
		validations.Fail(
			c,
			http.StatusNotFound,
			"file_not_found",
		)
		return
	}

	if err != nil {
		validations.Fail(
			c,
			http.StatusInternalServerError,
			"database_error",
		)
		return
	}

	content, err := h.Bucket.Get(
		ctx,
		file.Path,
	)

	if errors.Is(err, bucket.ErrNotFound) {
		validations.Fail(
			c,
			http.StatusNotFound,
			"object_not_found",
		)
		return
	}

	if err != nil {
		validations.Fail(
			c,
			http.StatusBadGateway,
			"bucket_error",
		)
		return
	}

	contentType := "application/octet-stream"
	disposition := "attachment"

	if strings.HasSuffix(
		strings.ToLower(file.Filename),
		".pdf",
	) && file.ContentType == "application/pdf" &&
		c.Query("download") == "" {

		contentType = "application/pdf"
		disposition = "inline"
	}

	c.Header(
		"Content-Disposition",
		mime.FormatMediaType(
			disposition,
			map[string]string{
				"filename": file.Filename,
			},
		),
	)

	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")

	c.Data(
		http.StatusOK,
		contentType,
		content,
	)
}

func (h *Handlers) DeleteFile(c *gin.Context) {

	owner, ok := h.owner(c)

	if !ok {
		return
	}

	id, ok := fileID(c)

	if !ok {
		return
	}

	err := h.Store.DeleteFile(
		c.Request.Context(),
		owner,
		id,
	)

	if errors.Is(err, store.ErrNotFound) {
		validations.Fail(
			c,
			http.StatusNotFound,
			"file_not_found",
		)
		return
	}

	if err != nil {
		validations.Fail(
			c,
			http.StatusInternalServerError,
			"database_error",
		)
		return
	}

	// No borramos el objeto de GCS porque
	// el correo sincronizado aún lo referencia.

	c.Status(http.StatusNoContent)
}
