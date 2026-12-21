package internalapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/shopspring/decimal"

	"car-rental-go/backend/internal/car"
	"car-rental-go/backend/internal/platform/decimalx"
)

type dbTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func qOf(tx *sqlx.Tx, db *sqlx.DB) dbTX {
	if tx != nil {
		return tx
	}
	return db
}

// ---------- 车辆工具 ----------

func buildAvailableWhere(q *car.CarQuery) (string, []any) {
	parts := []string{"c.deleted = 0 AND c.status = 1 AND c.audit_status = 1"}
	args := make([]any, 0, 12)
	add := func(cond string, arg any) {
		parts = append(parts, cond)
		args = append(args, arg)
	}
	if q.CityCode != "" {
		add("c.city_code = ?", q.CityCode)
	}
	if q.Category != nil {
		add("c.category = ?", *q.Category)
	}
	if q.BrandID != nil {
		add("c.brand_id = ?", *q.BrandID)
	}
	if q.Gearbox != nil {
		add("c.gearbox = ?", *q.Gearbox)
	}
	if q.Energy != nil {
		add("c.energy = ?", *q.Energy)
	}
	if q.MinPrice != nil {
		add("c.day_price >= ?", *q.MinPrice)
	}
	if q.MaxPrice != nil {
		add("c.day_price <= ?", *q.MaxPrice)
	}
	if q.Seats != nil {
		add("c.seat_num >= ?", *q.Seats)
	}
	if q.Keyword != "" {
		add("c.title LIKE CONCAT('%', ?, '%')", q.Keyword)
	}
	if q.StartDate != nil && q.EndDate != nil {
		add(`NOT EXISTS (SELECT 1 FROM car_calendar cc WHERE cc.car_id = c.id
			AND cc.biz_date >= ? AND cc.biz_date < ? AND cc.status <> 0)`, *q.StartDate)
		args = append(args, *q.EndDate)
	}
	return strings.Join(parts, " AND "), args
}

func (h *Handler) queryCarsAvailable(ctx context.Context, q *car.CarQuery) ([]CarAvailableItem, int64, error) {
	where, args := buildAvailableWhere(q)
	var total int64
	if err := h.db.GetContext(ctx, &total, `SELECT COUNT(*) FROM car c WHERE `+where, args...); err != nil {
		return nil, 0, err
	}
	// 扫描中间结构：可空列用 sql.Null*，输出时再转为指针（对应 Java Map 的 non_null）。
	type row struct {
		ID       int64           `db:"id"`
		Title    string          `db:"title"`
		DayPrice decimal.Decimal `db:"dayPrice"`
		SeatNum  sql.NullInt64   `db:"seatNum"`
		Category sql.NullInt64   `db:"category"`
		Gearbox  sql.NullInt64   `db:"gearbox"`
		Energy   sql.NullInt64   `db:"energy"`
		Tags     sql.NullString  `db:"tags"`
		CoverImg sql.NullString  `db:"coverImg"`
	}
	rows := make([]row, 0)
	err := h.db.SelectContext(ctx, &rows, `
		SELECT c.id, c.title, c.day_price AS dayPrice, c.seat_num AS seatNum,
		       c.category, c.gearbox, c.energy, c.tags, c.cover_img AS coverImg
		  FROM car c WHERE `+where+` ORDER BY c.rent_count DESC, c.id DESC LIMIT 51`, args...)
	if err != nil {
		return nil, 0, err
	}
	out := make([]CarAvailableItem, 0, len(rows))
	for _, r := range rows {
		item := CarAvailableItem{ID: r.ID, Title: r.Title, DayPrice: decimalx.Fixed2{Decimal: r.DayPrice}}
		if r.SeatNum.Valid {
			v := int(r.SeatNum.Int64)
			item.SeatNum = &v
		}
		if r.Category.Valid {
			v := int(r.Category.Int64)
			item.Category = &v
		}
		if r.Gearbox.Valid {
			v := int(r.Gearbox.Int64)
			item.Gearbox = &v
		}
		if r.Energy.Valid {
			v := int(r.Energy.Int64)
			item.Energy = &v
		}
		if r.Tags.Valid {
			v := r.Tags.String
			item.Tags = &v
		}
		if r.CoverImg.Valid {
			v := r.CoverImg.String
			item.CoverImg = &v
		}
		out = append(out, item)
	}
	return out, total, nil
}

// ---------- 知识库内部接口 ----------

