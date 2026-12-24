package query

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"
	"github.com/spf13/cast"

	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/base"
	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
)

const (
	aiAnalyzeTimeout = 8 * time.Minute
	aiMaxQueryOffset = 200
)

var (
	analyzeGuard   = ai.NewAnalyzeGuard()
	aiPingInterval = 10 * time.Second
	// collectAnalyzeInput is replaced in tests
	collectAnalyzeInput = base.CollectAnalyzeInput
)

// AIAnalyze
// @Tags         LOGSTORE
// @Summary	     用 AI 分析一条链路或一条报错的可能原因，或回答对分析结果的追问。逐行返回 JSON（view.AIEvent）
// @Param        id  path int               true "table id"
// @Param        req body view.ReqAIAnalyze true "params"
// @Produce      application/x-ndjson
// @Success      200 {object} view.AIEvent
// @Router       /api/v1/tables/{id}/ai-analyze [post]
func AIAnalyze(c *core.Context) {
	var req view.ReqAIAnalyze
	if err := c.Bind(&req); err != nil {
		c.JSONE(core.CodeErr, "invalid parameter: "+err.Error(), err)
		return
	}
	req.Value, req.Question = strings.TrimSpace(req.Value), strings.TrimSpace(req.Question)
	id := cast.ToInt(c.Param("id"))
	if id == 0 || (req.IsTrace && (req.Field == "" || req.Value == "")) || req.QueryOffset < 0 || req.QueryOffset > aiMaxQueryOffset {
		c.JSONE(core.CodeErr, "params error", nil)
		return
	}
	if utf8.RuneCountInString(req.Question) > view.AIQuestionMaxRunes {
		c.JSONE(core.CodeErr, fmt.Sprintf("问题最多 %d 个字", view.AIQuestionMaxRunes), nil)
		return
	}
	tableInfo, err := dbmodel.TableInfo(invoker.Db, id)
	if err != nil || tableInfo.ID == 0 || tableInfo.Database == nil {
		c.JSONE(core.CodeErr, "table not found", err)
		return
	}
	// 与 TableLogs 相同的权限：日志库的查看权限
	if err = checkTableView(c.Uid(), &tableInfo); err != nil {
		c.JSONE(1, "permission verification failed", err)
		return
	}
	if !ai.Enabled() {
		c.JSONE(core.CodeErr, "AI 未启用或配置不完整，请联系管理员", nil)
		return
	}
	// AI 会用当前用户的权限查询，结果不能给其他用户复用
	cacheKey := fmt.Sprintf("%d|%d|%q|%q|%q|%q|%t", c.Uid(), id, req.Anchor, req.Message, req.Field, req.Value, req.IsTrace)
	if !req.Refresh && req.Question == "" {
		if res, ok := analyzeGuard.Get(cacheKey); ok {
			res.Cached = true
			newAIStream(c).send(view.AIEvent{Type: view.AIEventResult, Result: &res})
			return
		}
	}
	if !analyzeGuard.Allow(c.Uid()) {
		c.JSONE(core.CodeErr, "分析次数过多，请过几分钟再试", nil)
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), aiAnalyzeTimeout)
	defer cancel()
	stream := newAIStream(c)
	defer stream.keepAlive()()
	fail := func(step, message string, err error) {
		if c.Request.Context().Err() != nil {
			// 用户已经关闭页面
			return
		}
		// 错误里可能带有模型地址，只写日志
		elog.Error("AIAnalyze", elog.String("step", step), elog.Int("tid", id), elog.FieldErr(err))
		stream.send(view.AIEvent{Type: view.AIEventError, Message: message})
	}

	var prepared *ai.Prepared
	if req.Question != "" {
		prepared = analyzeGuard.GetPrepared(cacheKey)
	}
	if prepared == nil {
		stream.send(view.AIEvent{Type: view.AIEventStage, Stage: view.AIStageCollect})
		input, err := collectAnalyzeInput(ctx, &tableInfo, req)
		if err != nil {
			fail("collect", "查询日志失败，详情见后端日志", err)
			return
		}
		if len(input.Logs) == 0 && len(input.Spans) == 0 {
			stream.send(view.AIEvent{Type: view.AIEventError, Message: "没有找到可以分析的日志或链路"})
			return
		}
		input.Background = agentBackground(&tableInfo)
		if prepared, err = ai.Prepare(input, econf.GetStringSlice("aiAnalyze.redactPatterns")); err != nil {
			fail("prepare", "AI 分析失败，详情见后端日志", err)
			return
		}
		analyzeGuard.PutPrepared(cacheKey, prepared)
	}
	// 数据即将发给模型，先留下记录
	recordAgentEvent(c.User(), dbmodel.OpnTablesAIAnalyze, map[string]interface{}{
		"tid": id, "anchor": req.Anchor, "field": req.Field, "value": req.Value, "question": req.Question,
	})

	session := agentSession(c.User(), userAccess(c.Uid()), nil)
	session.QueryOffset = req.QueryOffset
	session.OnStage = func(stage string) { stream.send(view.AIEvent{Type: view.AIEventStage, Stage: stage}) }
	session.OnStep = func(step view.AIStep) { stream.send(view.AIEvent{Type: view.AIEventStep, Step: &step}) }
	if req.Question != "" {
		answer, err := prepared.Ask(ctx, session, req.Question, req.Turns)
		if err != nil {
			fail("ask", "AI 回答失败，详情见后端日志", err)
			return
		}
		stream.send(view.AIEvent{Type: view.AIEventAnswer, Answer: &answer})
		return
	}
	res, err := prepared.Analyze(ctx, session)
	if err != nil {
		fail("analyze", "AI 分析失败，详情见后端日志", err)
		return
	}
	analyzeGuard.Put(cacheKey, res)
	stream.send(view.AIEvent{Type: view.AIEventResult, Result: &res})
}

func agentBackground(table *dbmodel.BaseTable) string {
	text := fmt.Sprintf("数据来自日志库 %s（library_id=%d）。服务器当前时间 %s。", table.Name, table.ID, time.Now().Format(time.RFC3339))
	if table.Desc != "" {
		text += "日志库说明：" + table.Desc
	}
	return text
}

// aiStream sends one JSON object per line. A proxy in front would close a connection that stays silent for a minute.
type aiStream struct {
	mu      sync.Mutex
	c       *core.Context
	started bool
}

func newAIStream(c *core.Context) *aiStream { return &aiStream{c: c} }

func (s *aiStream) send(event view.AIEvent) {
	raw, err := json.Marshal(event)
	if err != nil {
		elog.Error("AIAnalyze", elog.String("step", "stream"), elog.FieldErr(err))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		s.started = true
		header := s.c.Writer.Header()
		header.Set("Content-Type", "application/x-ndjson; charset=utf-8")
		header.Set("Cache-Control", "no-store")
		// nginx would collect the lines instead of passing them on
		header.Set("X-Accel-Buffering", "no")
		s.c.Writer.WriteHeader(http.StatusOK)
	}
	_, _ = s.c.Writer.Write(append(raw, '\n'))
	s.c.Writer.Flush()
}

// keepAlive sends pings until the returned function is called
func (s *aiStream) keepAlive() (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(aiPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-quit:
				return
			case <-ticker.C:
				s.send(view.AIEvent{Type: view.AIEventPing})
			}
		}
	}()
	// the writer must not be used after the handler returned
	return func() {
		close(quit)
		<-done
	}
}
