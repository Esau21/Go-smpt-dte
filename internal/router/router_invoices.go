package router

import "github.com/gin-gonic/gin"

func (ro *Routes) InvoiceRoutes(r *gin.Engine) {

	routes := r.Group("/api/v1/invoices")

	{
		if ro.Sync != nil {
			routes.POST(
				"/sync",
				ro.Mail.WithSession(ro.Sync.Sync),
			)
		}

		routes.GET(
			"",
			ro.Mail.WithSession(ro.Invoices.List),
		)

		routes.GET(
			"/summary",
			ro.Mail.WithSession(ro.Invoices.Summary),
		)

		routes.GET(
			"/export",
			ro.Mail.WithSession(ro.Invoices.Export),
		)

		routes.PATCH(
			"/:id",
			ro.Mail.WithSession(ro.Invoices.Update),
		)
	}

	files := r.Group("/api/v1/files")

	{
		files.POST(
			"",
			ro.Mail.WithSession(ro.Invoices.SaveFile),
		)

		files.GET(
			"",
			ro.Mail.WithSession(ro.Invoices.ListFiles),
		)

		files.GET(
			"/:id",
			ro.Mail.WithSession(ro.Invoices.DownloadFile),
		)

		files.DELETE(
			"/:id",
			ro.Mail.WithSession(ro.Invoices.DeleteFile),
		)
	}
}
