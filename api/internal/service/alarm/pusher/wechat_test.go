package pusher

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
)

func TestWeChatEscapesText(t *testing.T) {
	text := "say \"hi\"\npath C:\\logs <font color=red>x</font>"
	var body struct {
		Msgtype  string
		Markdown struct{ Content string }
	}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
	}))
	if err := (&WeChat{}).Send(&db.AlarmChannel{Key: srv.URL}, &db.PushMsg{Text: text}); err != nil {
		t.Fatal(err)
	}
	if body.Msgtype != "markdown" || body.Markdown.Content != text {
		t.Fatalf("body = %+v", body)
	}
	srv.Close()
	if err := (&WeChat{}).Send(&db.AlarmChannel{Key: srv.URL}, &db.PushMsg{Text: text}); err == nil {
		t.Fatal("an unreachable server must be an error")
	}
}
