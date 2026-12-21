package internalapi

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"

	"car-rental-go/backend/internal/platform/httpx"
	"car-rental-go/backend/internal/platform/store"
)

func (h *Handler) KBChunks(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		query := c.Request.URL.Query()
		var ids []int64
		if raw := strings.TrimSpace(query.Get("ids")); raw != "" {
			parts := strings.Split(raw, ",")
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				id, err := strconv.ParseInt(part, 10, 64)
				if err != nil {
					return nil, httpx.ParamTypeErr("ids")
				}
				ids = append(ids, id)
				if len(ids) >= 50 {
					break
				}
			}
		}
		var docID *int64
		if raw := strings.TrimSpace(query.Get("docId")); raw != "" {
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, httpx.ParamTypeErr("docId")
			}
			docID = &id
		}
		level := strings.ToUpper(strings.TrimSpace(query.Get("level")))
		items, err := h.queryKBChunks(c.Request.Context(), ids, docID, level)
		if err != nil {
			return nil, err
		}
		return items, nil
	})
}

func kbFileTypeOf(doc *kbDocFull) string {
	if doc.FileType != nil && strings.TrimSpace(*doc.FileType) != "" {
		return strings.ToUpper(strings.TrimSpace(*doc.FileType))
	}
	if doc.FileURL != nil && strings.TrimSpace(*doc.FileURL) != "" {
		switch strings.ToLower(filepath.Ext(*doc.FileURL)) {
		case ".pdf":
			return "PDF"
		case ".docx":
			return "DOCX"
		case ".md":
			return "MD"
		case ".txt":
			return "TXT"
		}
	}
	return "TEXT"
}

func dateText(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format("2006-01-02")
	return &v
}

func (h *Handler) KBDoc(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		docID, err := parsePathID(c, "docId")
		if err != nil {
			return nil, err
		}
		doc, err := h.findKBDoc(c.Request.Context(), nil, docID, false)
		if err != nil {
			return nil, err
		}
		if doc == nil {
			return nil, httpx.Biz("文档不存在")
		}
		fileType := kbFileTypeOf(doc)
		out := KBDocInternal{
			ID:             doc.ID,
			Title:          doc.Title,
			Category:       doc.Category,
			Version:        doc.Version,
			Status:         doc.Status,
			Revision:       doc.Revision,
			FileType:       fileType,
			FileName:       doc.FileName,
			FileURL:        doc.FileURL,
			EffectiveFrom:  dateText(doc.EffectiveFrom),
			EffectiveTo:    dateText(doc.EffectiveTo),
			ContentHash:    doc.ContentHash,
			EmbeddingModel: doc.EmbeddingModel,
			ChunkerVersion: doc.ChunkerVersion,
		}
		if fileType == "TEXT" {
			content := ""
			if doc.Content != nil {
				content = *doc.Content
			}
			out.Content = &content
			format := "text"
			if doc.Format != nil && strings.TrimSpace(*doc.Format) != "" {
				format = *doc.Format
			}
			out.Format = &format
		}
		return out, nil
	})
}

func (h *Handler) KBDocFile(c *gin.Context) {
	docID, err := parsePathID(c, "docId")
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	doc, err := h.findKBDoc(c.Request.Context(), nil, docID, false)
	if err != nil {
		httpx.WriteError(c, err)
		return
	}
	if doc == nil {
		httpx.WriteError(c, httpx.Biz("文档不存在"))
		return
	}
	if doc.FileURL == nil || strings.TrimSpace(*doc.FileURL) == "" {
		httpx.WriteError(c, httpx.Biz("该文档没有源文件"))
		return
	}
	data, err := h.blob.Load(c.Request.Context(), *doc.FileURL)
	if err != nil {
		// C3 约定：存储里读不到统一返回"文件不存在或已损坏"。
		httpx.WriteError(c, httpx.Biz("文件不存在或已损坏"))
		return
	}
	contentType := "application/octet-stream"
	switch kbFileTypeOf(doc) {
	case "PDF":
		contentType = "application/pdf"
	case "DOCX":
		contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case "MD", "TXT":
		contentType = "text/plain; charset=utf-8"
	}
	c.Data(http.StatusOK, contentType, data)
}

