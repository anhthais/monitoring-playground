package mysqlx

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestIsDuplicateKey(t *testing.T) {
	dup := fmt.Errorf("insert: %w", &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"})
	if !IsDuplicateKey(dup) {
		t.Fatal("1062 must be a duplicate key")
	}
	if IsDuplicateKey(&mysql.MySQLError{Number: 1213}) || IsDuplicateKey(errors.New("x")) {
		t.Fatal("other errors are not duplicate keys")
	}
}
