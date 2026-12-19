package secret

import (
	"bytes"
	"errors"
	"testing"
)

var key = bytes.Repeat([]byte{7}, 32)

func TestRoundTrip(t *testing.T) {
	ct, err := Encrypt(key, []byte("refresh-token"))
	if err != nil {
		t.Fatal(err)
	}
	pt, err := Decrypt(key, ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != "refresh-token" {
		t.Errorf("got %q", pt)
	}
	if bytes.Contains(ct, []byte("refresh-token")) {
		t.Error("ciphertext contains plaintext")
	}
}

func TestNonceUnique(t *testing.T) {
	a, _ := Encrypt(key, []byte("same"))
	b, _ := Encrypt(key, []byte("same"))
	if bytes.Equal(a, b) {
		t.Error("two encryptions of the same plaintext are identical")
	}
}

func TestTamperFails(t *testing.T) {
	ct, _ := Encrypt(key, []byte("data"))
	ct[len(ct)-1] ^= 0x01
	if _, err := Decrypt(key, ct); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestWrongKeyFails(t *testing.T) {
	ct, _ := Encrypt(key, []byte("data"))
	other := bytes.Repeat([]byte{8}, 32)
	if _, err := Decrypt(other, ct); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestShortCiphertext(t *testing.T) {
	if _, err := Decrypt(key, []byte{1, 2, 3, 4, 5}); !errors.Is(err, ErrDecrypt) {
		t.Errorf("err = %v, want ErrDecrypt", err)
	}
}

func TestBadKeyLengthErrors(t *testing.T) {
	bad := bytes.Repeat([]byte{7}, 31)
	if _, err := Encrypt(bad, []byte("x")); err == nil {
		t.Error("Encrypt accepted a 31-byte key")
	}
	ct, _ := Encrypt(key, []byte("x"))
	if _, err := Decrypt(bad, ct); err == nil {
		t.Error("Decrypt accepted a 31-byte key")
	}
}

func TestEmptyPlaintext(t *testing.T) {
	ct, err := Encrypt(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := Decrypt(key, ct)
	if err != nil || len(pt) != 0 {
		t.Errorf("Decrypt = %q, %v; want empty, nil", pt, err)
	}
}