func (h *Handler) KBPutChunks(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		docID, err := parsePathID(c, "docId")
		if err != nil {
			return nil, err
		}
		var req KBChunksPutReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		return h.putKBChunks(c.Request.Context(), docID, &req)
	})
}

const kbChunksInvalidMsg = "提交的数据不符合约束，请检查字段长度或内容后重试"

type kbChunkInput struct {
	index       int
	level       string
	parentID    *int64
	sectionPath *string
	pageNo      *int
	content     string
	tokenCount  int
	contentHash string
}

func kbInvalidChunks() error { return httpx.Param(kbChunksInvalidMsg) }

func kbUTF16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// validateKBChunksPut 按接口文档 C4 校验必填、枚举、父子关系与字段长度。
func validateKBChunksPut(req *KBChunksPutReq) (*int64, string, []kbChunkInput, error) {
	if req == nil || req.Revision == nil || req.ContentHash == nil || req.Chunks == nil {
		return nil, "", nil, kbInvalidChunks()
	}
	contentHash := *req.ContentHash
	if strings.TrimSpace(contentHash) == "" || kbUTF16Len(contentHash) > 64 {
		return nil, "", nil, kbInvalidChunks()
	}
	raw := *req.Chunks
	inputs := make([]kbChunkInput, 0, len(raw))
	levels := make(map[int64]string, len(raw))
	seen := make(map[int64]bool, len(raw))
	for _, ch := range raw {
		if ch.Index == nil || *ch.Index < 0 || seen[int64(*ch.Index)] {
			return nil, "", nil, kbInvalidChunks()
		}
		level := strings.ToUpper(strings.TrimSpace(ch.Level))
		if level != "PARENT" && level != "CHILD" {
			return nil, "", nil, kbInvalidChunks()
		}
		if ch.Content == nil || *ch.Content == "" || ch.TokenCount == nil || *ch.TokenCount < 0 {
			return nil, "", nil, kbInvalidChunks()
		}
		if ch.ContentHash == nil {
			return nil, "", nil, kbInvalidChunks()
		}
		chunkHash := *ch.ContentHash
		if strings.TrimSpace(chunkHash) == "" || kbUTF16Len(chunkHash) > 64 {
			return nil, "", nil, kbInvalidChunks()
		}
		if ch.SectionPath != nil && kbUTF16Len(*ch.SectionPath) > 512 {
			return nil, "", nil, kbInvalidChunks()
		}
		var parentID *int64
		if level == "CHILD" {
			if ch.ParentID == nil {
				return nil, "", nil, kbInvalidChunks()
			}
			p := *ch.ParentID
			parentID = &p
		}
		inputs = append(inputs, kbChunkInput{
			index:       *ch.Index,
			level:       level,
			parentID:    parentID,
			sectionPath: ch.SectionPath,
			pageNo:      ch.PageNo,
			content:     *ch.Content,
			tokenCount:  *ch.TokenCount,
			contentHash: chunkHash,
		})
		seen[int64(*ch.Index)] = true
		levels[int64(*ch.Index)] = level
	}
	for _, in := range inputs {
		if in.level != "CHILD" {
			continue
		}
		if levels[*in.parentID] != "PARENT" {
			return nil, "", nil, kbInvalidChunks()
		}
	}
	return req.Revision, contentHash, inputs, nil
}

