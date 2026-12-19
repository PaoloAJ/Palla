package secret

import (
	"regexp"
	"testing"
)

func TestHashPasswordFormat(t *testing.T) {
	re := regexp.MustCompile(`^\$argon2id\$v=19\$m=19456,t=2,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$`)
	a, err := HashPassword("hunter22")
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString(a) {
		t.Fatalf("unexpected format: %s", a)
	}
	b, err := HashPassword("hunter22")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two hashes of the same password are identical")
	}
}

func TestCheckPassword(t *testing.T) {
	h, err := HashPassword("hunter22")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "hunter22") {
		t.Error("right password rejected")
	}
	if CheckPassword(h, "hunter23") {
		t.Error("wrong password accepted")
	}
	if CheckPassword(h, "") {
		t.Error("empty password accepted")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=19456,t=2,p=1$!!$!!", "$argon2i$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAA", "$argon2id$v=19$m=x,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAA"} {
		if CheckPassword(bad, "hunter22") {
			t.Errorf("malformed %q accepted", bad)
		}
	}
}
