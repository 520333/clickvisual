package query

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"

	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/base"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
	"github.com/clickvisual/clickvisual/api/internal/service/alarm/pusher"
)

const (
	alarmAnalyzeCooldown = 30 * time.Minute
	alarmAnalyzePerHour  = 10
	alarmAnalyzeParallel = 2
	alarmAnalyzeTimeout  = 6 * time.Minute

	alarmConclusionRunes = 500
	alarmItemRunes       = 200
	alarmItems           = 3
)

var (
	alarmLimiter = newAlarmLimiter()
	alarmSlots   = make(chan struct{}, alarmAnalyzeParallel)
	alarmUser    = &core.User{Username: "alarm-ai"}
	// sendAlarmAnalysis is replaced in tests
	sendAlarmAnalysis = pusher.ExecuteAnalysis

	alarmScopeFields = []string{"_pod_name_", "hostname", "_container_name_", "container_name"}
)

func init() {
	service.AlarmAnalyzer = func(in service.AlarmAnalysis) {
		if !alarmLevelEnabled(in.Alarm.LevelName()) || !ai.Enabled() || in.Table.Database == nil {
			return
		}
		if !alarmLimiter.allow(fmt.Sprintf("%d:%d", in.Alarm.ID, in.Filter.ID), in.FiredAt) {
			elog.Info("alarm analysis skipped", elog.Int("alarmId", in.Alarm.ID), elog.String("reason", "limit"))
			return
		}
		go func() {
			defer func() {
				if r := recover(); r != nil {
					elog.Error("alarm analysis", elog.Int("alarmId", in.Alarm.ID), elog.Any("panic", r))
				}
			}()
			alarmSlots <- struct{}{}
			defer func() { <-alarmSlots }()
			if err := analyzeAlarm(in); err != nil {
				elog.Error("alarm analysis", elog.Int("alarmId", in.Alarm.ID), elog.FieldErr(err))
			}
		}()
	}
}

func alarmLevelEnabled(level string) bool {
	for _, item := range econf.GetStringSlice("aiAnalyze.alarmLevels") {
		if strings.EqualFold(strings.TrimSpace(item), level) {
			return true
		}
	}
	return false
}

func analyzeAlarm(in service.AlarmAnalysis) error {
	ctx, cancel := context.WithTimeout(context.Background(), alarmAnalyzeTimeout)
	defer cancel()
	var input ai.AnalyzeInput
	if req, ok := alarmRequest(in); ok {
		var err error
		if input, err = collectAnalyzeInput(ctx, &in.Table, req); err != nil {
			// the model can still query on its own
			elog.Warn("alarm analysis", elog.String("step", "collect"), elog.FieldErr(err))
		}
	}
	input.Background = alarmBackground(in)
	prepared, err := ai.Prepare(input, econf.GetStringSlice("aiAnalyze.redactPatterns"))
	if err != nil {
		return err
	}
	metadata := map[string]interface{}{"tid": in.Table.ID, "alarmId": in.Alarm.ID, "alarm": in.Alarm.Name}
	recordAgentEvent(alarmUser, dbmodel.OpnTablesAIAnalyze, metadata)
	res, err := prepared.Analyze(ctx, agentSession(alarmUser, singleAccess(in.Table.ID), map[string]interface{}{"alarmId": in.Alarm.ID}))
	if err != nil {
		return err
	}
	if len(input.Logs) == 0 && len(input.Spans) == 0 && len(res.Evidence) == 0 {
		return errors.New("no data to base a conclusion on, nothing was sent")
	}
	title := fmt.Sprintf("【%s】【AI 初步分析】%s", in.Alarm.LevelName(), in.Alarm.Name)
	return sendAlarmAnalysis(in.Alarm.ChannelIds, title, alarmLines(in, res))
}