func (h *Handler) putKBChunks(ctx context.Context, docID int64, req *KBChunksPutReq) (map[string]any, error) {
	revision, contentHash, chunks, err := validateKBChunksPut(req)
	if err != nil {
		return nil, err
	}
	var result map[string]any
	err = store.Tx(ctx, h.db, func(tx *sqlx.Tx) error {
		doc, err := h.findKBDoc(ctx, tx, docID, true)
		if err != nil {
			return err
		}
		if doc == nil {
			return httpx.Biz("文档不存在")
		}
		if doc.Revision != *revision {
			return httpx.Conflict("文档已被更新的任务处理")
		}
		oldChunks, err := h.existingChunks(ctx, tx, docID)
		if err != nil {
			return err
		}
		buckets := make(map[string][]int64)
		for _, oc := range oldChunks {
			if oc.ContentHash == nil || *oc.ContentHash == "" {
				continue
			}
			key := oc.Level + "|" + *oc.ContentHash
			buckets[key] = append(buckets[key], oc.ID)
		}
		keepIDs := make([]int64, 0, len(chunks))
		chunkIDs := make([]int64, len(chunks))
		indexToID := make(map[int64]int64, len(chunks))
		childCount := 0
		for i, ch := range chunks {
			cw := chunkWrite{
				ChunkIndex:  ch.index,
				Level:       ch.level,
				ParentID:    nil,
				SectionPath: ch.sectionPath,
				PageNo:      ch.pageNo,
				Content:     ch.content,
				TokenCount:  ch.tokenCount,
				ContentHash: ch.contentHash,
			}
			var reusedID int64
			key := ch.level + "|" + ch.contentHash
			if list := buckets[key]; len(list) > 0 {
				reusedID = list[0]
				buckets[key] = list[1:]
			}
			if reusedID != 0 {
				if err := h.updateChunk(ctx, tx, reusedID, cw); err != nil {
					return err
				}
				chunkIDs[i] = reusedID
			} else {
				id, err := h.insertChunk(ctx, tx, docID, cw)
				if err != nil {
					return err
				}
				chunkIDs[i] = id
			}
			keepIDs = append(keepIDs, chunkIDs[i])
			indexToID[int64(ch.index)] = chunkIDs[i]
			if ch.level == "CHILD" {
				childCount++
			}
		}
		if err := h.deleteChunksExcept(ctx, tx, docID, keepIDs); err != nil {
			return err
		}
		for i, ch := range chunks {
			if ch.level != "CHILD" {
				continue
			}
			if parentChunkID, ok := indexToID[*ch.parentID]; ok {
				if err := h.setChunkParent(ctx, tx, chunkIDs[i], parentChunkID); err != nil {
					return err
				}
			}
		}
		if err := h.updateKBDocAfterChunks(ctx, tx, docID, childCount, contentHash,
			req.EmbeddingModel, req.ChunkerVersion, req.ParserVersion); err != nil {
			return err
		}
		result = map[string]any{"docId": docID, "chunks": childCount}
		return nil
	})
	return result, err
}

func (h *Handler) KBJobProgress(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		jobID, err := parsePathID(c, "jobId")
		if err != nil {
			return nil, err
		}
		var req KBProgressReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		stage := strings.ToUpper(strings.TrimSpace(req.Stage))
		if stage != "PARSING" && stage != "CHUNKING" && stage != "EMBEDDING" {
			return nil, httpx.Param("参数 stage 格式不正确")
		}
		progress := req.Progress
		if progress < 0 {
			progress = 0
		}
		if progress > 100 {
			progress = 100
		}
		job, err := h.findJobDoc(c.Request.Context(), jobID)
		if err != nil {
			return nil, err
		}
		if job == nil || job.Status != "RUNNING" || job.DocID == nil {
			return nil, nil
		}
		if err := h.updateDocProgress(c.Request.Context(), *job.DocID, stage, progress); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

func (h *Handler) RetrievalLog(c *gin.Context) {
	httpx.Handle(c, func(c *gin.Context) (any, error) {
		uid, err := internalUserID(c)
		if err != nil {
			return nil, err
		}
		var req RetrievalLogReq
		if err := httpx.BindJSON(c, &req); err != nil {
			return nil, err
		}
		if err := h.insertRetrievalLog(c.Request.Context(), uid, &req); err != nil {
			return nil, err
		}
		return nil, nil
	})
}

var _ = errors.Is
