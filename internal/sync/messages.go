package sync

import (
	"context"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	db_mongo "github.com/Esau21/Go-smpt-dte/internal/db/mongo"
	"github.com/Esau21/Go-smpt-dte/internal/domain"
	"github.com/Esau21/Go-smpt-dte/internal/dte"
	"github.com/Esau21/Go-smpt-dte/internal/validations"
	"github.com/gin-gonic/gin"
)

// MessageReader lee los correos ya sincronizados.
type MessageReader interface {
	CountMessages(ctx context.Context, owner string) (int64, error)
	ListMessages(ctx context.Context, owner string, limit int64, offset int64) ([]domain.MessageSummary, error)
	GetMessage(ctx context.Context, owner string, id string) (*domain.Message, error)
}

// ObjectReader lee los adjuntos que la sincronización subió al bucket.
type ObjectReader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// MessageHandlers sirve los correos sincronizados desde la base de datos y
// el bucket, sin consultar al proveedor de correo: abrir una factura ya
// guardada no depende de que Gmail u Outlook respondan a tiempo.
type MessageHandlers struct {
	Messages MessageReader
	Objects  ObjectReader
	Mail     MailSession
}

// owner devuelve la cuenta con sesión, o responde el error y devuelve false.
func (h *MessageHandlers) owner(c *gin.Context) (string, bool) {
	if h.Messages == nil || h.Objects == nil || h.Mail == nil {
		validations.Fail(c, http.StatusServiceUnavailable, "database_unavailable")
		return "", false
	}
	account, ok := h.Mail.Account(c)
	if !ok {
		validations.Fail(c, http.StatusUnauthorized, "login_required")
		return "", false
	}
	return account.Owner(), true
}

// message busca un correo sincronizado, o responde el error y devuelve nil.
func (h *MessageHandlers) message(c *gin.Context, owner string) *domain.Message {
	message, err := h.Messages.GetMessage(c.Request.Context(), owner, c.Param("id"))
	if errors.Is(err, db_mongo.ErrNotFound) || errors.Is(err, db_mongo.ErrInvalidIdentity) {
		validations.Fail(c, http.StatusNotFound, "message_not_synced")
		return nil
	}
	if err != nil {
		validations.Fail(c, http.StatusInternalServerError, "database_error")
		return nil
	}
	return message
}

// List devuelve una página de correos sincronizados, del más nuevo al más
// viejo, y cuántos hay en total.
func (h *MessageHandlers) List(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	limit, err := strconv.ParseInt(c.DefaultQuery("limit", "10"), 10, 64)
	if err != nil || limit < 1 || limit > 25 {
		validations.Fail(c, http.StatusBadRequest, "limit_must_be_1_to_25")
		return
	}
	offset, err := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 64)
	if err != nil || offset < 0 {
		validations.Fail(c, http.StatusBadRequest, "invalid_offset")
		return
	}

	ctx := c.Request.Context()
	total, err := h.Messages.CountMessages(ctx, owner)
	if err != nil {
		validations.Fail(c, http.StatusInternalServerError, "database_error")
		return
	}
	messages, err := h.Messages.ListMessages(ctx, owner, limit, offset)
	if err != nil {
		validations.Fail(c, http.StatusInternalServerError, "database_error")
		return
	}
	c.JSON(http.StatusOK, gin.H{"messages": messages, "total": total})
}

// maxInlineBytes limita cuánto pesan las imágenes que se incrustan en el HTML.
const maxInlineBytes = 8 << 20

// Get devuelve un correo sincronizado con la misma forma que el correo leído
// en vivo: cabeceras, texto, HTML con las imágenes incrustadas y adjuntos.
func (h *MessageHandlers) Get(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	message := h.message(c, owner)
	if message == nil {
		return
	}

	// Las imágenes del cuerpo ("cid:...") se leen del bucket. Si alguna
	// falla, el correo se muestra igual, sin esa imagen.
	html := message.HTML
	budget := maxInlineBytes
	for _, inline := range message.Inlines {
		reference := "cid:" + inline.ContentID
		if inline.ContentID == "" || inline.ObjectKey == "" || !strings.Contains(html, reference) {
			continue
		}
		content, err := h.Objects.Get(c.Request.Context(), inline.ObjectKey)
		if err != nil || len(content) > budget {
			continue
		}
		budget -= len(content)
		src := "data:" + inline.ContentType + ";base64," + base64.StdEncoding.EncodeToString(content)
		html = strings.ReplaceAll(html, reference, src)
	}

	attachments := make([]gin.H, 0, len(message.Attachments))
	for _, attachment := range message.Attachments {
		attachments = append(attachments, gin.H{
			"index":       attachment.Index,
			"filename":    attachment.Filename,
			"contentType": attachment.ContentType,
			"size":        attachment.Size,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"id":          message.ID,
		"threadId":    message.ThreadID,
		"from":        message.From,
		"to":          message.To,
		"subject":     message.Subject,
		"date":        message.Date,
		"text":        message.Text,
		"html":        html,
		"attachments": attachments,
	})
}

// object lee un objeto del bucket, o responde el error y devuelve false.
func (h *MessageHandlers) object(c *gin.Context, key, missing string) ([]byte, bool) {
	if key == "" {
		validations.Fail(c, http.StatusNotFound, missing)
		return nil, false
	}
	content, err := h.Objects.Get(c.Request.Context(), key)
	if err != nil {
		validations.Fail(c, http.StatusBadGateway, "bucket_error")
		return nil, false
	}
	return content, true
}

// DTE devuelve el DTE (.json) de un correo sincronizado, ya interpretado.
func (h *MessageHandlers) DTE(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	message := h.message(c, owner)
	if message == nil {
		return
	}
	content, ok := h.object(c, message.DTEObjectKey, "dte_not_found")
	if !ok {
		return
	}
	doc, err := dte.Parse(content)
	if err != nil {
		validations.Fail(c, http.StatusUnprocessableEntity, "invalid_dte")
		return
	}
	c.JSON(http.StatusOK, doc)
}

// Attachment entrega un adjunto de un correo sincronizado. Solo los PDF se
// muestran en el navegador; todo lo demás se descarga, para que un adjunto
// malicioso (por ejemplo un .html) nunca se ejecute dentro de la aplicación.
func (h *MessageHandlers) Attachment(c *gin.Context) {
	owner, ok := h.owner(c)
	if !ok {
		return
	}
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil || index < 0 {
		validations.Fail(c, http.StatusBadRequest, "invalid_attachment")
		return
	}
	message := h.message(c, owner)
	if message == nil {
		return
	}

	var found *domain.Attachment
	for i := range message.Attachments {
		if message.Attachments[i].Index == index {
			found = &message.Attachments[i]
			break
		}
	}
	if found == nil {
		validations.Fail(c, http.StatusNotFound, "attachment_not_found")
		return
	}
	content, ok := h.object(c, found.ObjectKey, "attachment_not_found")
	if !ok {
		return
	}

	contentType, disposition := "application/octet-stream", "attachment"
	if strings.HasSuffix(strings.ToLower(found.Filename), ".pdf") && c.Query("download") == "" {
		contentType, disposition = "application/pdf", "inline"
	}
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": found.Filename}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, contentType, content)
}
