package daterange

import (
	"database/sql/driver"
	"encoding/json"
	"testing"
	"time"
)

func mustParse(t *testing.T, s string) Date {
	t.Helper()
	d, err := Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return d
}

func TestDate_Basic(t *testing.T) {
	d := mustParse(t, "2026-12-20")
	if d.String() != "2026-12-20" {
		t.Fatalf("String = %q", d.String())
	}
	if got := d.AddDays(12).String(); got != "2027-01-01" {
		t.Fatalf("AddDays(12) = %q", got)
	}
	if got := d.AddDays(-20).String(); got != "2026-11-30" {
		t.Fatalf("AddDays(-20) = %q", got)
	}
	if !d.Before(mustParse(t, "2026-12-21")) || d.Before(d) {
		t.Fatal("Before mismatch")
	}
	if !mustParse(t, "2026-12-21").IsAfter(d) || d.IsAfter(d) {
		t.Fatal("IsAfter mismatch")
	}
	if !d.Equal(mustParse(t, "2026-12-20")) || d.Equal(mustParse(t, "2026-12-21")) {
		t.Fatal("Equal mismatch")
	}

	b, err := json.Marshal(d)
	if err != nil || string(b) != `"2026-12-20"` {
		t.Fatalf("MarshalJSON = %s err=%v", b, err)
	}
	var back Date
	if err := json.Unmarshal(b, &back); err != nil || !back.Equal(d) {
		t.Fatalf("UnmarshalJSON = %v err=%v", back, err)
	}

	// Scan / Value
	var scanned Date
	if err := scanned.Scan(time.Date(2026, 12, 20, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))); err != nil || !scanned.Equal(d) {
		t.Fatalf("Scan(time.Time) = %v err=%v", scanned, err)
	}
	var scanned2 Date
	if err := scanned2.Scan([]byte("2026-12-20")); err != nil || !scanned2.Equal(d) {
		t.Fatalf("Scan([]byte) = %v err=%v", scanned2, err)
	}
	var scanned3 Date
	if err := scanned3.Scan("2026-12-20"); err != nil || !scanned3.Equal(d) {
		t.Fatalf("Scan(string) = %v err=%v", scanned3, err)
	}
	var val driver.Value
	val, err = d.Value()
	if err != nil || val != "2026-12-20" {
		t.Fatalf("Value = %v err=%v", val, err)
	}
}

func TestDate_ParseErrors(t *testing.T) {
	bad := []string{"", "2026-1-2", "2026/12/20", "2026-13-01", "2026-02-30", "2026-12-20 10:00:00", "abc", "2026-00-10"}
	for _, s := range bad {
		if _, err := Parse(s); err == nil {
			t.Errorf("Parse(%q) should fail", s)
		}
	}
}

func TestDate_Today(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	got := Today(loc)
	now := time.Now().In(loc)
	if got.String() != now.Format("2006-01-02") {
		t.Fatalf("Today = %s, want %s", got.String(), now.Format("2006-01-02"))
	}
}

func TestOccupancyEnd(t *testing.T) {
	d := mustParse(t, "2026-12-20")
	d2 := mustParse(t, "2026-12-22")
	cases := []struct {
		name       string
		start, end *Date
		want       *Date
	}{
		{"same day -> end+1", &d, &d, ptr(mustParse(t, "2026-12-21"))},
		{"different days unchanged", &d, &d2, &d2},
		{"both nil", nil, nil, nil},
		{"start only", &d, nil, nil},
		{"end only", nil, &d, &d},
		{"end before start unchanged", &d2, &d, &d},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := OccupancyEnd(tc.start, tc.end)
			if (got == nil) != (tc.want == nil) {
				t.Fatalf("OccupancyEnd = %v, want %v", got, tc.want)
			}
			if got != nil && !got.Equal(*tc.want) {
				t.Fatalf("OccupancyEnd = %s, want %s", got, tc.want)
			}
		})
	}
}

func ptr(d Date) *Date { return &d }
