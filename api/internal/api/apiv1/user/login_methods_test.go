package user

import (
	"reflect"
	"testing"

	"github.com/gotomicro/cetus/pkg/kauth"
)

func TestLoginMethods(t *testing.T) {
	got := loginMethods([]kauth.OAuthInfo{
		{Typ: "github", Enable: true, ClientId: "a"},
		{Typ: "gitlab", Enable: false, ClientId: "a"},
		{Typ: "google", Enable: true},
		{Typ: "generic_oauth", Enable: true, ClientId: "a"},
		{Typ: "unknown", Enable: true, ClientId: "a"},
	})
	if want := []string{"generic_oauth", "github"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got = loginMethods(nil); got == nil || len(got) != 0 {
		t.Fatalf("an empty list is expected, got %#v", got)
	}
}
