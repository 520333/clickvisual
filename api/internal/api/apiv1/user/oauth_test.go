package user

import (
	"encoding/base64"
	"testing"

	"github.com/gotomicro/cetus/pkg/kauth"
	"golang.org/x/oauth2"
)

func tokenWithIDToken(payload string) *oauth2.Token {
	idToken := "e30." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".sig"
	return (&oauth2.Token{}).WithExtra(map[string]interface{}{"id_token": idToken})
}

func TestResolveOauthId(t *testing.T) {
	cases := []struct {
		name  string
		info  kauth.BasicUserInfo
		token *oauth2.Token
		want  string
	}{
		{"provider id wins", kauth.BasicUserInfo{Id: "42", Email: "a@x.com"}, tokenWithIDToken(`{"sub":"s-1"}`), "42"},
		{"id_token sub", kauth.BasicUserInfo{Email: "a@x.com"}, tokenWithIDToken(`{"sub":"s-1"}`), "s-1"},
		{"email fallback without id_token", kauth.BasicUserInfo{Email: "a@x.com"}, &oauth2.Token{}, "a@x.com"},
		{"email fallback on bad id_token", kauth.BasicUserInfo{Email: "a@x.com"}, tokenWithIDToken(`not-json`), "a@x.com"},
		{"nothing available", kauth.BasicUserInfo{}, &oauth2.Token{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveOauthId(&tc.info, tc.token); got != tc.want {
				t.Fatalf("resolveOauthId() = %q, want %q", got, tc.want)
			}
		})
	}
}
