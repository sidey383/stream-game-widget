package service

import (
	"errors"
	"testing"
)

// return_to приклеивается к SITE_BASE_URL и определяет, куда уедут свежие
// токены, поэтому всё, что браузер может истолковать как переход на чужой
// хост, должно отвергаться.
func TestValidateReturnTo(t *testing.T) {
	tests := []struct {
		name     string
		returnTo string
		wantErr  bool
	}{
		{name: "empty falls back to the default path", returnTo: ""},
		{name: "plain path", returnTo: "/dashboard"},
		{name: "path with query", returnTo: "/dashboard?tab=widgets"},
		{name: "absolute url", returnTo: "https://evil.tld", wantErr: true},
		{name: "protocol relative", returnTo: "//evil.tld", wantErr: true},
		{name: "backslash variant", returnTo: `/\evil.tld`, wantErr: true},
		{name: "bare host", returnTo: "evil.tld", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateReturnTo(tt.returnTo)
			if tt.wantErr && !errors.Is(err, ErrInvalidReturnTo) {
				t.Fatalf("got %v, want ErrInvalidReturnTo", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("got %v, want nil", err)
			}
		})
	}
}
