package httpx

// PageResult 对应 Java PageResult<T>：records 必须初始化为非 nil 切片，空页输出 []。
type PageResult[T any] struct {
	Records []T   `json:"records"`
	Total   int64 `json:"total"`
	Page    int64 `json:"page"`
	Size    int64 `json:"size"`
}
