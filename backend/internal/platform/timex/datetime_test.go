package timex

import (
	"encoding/json"
	"testing"
	"time"
)

func TestLocalDateTime_JSONAndScan(t *testing.T) {
	dt := LocalDateTime(time.Date(2026, 12, 18, 21, 30, 5, 0, time.Local))
	b, err := json.Marshal(dt)
	if err != nil || string(b) != `"2026-12-18T21:30:05"` {
		t.Fatalf("MarshalJSON = %s err=%v", b, err)
	}
	var back LocalDateTime
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if back.String() != "2026-12-18T21:30:05" {
		t.Fatalf("UnmarshalJSON = %q", back.String())
	}

	var scanned LocalDateTime
	if err := scanned.Scan(time.Date(2026, 12, 18, 21, 30, 5, 0, time.Local)); err != nil || scanned.String() != "2026-12-18T21:30:05" {
		t.Fatalf("Scan(time.Time) = %q err=%v", scanned.String(), err)
	}
	var scanned2 LocalDateTime
	if err := scanned2.Scan([]byte("2026-12-18 21:30:05")); err != nil || scanned2.String() != "2026-12-18T21:30:05" {
		t.Fatalf("Scan([]byte) = %q err=%v", scanned2.String(), err)
	}
	var scanned3 LocalDateTime
	if err := scanned3.Scan("2026-12-18T21:30:05"); err != nil || scanned3.String() != "2026-12-18T21:30:05" {
		t.Fatalf("Scan(string) = %q err=%v", scanned3.String(), err)
	}
	var scanned4 LocalDateTime
	if err := scanned4.Scan("not-a-time"); err == nil {
		t.Fatal("Scan invalid string should fail")
	}
	val, err := dt.Value()
	if err != nil || val != "2026-12-18 21:30:05" {
		t.Fatalf("Value = %v err=%v", val, err)
	}
	if err := json.Unmarshal([]byte(`"bad"`), &back); err == nil {
		t.Fatal("UnmarshalJSON invalid should fail")
	}
}
