package pusher

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
)

var _ IPusher = (*WeChat)(nil)

type WeChat struct{}

type MentionedOption struct {
	userIdList []string
	mobileList []string
}

func NewEmptyOption() *MentionedOption {
	return &MentionedOption{[]string{}, []string{}}
}

func NewMentionAllOption() *MentionedOption {
	return &MentionedOption{[]string{"@all"}, []string{}}
}

func NewMentionMobileOption(mobileList ...string) *MentionedOption {
	return &MentionedOption{[]string{}, mobileList}
}

// Send ...
// oneTheLogs one of the logs, detail info
func (d *WeChat) Send(channel *db.AlarmChannel, msg *db.PushMsg) (err error) {
	// 默认markdown 可以制作格式。内容里的引号、反斜杠和换行需要转义，不能直接拼接
	data, err := json.Marshal(map[string]interface{}{
		"msgtype": "markdown",
		"markdown": map[string]interface{}{
			"content":               strings.ReplaceAll(msg.Text, "#####", ""),
			"mentioned_list":        nil,
			"mentioned_mobile_list": nil,
		},
	})
	if err != nil {
		return err
	}
	resp, err := http.Post(channel.Key, "application/json", bytes.NewReader(data))
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}