func (h *Handler) queryKBChunks(ctx context.Context, ids []int64, docID *int64, level string) ([]KBChunkItem, error) {
	conds := []string{"1 = 1"}
	args := make([]any, 0, 8)
	if len(ids) > 0 {
		conds = append(conds, "c.id IN ("+placeholders(len(ids))+")")
		for _, id := range ids {
			args = append(args, id)
		}
		// 按 ids 取块用于检索（元数据补全 / 父块扩展）：只有已入库文档参与检索（19 §7.2）。
		conds = append(conds, "d.stage = 'INDEXED'")
	} else {
		if docID != nil {
			conds = append(conds, "c.doc_id = ?")
			args = append(args, *docID)
		} else {
			conds = append(conds, "d.status IN (0, 1)")
			if level == "" {
				level = "CHILD"
			}
		}
	}
	if level != "" {
		conds = append(conds, "c.level = ?")
		args = append(args, level)
	}
	rows := make([]kbChunkRow, 0)
	err := h.db.SelectContext(ctx, &rows, `
		SELECT c.id AS chunk_id, c.doc_id, c.chunk_index, c.level, c.parent_id, c.content,
		       c.section_path, c.page_no, c.content_hash,
		       d.title, d.version, d.category, d.effective_from, d.effective_to
		  FROM ai_kb_chunk c JOIN ai_kb_doc d ON d.id = c.doc_id
		 WHERE `+strings.Join(conds, " AND ")+`
		 ORDER BY c.doc_id ASC, c.chunk_index ASC`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]KBChunkItem, 0, len(rows))
	for _, r := range rows {
		item := KBChunkItem{
			ChunkID:    r.ChunkID,
			DocID:      r.DocID,
			ChunkIndex: r.ChunkIndex,
			Level:      r.Level,
			Content:    r.Content,
			Title:      r.Title,
			Version:    r.Version,
		}
		if r.ParentID.Valid {
			v := r.ParentID.Int64
			item.ParentID = &v
		}
		if r.SectionPath.Valid {
			v := r.SectionPath.String
			item.SectionPath = &v
		}
		if r.PageNo.Valid {
			v := int(r.PageNo.Int64)
			item.PageNo = &v
		}
		if r.Category.Valid {
			v := r.Category.String
			item.Category = &v
		}
		if r.EffectiveFrom.Valid {
			v := r.EffectiveFrom.Time.Format("2006-01-02")
			item.EffectiveFrom = &v
		}
		if r.EffectiveTo.Valid {
			v := r.EffectiveTo.Time.Format("2006-01-02")
			item.EffectiveTo = &v
		}
		if r.ContentHash.Valid {
			v := r.ContentHash.String
			item.ContentHash = &v
		}
		out = append(out, item)
	}
	return out, nil
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

