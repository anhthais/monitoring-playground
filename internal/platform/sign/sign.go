// Package sign implements the merchant MAC scheme:
// hex(HMAC-SHA256(key, fields joined by "|")).
// key1 signs merchant requests, key2 signs callbacks to merchants.
package sign

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// MAC signs fields with key.
func MAC(key string, fields ...string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(strings.Join(fields, "|")))
	return hex.EncodeToString(m.Sum(nil))
}

// Verify compares in constant time and accepts upper- or lowercase hex.
func Verify(key, mac string, fields ...string) bool {
	return hmac.Equal([]byte(MAC(key, fields...)), []byte(strings.ToLower(mac)))
}

// CreateOrderFields lists the signed fields of a create-order request, in order.
func CreateOrderFields(appID, appTransID, appUser string, amount int64, description string) []string {
	return []string{appID, appTransID, appUser, strconv.FormatInt(amount, 10), description}
}

// QueryOrderFields lists the signed fields of a query-order request, in order.
func QueryOrderFields(appID, appTransID string) []string {
	return []string{appID, appTransID}
}