// alarmRequest describes the log that matched the alarm, aggregations have none
func alarmRequest(in service.AlarmAnalysis) (view.ReqAIAnalyze, bool) {
	var log map[string]interface{}
	decoder := json.NewDecoder(strings.NewReader(in.Log))
	decoder.UseNumber()
	if in.Filter.Mode != 0 || decoder.Decode(&log) != nil {
		return view.ReqAIAnalyze{}, false
	}
	req := view.ReqAIAnalyze{Anchor: ai.LogTime(log), Message: ai.LogMessage(log)}
	if req.Anchor == "" {
		return req, false
	}
	conf := base.LoadTraceConfig()
	for _, field := range conf.Fields {
		value, _ := log[field].(string)
		if value = strings.TrimSpace(value); value == "" || containsString(conf.IgnoreValues, value) {
			continue
		}
		req.Field, req.Value, req.IsTrace = field, value, true
		return req, true
	}
	for _, field := range alarmScopeFields {
		if value, _ := log[field].(string); value != "" {
			req.Field, req.Value = field, value
			break
		}
	}
	return req, true
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

func alarmBackground(in service.AlarmAnalysis) string {
	text := agentBackground(&in.Table) +
		fmt.Sprintf("\n这是一条刚触发的告警，触发时间 %s，统计间隔 %s。\n告警名称：%s\n", in.FiredAt.Format(time.RFC3339), in.Alarm.GetInterval(), in.Alarm.Name)
	if in.Alarm.Desc != "" {
		text += "告警描述：" + in.Alarm.Desc + "\n"
	}
	return text + "结论会发到告警群，请尽量简短，把最可能的原因放在最前面。\n触发条件：" + in.Filter.When
}

var alarmConfidence = map[string]string{"high": "较大", "medium": "一般", "low": "较小"}

func alarmLines(in service.AlarmAnalysis, res view.RespAIAnalyze) []string {
	lines := []string{
		"【告警名称】: " + in.Alarm.Name,
		fmt.Sprintf("【可能原因】: %s（把握%s）", plainText(res.Conclusion, alarmConclusionRunes), alarmConfidence[res.Confidence]),
	}
	add := func(title string, items []string) {
		if len(items) > alarmItems {
			items = items[:alarmItems]
		}
		for i, item := range items {
			if i == 0 {
				lines = append(lines, "【"+title+"】:")
			}
			lines = append(lines, fmt.Sprintf("%d. %s", i+1, plainText(item, alarmItemRunes)))
		}
	}
	reasons := make([]string, 0, len(res.Evidence))
	for _, evidence := range res.Evidence {
		if evidence.Reason != "" {
			reasons = append(reasons, evidence.Reason)
		}
	}
	add("依据", reasons)
	add("建议", res.Suggestions)
	return append(lines, "以上由 AI 生成，仅供参考，请以实际日志为准。")
}

var plainReplacer = strings.NewReplacer("<", "＜", ">", "＞", "@", "＠", "](", "] (", "`", "'", "\r", " ", "\n", " ")

// plainText keeps text of the model, which can repeat text from logs, from mentioning people or adding links
func plainText(s string, max int) string {
	s = plainReplacer.Replace(strings.TrimSpace(s))
	if runes := []rune(s); len(runes) > max {
		s = string(runes[:max]) + "…"
	}
	return s
}

// alarmLimitState keeps a flapping or a large incident from costing too much and flooding the channels.
// It lives in memory, so every replica counts on its own.
type alarmLimitState struct {
	mu   sync.Mutex
	last map[string]time.Time
	runs []time.Time
}

func newAlarmLimiter() *alarmLimitState { return &alarmLimitState{last: map[string]time.Time{}} }

func (l *alarmLimitState) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, at := range l.last {
		if now.Sub(at) >= alarmAnalyzeCooldown {
			delete(l.last, k)
		}
	}
	recent := make([]time.Time, 0, alarmAnalyzePerHour)
	for _, at := range l.runs {
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}
	l.runs = recent
	if _, ok := l.last[key]; ok || len(l.runs) >= alarmAnalyzePerHour {
		return false
	}
	l.last[key], l.runs = now, append(l.runs, now)
	return true
}
