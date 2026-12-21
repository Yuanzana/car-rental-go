package store

import (
	"errors"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func mysqlErr(number uint16, state string) error {
	var st [5]byte
	copy(st[:], state)
	return &mysql.MySQLError{Number: number, SQLState: st, Message: "test"}
}

func TestMySQLError_Classify(t *testing.T) {
	cases := []struct {
		name                string
		err                 error
		dup, tooLong, integ bool
	}{
		{"1062 duplicate", mysqlErr(1062, "23000"), true, false, false},
		{"1406 data too long", mysqlErr(1406, "22001"), false, true, false},
		{"1048 not null", mysqlErr(1048, "23000"), false, false, true},
		{"1451 fk", mysqlErr(1451, "23000"), false, false, true},
		{"1452 fk", mysqlErr(1452, "23000"), false, false, true},
		{"3819 check", mysqlErr(3819, "HY000"), false, false, true},
		{"sqlstate class 23", mysqlErr(9999, "23000"), false, false, true},
		{"unrelated mysql error", mysqlErr(1146, "42S02"), false, false, false},
		{"non-mysql error", errors.New("boom"), false, false, false},
		{"nil", nil, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsDuplicateKey(tc.err); got != tc.dup {
				t.Errorf("IsDuplicateKey = %v, want %v", got, tc.dup)
			}
			if got := IsDataTooLong(tc.err); got != tc.tooLong {
				t.Errorf("IsDataTooLong = %v, want %v", got, tc.tooLong)
			}
			if got := IsIntegrityViolation(tc.err); got != tc.integ {
				t.Errorf("IsIntegrityViolation = %v, want %v", got, tc.integ)
			}
		})
	}
}
