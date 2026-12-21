package admin

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

const (
	maxMultipartFileBytes    = 10 << 20
	maxMultipartRequestBytes = 12 << 20
)

func (h *Handler) KBDocs(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 20)
		if err != nil {
			return nil, err
		}
		return h.svc.KBDocs(c.Request.Context(), page, size, c.Query("stage"))
	})
}

func (h *Handler) CreateKBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var req KBDocReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.CreateKBDoc(c.Request.Context(), uid, &req)
	})
}

func (h *Handler) UploadKBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMultipartRequestBytes)
		if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
			if errors.Is(err, http.ErrNotMultipart) {
				return nil, httpx.MissingParam("file")
			}
			return nil, err
		}
		form := c.Request.MultipartForm
		if form == nil {
			return nil, errors.New("multipart form missing")
		}
		defer func() { _ = form.RemoveAll() }()

		fileHeaders, ok := form.File["file"]
		if !ok || len(fileHeaders) == 0 {
			return nil, httpx.MissingParam("file")
		}
		fh := fileHeaders[0]
		if fh.Size > maxMultipartFileBytes {
			return nil, errors.New("multipart file exceeds max-file-size")
		}
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		content, err := io.ReadAll(f)
		if err != nil {
			return nil, err
		}
		return h.svc.UploadKBDoc(c.Request.Context(), uid, &KBUploadInput{
			FileName:      fh.Filename,
			Content:       content,
			Title:         multipartField(form, "title"),
			Category:      multipartField(form, "category"),
			Version:       multipartField(form, "version"),
			EffectiveFrom: multipartField(form, "effectiveFrom"),
			EffectiveTo:   multipartField(form, "effectiveTo"),
		})
	})
}

func multipartField(form *multipart.Form, name string) *string {
	values, ok := form.Value[name]
	if !ok {
		return nil
	}
	if len(values) == 0 {
		empty := ""
		return &empty
	}
	v := values[0]
	return &v
}

func (h *Handler) UpdateKBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		docID, err := pathID(c, "docId")
		if err != nil {
			return nil, err
		}
		var req KBDocUpdateReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.UpdateKBDoc(c.Request.Context(), uid, docID, &req)
	})
}

func (h *Handler) RebuildKBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		docID, err := pathID(c, "docId")
		if err != nil {
			return nil, err
		}
		return h.svc.RebuildKBDoc(c.Request.Context(), uid, docID)
	})
}

func (h *Handler) RebuildAllKB(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.RebuildAllKB(c.Request.Context(), uid)
	})
}

func (h *Handler) SearchTestKB(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var req SearchTestReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.SearchTestKB(c.Request.Context(), uid, req.Question, req.TopK)
	})
}

func (h *Handler) DeleteKBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		docID, err := pathID(c, "docId")
		if err != nil {
			return nil, err
		}
		return h.svc.DeleteKBDoc(c.Request.Context(), uid, docID)
	})
}

func (h *Handler) KBJobs(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 20)
		if err != nil {
			return nil, err
		}
		docID, err := parseOptionalInt64Query(c, "docId")
		if err != nil {
			return nil, err
		}
		return h.svc.KBJobs(c.Request.Context(), page, size, c.Query("status"), docID)
	})
}

func (h *Handler) RetryKBJob(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		jobID, err := pathID(c, "jobId")
		if err != nil {
			return nil, err
		}
		if err := h.svc.RetryKBJob(c.Request.Context(), jobID); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) EvaluateKB(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var req EvaluateReq
		if _, err := bindOptionalJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.EvaluateKB(c.Request.Context(), uid, req.TopK)
	})
}

func (h *Handler) RetrievalLogs(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		page, err := queryIntDefault(c, "page", 1)
		if err != nil {
			return nil, err
		}
		size, err := queryIntDefault(c, "size", 20)
		if err != nil {
			return nil, err
		}
		webFallback, err := queryIntOptional(c, "webFallback")
		if err != nil {
			return nil, err
		}
		return h.svc.RetrievalLogs(c.Request.Context(), page, size, webFallback, c.Query("sessionId"))
	})
}
