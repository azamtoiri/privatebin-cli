package base58

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestVectors(t *testing.T) {
	// Vectors from the Bitcoin Core base58 test suite.
	cases := []struct{ hex, enc string }{
		{"", ""},
		{"61", "2g"},
		{"626262", "a3gV"},
		{"636363", "aPEr"},
		{"73696d706c792061206c6f6e6720737472696e67", "2cFupjhnEsSn59qHXstmK2ffpLv2"},
		{"00eb15231dfceb60925886b67d065299925915aeb172c06647", "1NS17iag9jJgTHD1VXjvLCEnZuQ3rJDE9L"},
		{"516b6fcd0f", "ABnLTmg"},
		{"bf4f89001e670274dd", "3SEo3LWLoPntC"},
		{"572e4794", "3EFU7m"},
		{"ecac89cad93923c02321", "EJDM8drfXA6uyA"},
		{"10c8511e", "Rt5zm"},
		{"00000000000000000000", "1111111111"},
	}
	for _, c := range cases {
		b, _ := hex.DecodeString(c.hex)
		if got := Encode(b); got != c.enc {
			t.Errorf("Encode(%s) = %q, want %q", c.hex, got, c.enc)
		}
		dec, ok := Decode(c.enc)
		if !ok || !bytes.Equal(dec, b) {
			t.Errorf("Decode(%q) = %x, %v; want %s", c.enc, dec, ok, c.hex)
		}
	}
}

func TestDecodeInvalid(t *testing.T) {
	if _, ok := Decode("0OIl"); ok {
		t.Fatal("expected invalid")
	}
}
