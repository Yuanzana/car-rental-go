package auth

import (
	"strings"
	"testing"
)

func TestExceedsBcryptLimit(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"72 ascii", strings.Repeat("a", 72), false},
		{"73 ascii", strings.Repeat("a", 73), true},
		{"24 hanzi = 72 bytes", strings.Repeat("密", 24), false},
		{"24 hanzi + 2 ascii = 74 bytes", strings.Repeat("密", 24) + "a1", true},
		{"24 hanzi + 3 ascii = 75 bytes", strings.Repeat("密", 24) + "Aa1", true},
		{"empty", "", false},
	}
	for _, tc := range cases {
		if got := ExceedsBcryptLimit(tc.raw); got != tc.want {
			t.Errorf("%s: ExceedsBcryptLimit = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("RentCar2026")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$2a$10$") {
		t.Fatalf("hash should use $2a$ and cost 10, got %q", hash)
	}
	if !CheckPassword(hash, "RentCar2026") {
		t.Fatal("correct password should match")
	}
	if CheckPassword(hash, "RentCar2027") {
		t.Fatal("wrong password should not match")
	}
	if CheckPassword(PlaceholderPassword, "anything") {
		t.Fatal("placeholder must never match")
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("over-limit password should fail to hash")
	}
}
