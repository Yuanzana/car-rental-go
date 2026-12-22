// Package migrations 内嵌数据库迁移脚本，供 cmd/migrate 与测试加载。
package migrations

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
)

//go:embed *.up.sql
var files embed.FS

// Migration 是一条已加载的迁移脚本，版本号来自文件名前缀（如 000001_baseline.up.sql → 1）。
type Migration struct {
	Version int64
	Name    string
	SQL     string
}

var fileNamePattern = regexp.MustCompile(`^(\d+)_([A-Za-z0-9_]+)\.up\.sql$`)

// Load 读取并校验内嵌迁移脚本，按版本号升序返回。
func Load() ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, err
	}
	items := make([]Migration, 0, len(entries))
	seen := make(map[int64]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		match := fileNamePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("迁移文件名版本号无效: %s", entry.Name())
		}
		if prev, dup := seen[version]; dup {
			return nil, fmt.Errorf("迁移版本号重复: %d (%s / %s)", version, prev, entry.Name())
		}
		raw, err := files.ReadFile(entry.Name())
		if err != nil {
			return nil, err
		}
		seen[version] = entry.Name()
		items = append(items, Migration{Version: version, Name: entry.Name(), SQL: string(raw)})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("未找到任何迁移脚本（*.up.sql）")
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Version < items[j].Version })
	return items, nil
}
