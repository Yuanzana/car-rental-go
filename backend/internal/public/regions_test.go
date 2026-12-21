package public

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRegions_Load(t *testing.T) {
	if err := LoadRegions(); err != nil {
		t.Fatalf("LoadRegions: %v", err)
	}
	list := Regions()
	if len(list) != 34 {
		t.Fatalf("province count = %d, want 34", len(list))
	}
	cities := 0
	for i, p := range list {
		if p.Code == "" || p.Name == "" || p.ShortName == "" {
			t.Errorf("province %d has empty fields: %+v", i, p)
		}
		if len(p.Cities) == 0 {
			t.Errorf("province %s has no cities", p.Code)
		}
		for _, c := range p.Cities {
			if c.Code == "" || c.Name == "" || c.ShortName == "" {
				t.Errorf("province %s has empty city fields: %+v", p.Code, c)
			}
		}
		cities += len(p.Cities)
	}
	if cities != 346 {
		t.Fatalf("city count = %d, want 346", cities)
	}

	first := list[0]
	if first.Code != "110000" || first.Name != "北京市" || first.ShortName != "北京" ||
		len(first.Cities) != 1 || first.Cities[0].Code != "110100" || first.Cities[0].Name != "北京市" {
		t.Errorf("unexpected first province: %+v", first)
	}
	last := list[len(list)-1]
	if last.Code != "820000" || last.Name != "澳门特别行政区" || len(last.Cities) != 1 {
		t.Errorf("unexpected last province: %+v", last)
	}

	// 键名与字段顺序必须符合契约：code → name → shortName → cities（city: code → name → shortName）
	raw, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"code":"110000","name":"北京市","shortName":"北京","cities":[{"code":"110100","name":"北京市","shortName":"北京"}]}`
	if string(raw) != want {
		t.Errorf("first region json = %s, want %s", raw, want)
	}
}

func TestParseRegions_Errors(t *testing.T) {
	if _, err := parseRegions([]byte("not json")); err == nil {
		t.Fatal("invalid JSON should fail")
	}
	if _, err := parseRegions([]byte("[]")); err == nil {
		t.Fatal("empty list should fail province count check")
	}
	list := make([]Region, 34)
	for i := range list {
		list[i] = Region{Code: "x", Name: "x", ShortName: "x", Cities: []RegionCity{{Code: "c", Name: "c", ShortName: "c"}}}
	}
	list[0].Cities = nil
	data, _ := json.Marshal(list)
	if _, err := parseRegions(data); err == nil || !strings.Contains(err.Error(), "没有城市") {
		t.Fatalf("province without cities error = %v", err)
	}
	list[0].Cities = list[1].Cities
	data, _ = json.Marshal(list)
	if _, err := parseRegions(data); err == nil || !strings.Contains(err.Error(), "市级条目数") {
		t.Fatalf("city count mismatch error = %v", err)
	}
}
