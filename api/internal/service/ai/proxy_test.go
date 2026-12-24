package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func TestParseProxyURL(t *testing.T) {
	for _, in := range []string{"http://proxy:7890", "https://u:p@proxy:443", " socks5://10.0.0.1:1080 "} {
		if _, err := parseProxyURL(in); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	for _, in := range []string{"proxy:7890", "10.0.0.1:7890", "ftp://proxy:1", "http://", "http://u:hunter2%@proxy:1"} {
		if _, err := parseProxyURL(in); err == nil {
			t.Errorf("%q should be refused", in)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("password in the error: %v", err)
		}
	}
}

func TestMergeProxyURL(t *testing.T) {
	const saved = "http://u:hunter2@proxy:7890"
	masked := maskProxyURL(saved)
	if strings.Contains(masked, "hunter2") {
		t.Fatal(masked)
	}
	for in, want := range map[string]string{
		"":                       "",
		masked:                   saved,
		"http://u:new@proxy:1":   "http://u:new@proxy:1",
		"socks5://u:xxxxx@new:2": "socks5://u:hunter2@new:2",
	} {
		if got, err := mergeProxyURL(in, saved); err != nil || got != want {
			t.Errorf("%q = %q %v, want %q", in, got, err, want)
		}
	}
	if _, err := mergeProxyURL("http://other:xxxxx@proxy:1", saved); err == nil {
		t.Error("a masked password of another user cannot be restored")
	}
}

// the proxy answers itself, the target host does not exist
func newTestProxy(t *testing.T, calls *int) string {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.URL.String() != "http://model.invalid/v1/chat/completions" {
			t.Errorf("proxied url = %s", r.URL)
		}
		if r.Header.Get("Proxy-Authorization") == "" {
			t.Error("proxy credentials are missing")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	t.Cleanup(proxy.Close)
	return strings.Replace(proxy.URL, "http://", "http://u:hunter2@", 1)
}

func TestSettingWithProxy(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ai.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old := invoker.Db
	invoker.Db = db
	t.Cleanup(func() {
		invoker.Db = old
		if conn, errConn := db.DB(); errConn == nil {
			_ = conn.Close()
		}
	})
	// a table and a row left by the previous version
	if err = db.AutoMigrate(&dbmodel.AISetting{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("ALTER TABLE cv_ai_setting DROP COLUMN proxy_url_encrypted").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO cv_ai_setting (id, enabled, base_url, api_key_encrypted, model, timeout_seconds, dtime) VALUES (1, 1, 'http://model.invalid', 'old-key', 'm', 5, 0)").Error; err != nil {
		t.Fatal(err)
	}
	if res, errGet := GetSetting(); errGet != nil || !res.Enabled || res.ProxyURL != "" {
		t.Fatalf("%+v %v", res, errGet)
	}

	calls := 0
	proxyURL := newTestProxy(t, &calls)
	req := view.ReqUpdateAISetting{Enabled: true, BaseURL: "http://model.invalid", Model: "m", ProxyURL: &proxyURL}
	res, err := UpdateSetting(1, req)
	if err != nil || !res.HasAPIKey || res.ProxyURL == "" || strings.Contains(res.ProxyURL, "hunter2") {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err = TestSetting(); err != nil {
		t.Fatal(err)
	}
	if out, errText := CompleteText(context.Background(), []Message{{Role: "user", Content: "x"}}, CompletionOptions{}); errText != nil || out != "OK" {
		t.Fatalf("%q %v", out, errText)
	}
	if calls != 2 {
		t.Fatalf("proxy was used %d times, want 2", calls)
	}

	// an older page does not send the field: keep it
	req.ProxyURL = nil
	if res, err = UpdateSetting(1, req); err != nil || res.ProxyURL == "" {
		t.Fatalf("%+v %v", res, err)
	}
	// clearing the proxy and switching off must really be saved
	empty := ""
	if _, err = UpdateSetting(1, view.ReqUpdateAISetting{Model: "m", ProxyURL: &empty}); err != nil {
		t.Fatal(err)
	}
	if res, err = GetSetting(); err != nil || res.Enabled || res.ProxyURL != "" || res.BaseURL != "" || !res.HasAPIKey {
		t.Fatalf("%+v %v", res, err)
	}
	if Enabled() {
		t.Fatal("ai should be off")
	}
}

func TestFirstSettingIsCreated(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ai.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	old := invoker.Db
	invoker.Db = db
	t.Cleanup(func() {
		invoker.Db = old
		if conn, errConn := db.DB(); errConn == nil {
			_ = conn.Close()
		}
	})
	res, err := UpdateSetting(7, view.ReqUpdateAISetting{Enabled: true, Model: "m", APIKey: "k"})
	if err != nil || !res.Enabled || !res.HasAPIKey || res.DefaultTemperature != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}
