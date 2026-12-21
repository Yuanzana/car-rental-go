package public

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// regions.json 与 Java 资源目录中的同名文件内容一致（同一生成脚本产出）。
//
//go:embed regions.json
var regionsJSON []byte

const (
	expectedProvinceCount = 34
	expectedCityCount     = 346
)

// regions 是启动时一次性解析的只读内存数据；运行期不访问数据库。
var regions []Region

// LoadRegions 解析内嵌的 regions.json 并校验条目数（省级 34、市级 346）。
// 解析或校验失败时返回错误，由 main 记录后阻止进程启动（异常文案"无法加载省市地区数据"）。
func LoadRegions() error {
	list, err := parseRegions(regionsJSON)
	if err != nil {
		return fmt.Errorf("无法加载省市地区数据: %w", err)
	}
	regions = list
	return nil
}

func parseRegions(data []byte) ([]Region, error) {
	var list []Region
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	if len(list) != expectedProvinceCount {
		return nil, fmt.Errorf("省级条目数 %d，期望 %d", len(list), expectedProvinceCount)
	}
	cities := 0
	for i := range list {
		if len(list[i].Cities) == 0 {
			return nil, fmt.Errorf("省级地区 %s 没有城市条目", list[i].Code)
		}
		cities += len(list[i].Cities)
	}
	if cities != expectedCityCount {
		return nil, fmt.Errorf("市级条目数 %d，期望 %d", cities, expectedCityCount)
	}
	return list, nil
}

// Regions 返回已加载的省市数据（只读，调用方不得修改切片元素）。
func Regions() []Region { return regions }
