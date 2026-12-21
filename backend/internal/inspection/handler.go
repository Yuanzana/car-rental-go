package inspection

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

const (
	maxMultipartFileBytes    = 10 << 20
	maxMultipartRequestBytes = 12 << 20
)

// Handler 暴露检查模块的 10 个 HTTP 接口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.POST("/api/uploads/inspection-photo", httpx.RequireUser(), h.Upload)
	r.POST("/api/orders/:orderNo/inspections", httpx.RequireUser(), h.Submit)
	r.GET("/api/orders/:orderNo/inspections/latest", httpx.RequireUser(), h.Latest)
	r.GET("/api/merchant/inspections/pending", httpx.RequireRole("MERCHANT"), h.MerchantPending)
	r.GET("/api/merchant/inspections/order/:orderNo", httpx.RequireRole("MERCHANT"), h.MerchantHistory)
	r.POST("/api/merchant/inspections/:id/review", httpx.RequireRole("MERCHANT"), h.MerchantReview)
	r.GET("/api/admin/inspections/pending", httpx.RequireRole("ADMIN"), h.AdminPending)
	r.GET("/api/admin/inspections/order/:orderNo", httpx.RequireRole("ADMIN"), h.AdminHistory)
	r.GET("/api/inspections/photos/:photoId/file", httpx.RequireUser(), h.Photo)
	r.POST("/api/admin/inspections/:id/review", httpx.RequireRole("ADMIN"), h.AdminReview)
}

func (h *Handler) Upload(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		// 容器层限制：请求体 12MB、单文件 10MB（超过时按 Java 未专门处理返回 500 通用错误）。
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxMultipartRequestBytes)
		if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
			return nil, err
		}
		form := c.Request.MultipartForm
		if form == nil {
			return nil, errors.New("multipart form missing")
		}
		defer func() { _ = form.RemoveAll() }()

		orderValues, ok := form.Value["orderNo"]
		if !ok || len(orderValues) == 0 {
			return nil, httpx.MissingParam("orderNo")
		}
		orderNo := orderValues[0]
		category := CatOther
		if values, ok := form.Value["category"]; ok && len(values) > 0 {
			category = values[0]
		}
		fileHeaders, ok := form.File["file"]
		if !ok || len(fileHeaders) == 0 {
			return nil, errors.New("missing multipart file part: file")
		}
		fh := fileHeaders[0]
		if fh.Size > maxMultipartFileBytes {
			return nil, errors.New("multipart file exceeds max-file-size")
		}
		f, err := fh.Open()
		if err != nil {
			return nil, httpx.Biz("读取照片失败，请重试")
		}
		defer f.Close()
		content, err := io.ReadAll(f)
		if err != nil {
			return nil, httpx.Biz("读取照片失败，请重试")
		}
		return h.svc.Upload(c.Request.Context(), uid, orderNo, category, fh.Filename, content)
	})
}

func (h *Handler) Submit(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		var req SubmitReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		return h.svc.Submit(c.Request.Context(), uid, c.Param("orderNo"), &req)
	})
}

func (h *Handler) Latest(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		d, err := h.svc.Latest(c.Request.Context(), uid, c.Param("orderNo"))
		if err != nil {
			return nil, err
		}
		if d == nil {
			return nil, nil
		}
		return d, nil
	})
}

func (h *Handler) MerchantPending(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.PendingForMerchant(c.Request.Context(), uid)
	})
}

func (h *Handler) MerchantHistory(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		user, ok := httpx.CurrentUser(c)
		if !ok {
			return nil, httpx.Unauthorized("未登录")
		}
		return h.svc.History(c.Request.Context(), user.ID, user.Role, c.Param("orderNo"))
	})
}

func (h *Handler) MerchantReview(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		user, ok := httpx.CurrentUser(c)
		if !ok {
			return nil, httpx.Unauthorized("未登录")
		}
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req ReviewReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.Approved == nil {
			return nil, httpx.Biz("请选择审核通过或驳回")
		}
		return h.svc.Review(c.Request.Context(), user.ID, user.Role, id, &req)
	})
}

func (h *Handler) AdminPending(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.PendingForAdmin(c.Request.Context())
	})
}

func (h *Handler) AdminHistory(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		user, ok := httpx.CurrentUser(c)
		if !ok {
			return nil, httpx.Unauthorized("未登录")
		}
		return h.svc.History(c.Request.Context(), user.ID, user.Role, c.Param("orderNo"))
	})
}

func (h *Handler) AdminReview(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		user, ok := httpx.CurrentUser(c)
		if !ok {
			return nil, httpx.Unauthorized("未登录")
		}
		id, err := parsePathID(c, "id")
		if err != nil {
			return nil, err
		}
		var req ReviewReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.Approved == nil {
			return nil, httpx.Biz("请选择审核通过或驳回")
		}
		return h.svc.Review(c.Request.Context(), user.ID, user.Role, id, &req)
	})
}

func (h *Handler) Photo(c *gin.Context) {
	user, ok := httpx.CurrentUser(c)
	if !ok {
		httpx.WriteError(c, httpx.Unauthorized("未登录"))
		return
	}
	photoID, err := parsePathID(c, "photoId")
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	content, err := h.svc.Photo(c.Request.Context(), photoID, user.ID, user.Role)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	c.Header("Content-Disposition", "inline; filename*=UTF-8''"+percentEncodeRFC5987(content.OriginName))
	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, content.ContentType, content.Bytes)
}

func parsePathID(c *gin.Context, name string) (int64, error) {
	raw := strings.TrimSpace(c.Param(name))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr(name)
	}
	return id, nil
}