func (h *Handler) findKBDoc(ctx context.Context, tx *sqlx.Tx, id int64, forUpdate bool) (*kbDocFull, error) {
	query := `SELECT id, title, category, file_url, file_type, file_name, format, content, chunk_count,
	                 version, status, stage, progress, embed_error, revision, effective_from, effective_to,
	                 content_hash, embedding_model, chunker_version, parser_version, uploader_id, last_job_id,
	                 create_time, update_time
	            FROM ai_kb_doc WHERE id = ?`
	if forUpdate {
		query += ` FOR UPDATE`
	}
	var doc kbDocFull
	err := qOf(tx, h.db).GetContext(ctx, &doc, query, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func (h *Handler) existingChunks(ctx context.Context, tx *sqlx.Tx, docID int64) ([]kbExistingChunk, error) {
	rows := make([]kbExistingChunk, 0)
	err := qOf(tx, h.db).SelectContext(ctx, &rows,
		`SELECT id, level, content_hash FROM ai_kb_chunk WHERE doc_id = ? ORDER BY id ASC`, docID)
	return rows, err
}

type chunkWrite struct {
	ChunkIndex  int
	Level       string
	ParentID    *int64
	SectionPath *string
	PageNo      *int
	Content     string
	TokenCount  int
	ContentHash string
}

func (h *Handler) insertChunk(ctx context.Context, tx *sqlx.Tx, docID int64, c chunkWrite) (int64, error) {
	var sectionPath, pageNo, parentID any
	if c.SectionPath != nil {
		sectionPath = *c.SectionPath
	}
	if c.PageNo != nil {
		pageNo = *c.PageNo
	}
	if c.ParentID != nil {
		parentID = *c.ParentID
	}
	var hash any
	if c.ContentHash != "" {
		hash = c.ContentHash
	}
	res, err := qOf(tx, h.db).ExecContext(ctx, `
		INSERT INTO ai_kb_chunk(doc_id, chunk_index, level, parent_id, section_path, page_no,
		    content, token_count, content_hash, create_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())`,
		docID, c.ChunkIndex, c.Level, parentID, sectionPath, pageNo, c.Content, c.TokenCount, hash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (h *Handler) updateChunk(ctx context.Context, tx *sqlx.Tx, id int64, c chunkWrite) error {
	var sectionPath, pageNo, parentID, hash any
	if c.SectionPath != nil {
		sectionPath = *c.SectionPath
	}
	if c.PageNo != nil {
		pageNo = *c.PageNo
	}
	if c.ParentID != nil {
		parentID = *c.ParentID
	}
	if c.ContentHash != "" {
		hash = c.ContentHash
	}
	_, err := qOf(tx, h.db).ExecContext(ctx, `
		UPDATE ai_kb_chunk SET chunk_index = ?, level = ?, parent_id = ?, section_path = ?, page_no = ?,
		       content = ?, token_count = ?, content_hash = ? WHERE id = ?`,
		c.ChunkIndex, c.Level, parentID, sectionPath, pageNo, c.Content, c.TokenCount, hash, id)
	return err
}

func (h *Handler) setChunkParent(ctx context.Context, tx *sqlx.Tx, id, parentID int64) error {
	_, err := qOf(tx, h.db).ExecContext(ctx,
		`UPDATE ai_kb_chunk SET parent_id = ? WHERE id = ?`, parentID, id)
	return err
}

func (h *Handler) deleteChunksExcept(ctx context.Context, tx *sqlx.Tx, docID int64, keepIDs []int64) error {
	if len(keepIDs) == 0 {
		_, err := qOf(tx, h.db).ExecContext(ctx, `DELETE FROM ai_kb_chunk WHERE doc_id = ?`, docID)
		return err
	}
	args := make([]any, 0, len(keepIDs)+1)
	args = append(args, docID)
	for _, id := range keepIDs {
		args = append(args, id)
	}
	_, err := qOf(tx, h.db).ExecContext(ctx,
		`DELETE FROM ai_kb_chunk WHERE doc_id = ? AND id NOT IN (`+placeholders(len(keepIDs))+`)`, args...)
	return err
}

func (h *Handler) updateKBDocAfterChunks(ctx context.Context, tx *sqlx.Tx, docID int64, chunkCount int,
	contentHash string, embeddingModel, chunkerVersion, parserVersion *string) error {
	sets := []string{"chunk_count = ?", "content_hash = ?", "update_time = NOW()"}
	args := []any{chunkCount, contentHash}
	if embeddingModel != nil && *embeddingModel != "" {
		sets = append(sets, "embedding_model = ?")
		args = append(args, *embeddingModel)
	}
	if chunkerVersion != nil && *chunkerVersion != "" {
		sets = append(sets, "chunker_version = ?")
		args = append(args, *chunkerVersion)
	}
	if parserVersion != nil && *parserVersion != "" {
		sets = append(sets, "parser_version = ?")
		args = append(args, *parserVersion)
	}
	args = append(args, docID)
	_, err := qOf(tx, h.db).ExecContext(ctx,
		`UPDATE ai_kb_doc SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	return err
}

func (h *Handler) findJobDoc(ctx context.Context, jobID int64) (*kbJobRow, error) {
	var job kbJobRow
	err := h.db.GetContext(ctx, &job,
		`SELECT id, doc_id, status FROM ai_kb_index_job WHERE id = ?`, jobID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (h *Handler) updateDocProgress(ctx context.Context, docID int64, stage string, progress int) error {
	_, err := h.db.ExecContext(ctx,
		`UPDATE ai_kb_doc SET stage = ?, progress = ?, update_time = NOW() WHERE id = ?`,
		stage, progress, docID)
	return err
}

func (h *Handler) insertRetrievalLog(ctx context.Context, userID int64, req *RetrievalLogReq) error {
	raw := func(v json.RawMessage) any {
		t := strings.TrimSpace(string(v))
		if t == "" || t == "null" {
			return nil
		}
		return t
	}
	var grounded any
	if req.Grounded != nil {
		if *req.Grounded {
			grounded = 1
		} else {
			grounded = 0
		}
	}
	var promptTokens, completionTokens any
	if req.PromptTokens != nil {
		promptTokens = *req.PromptTokens
	}
	if req.CompletionTokens != nil {
		completionTokens = *req.CompletionTokens
	}
	webFallback := 0
	if req.WebFallback {
		webFallback = 1
	}
	_, err := h.db.ExecContext(ctx, `
		INSERT INTO ai_retrieval_log(session_id, request_id, user_id, question, rewritten_queries, rewrites,
		    hits, kept_chunk_ids, web_fallback, web_sources, grounded, timings, prompt_tokens,
		    completion_tokens, latency_ms, create_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())`,
		nullableString(req.SessionID), nullableString(req.RequestID), userID, req.Question,
		raw(req.RewrittenQueries), req.Rewrites, raw(req.Hits), raw(req.KeptChunkIDs), webFallback,
		raw(req.WebSources), grounded, raw(req.Timings), promptTokens, completionTokens, req.LatencyMs)
	return err
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
