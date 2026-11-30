package auth

import (
	"strings"
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if ok, rehash := VerifyPassword("alice", "correct horse battery staple", hash); !ok || rehash {
		t.Fatalf("verify: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := VerifyPassword("alice", "wrong", hash); ok {
		t.Fatal("wrong password accepted")
	}
}

func TestLegacyPasswordMigration(t *testing.T) {
	legacy := LegacyHash("alice", "secret")
	if ok, rehash := VerifyPassword("alice", "secret", legacy); !ok || !rehash {
		t.Fatalf("legacy verify: ok=%v rehash=%v", ok, rehash)
	}
	if ok, _ := VerifyPassword("alice", "wrong", legacy); ok {
		t.Fatal("wrong legacy password accepted")
	}
}

func TestRandomStringsAndTokens(t *testing.T) {
	first, second := NewToken(), NewToken()
	if len(first) != 64 || first == second {
		t.Fatalf("tokens: %q %q", first, second)
	}
	value := RandomString(64)
	if len(value) != 64 {
		t.Fatalf("random string length: %d", len(value))
	}
	for i := range value {
		if !strings.ContainsRune(tokenAlphabet, rune(value[i])) {
			t.Fatalf("unexpected character %q", value[i])
		}
	}
	if _, err := HashPassword(strings.Repeat("x", MaxPasswordBytes+1)); err == nil {
		t.Fatal("expected password length error")
	}
}
