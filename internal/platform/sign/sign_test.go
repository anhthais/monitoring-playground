package sign

import "testing"

func TestMACMatchesOpenSSLVectors(t *testing.T) {
	tests := []struct {
		name   string
		fields []string
		want   string
	}{
		{"create order", CreateOrderFields("1001", "260101_abc", "u1", 50000, "coffee"),
			"068f4429cff9cdec421201902654b1dfb87307f57599284b4edf4f644fae696f"},
		{"query order", QueryOrderFields("1001", "260101_abc"),
			"3e4e2d2e8219753ebdc3e6caed7562151397d2e43b6a6e30b09586d05b31a0dd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MAC("k1-test", tt.fields...); got != tt.want {
				t.Fatalf("MAC = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestVerify(t *testing.T) {
	fields := CreateOrderFields("1001", "260101_abc", "u1", 50000, "coffee")
	good := "068F4429CFF9CDEC421201902654B1DFB87307F57599284B4EDF4F644FAE696F"
	if !Verify("k1-test", good, fields...) {
		t.Fatal("uppercase hex of a valid MAC must verify")
	}
	if Verify("other-key", good, fields...) {
		t.Fatal("wrong key must not verify")
	}
	tampered := CreateOrderFields("1001", "260101_abc", "u1", 50001, "coffee")
	if Verify("k1-test", good, tampered...) {
		t.Fatal("tampered amount must not verify")
	}
}
