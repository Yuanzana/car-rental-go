package contract

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"

	"car-rental-go/backend/internal/platform/httpx"
)

// ServiceAPI 是 Handler 依赖的合同服务能力；*Service 实现它。
type ServiceAPI interface {
	Current(ctx context.Context, userID int64, orderNo string) (*Contract, error)
	History(ctx context.Context, userID int64, orderNo string) ([]Contract, error)
	File(ctx context.Context, userID int64, orderNo string, contractID int64) (*FileResult, error)
	Verify(ctx context.Context, userID int64, orderNo string) (*VerifyResult, error)
	Sign(ctx context.Context, userID int64, orderNo, signName, signIP string) (*Contract, error)
	AdminHistory(ctx context.Context, orderNo string) ([]Contract, error)
	AdminFile(ctx context.Context, orderNo string, contractID int64) (*FileResult, error)
}

var _ ServiceAPI = (*Service)(nil)

// Handler 暴露合同模块的 7 个 HTTP 接口（租客 5 个 + 管理员 2 个）。
type Handler struct {
	svc ServiceAPI
}

func NewHandler(svc ServiceAPI) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes 注册全部合同路由。租客路由挂在 /api/orders/:orderNo 下，
// 与 order 包的静态子路径（pay/cancel/change-time/renew/review 等）互不冲突。
func (h *Handler) RegisterRoutes(r gin.IRouter) {
	r.GET("/api/orders/:orderNo/contract", httpx.RequireUser(), h.Current)
	r.GET("/api/orders/:orderNo/contracts", httpx.RequireUser(), h.History)
	r.GET("/api/orders/:orderNo/contracts/:contractId/file", httpx.RequireUser(), h.File)
	r.GET("/api/orders/:orderNo/contract/verify", httpx.RequireUser(), h.Verify)
	r.POST("/api/orders/:orderNo/contract/sign", httpx.RequireUser(), h.Sign)
	r.GET("/api/admin/orders/:orderNo/contracts", httpx.RequireRole("ADMIN"), h.AdminHistory)
	r.GET("/api/admin/orders/:orderNo/contracts/:contractId/file", httpx.RequireRole("ADMIN"), h.AdminFile)
}

func (h *Handler) Current(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Current(c.Request.Context(), userID, c.Param("orderNo"))
	})
}

func (h *Handler) History(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.History(c.Request.Context(), userID, c.Param("orderNo"))
	})
}

func (h *Handler) File(c *gin.Context) {
	userID, err := httpx.CurrentID(c)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	contractID, err := pathContractID(c)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	file, err := h.svc.File(c.Request.Context(), userID, c.Param("orderNo"), contractID)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	writePDF(c, file)
}

func (h *Handler) Verify(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		return h.svc.Verify(c.Request.Context(), userID, c.Param("orderNo"))
	})
}

func (h *Handler) Sign(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		var req SignReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if req.SignName != nil && utf16Len(*req.SignName) > 50 {
			return nil, &httpx.FieldError{Field: "signName", Message: "签署人姓名不能超过 50 字"}
		}
		userID, err := httpx.CurrentID(c)
		if err != nil {
			return nil, err
		}
		name := ""
		if req.SignName != nil {
			name = *req.SignName
		}
		return h.svc.Sign(c.Request.Context(), userID, c.Param("orderNo"), name, c.ClientIP())
	})
}

func (h *Handler) AdminHistory(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		return h.svc.AdminHistory(c.Request.Context(), c.Param("orderNo"))
	})
}

func (h *Handler) AdminFile(c *gin.Context) {
	contractID, err := pathContractID(c)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	file, err := h.svc.AdminFile(c.Request.Context(), c.Param("orderNo"), contractID)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	writePDF(c, file)
}

func pathContractID(c *gin.Context) (int64, error) {
	raw := trimAllWhitespace(c.Param("contractId"))
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, httpx.ParamTypeErr("contractId")
	}
	return id, nil
}

func trimAllWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

func writePDF(c *gin.Context, file *FileResult) {
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", springContentDisposition(file.FileName))
	c.Header("Content-Length", strconv.Itoa(len(file.Bytes)))
	c.Data(http.StatusOK, "application/pdf", file.Bytes)
}

// springContentDisposition 复刻 Spring 7 ContentDisposition.attachment()
// .filename(fileName, UTF_8).build().toString()：
//
//	attachment; filename="=?UTF-8?Q?...?="; filename*=UTF-8''%E6%B1%BD...
//
// 前端按 filename*=UTF-8”... 解析并 decodeURIComponent，与旧后端输出一致。
func springContentDisposition(filename string) string {
	return `attachment; filename="` + encodeRFC2047Q(filename) + `"; filename*=UTF-8''` + encodeRFC5987(filename)
}

func encodeRFC2047Q(s string) string {
	var sb strings.Builder
	sb.WriteString("=?UTF-8?Q?")
	for _, b := range []byte(s) {
		switch {
		case b == 32:
			sb.WriteByte('_')
		case b >= 33 && b <= 126 && b != '"' && b != '=' && b != '?' && b != '_':
			sb.WriteByte(b)
		default:
			sb.WriteByte('=')
			sb.WriteByte(upperHex(b >> 4))
			sb.WriteByte(upperHex(b & 0x0F))
		}
	}
	sb.WriteString("?=")
	return sb.String()
}

func encodeRFC5987(s string) string {
	var sb strings.Builder
	for _, b := range []byte(s) {
		if isRFC5987AttrChar(b) {
			sb.WriteByte(b)
		} else {
			sb.WriteByte('%')
			sb.WriteByte(upperHex(b >> 4))
			sb.WriteByte(upperHex(b & 0x0F))
		}
	}
	return sb.String()
}

func isRFC5987AttrChar(b byte) bool {
	if (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
		return true
	}
	switch b {
	case '!', '#', '$', '&', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

func upperHex(n byte) byte {
	const digits = "0123456789ABCDEF"
	return digits[n&0x0F]
}
