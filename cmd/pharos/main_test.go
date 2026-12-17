package main

import (
	"regexp"
	"testing"
)

func TestResolveSetupToken(t *testing.T) {
	hexToken := regexp.MustCompile(`^[0-9a-f]{24}$`)

	t.Run("generates random token when unset", func(t *testing.T) {
		a, err := resolveSetupToken("", "")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := resolveSetupToken("  ", "")
		if !hexToken.MatchString(a) || !hexToken.MatchString(b) {
			t.Fatalf("want 24-hex tokens, got %q %q", a, b)
		}
		if a == b {
			t.Fatal("tokens should be random")
		}
	})

	t.Run("env wins over config", func(t *testing.T) {
		got, _ := resolveSetupToken(" from-env ", "from-cfg")
		if got != "from-env" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("config used when env empty", func(t *testing.T) {
		got, _ := resolveSetupToken("", "from-cfg")
		if got != "from-cfg" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("explicit opt-out", func(t *testing.T) {
		for _, v := range [][2]string{{"disabled", ""}, {"", "DISABLED"}, {" Disabled ", "x"}} {
			got, err := resolveSetupToken(v[0], v[1])
			if err != nil || got != "" {
				t.Fatalf("resolveSetupToken(%q,%q) = %q, %v; want empty", v[0], v[1], got, err)
			}
		}
	})
}
