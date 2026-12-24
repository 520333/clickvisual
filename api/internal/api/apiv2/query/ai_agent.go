package query

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/ego-component/egorm"

	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/base"
	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/ai"
	"github.com/clickvisual/clickvisual/api/internal/service/event"
	"github.com/clickvisual/clickvisual/api/internal/service/mcp"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
	"github.com/clickvisual/clickvisual/api/internal/service/skywalking"
)

// userAccess is the id of a logged in user, who can read what the log page shows as well
type userAccess int

// checkTableView is replaced in tests
var checkTableView = func(uid int, table *dbmodel.BaseTable) error {
	return permission.Manager.CheckNormalPermission(view.ReqPermission{
		UserId:      uid,
		ObjectType:  pmsplugin.PrefixInstance,
		ObjectIdx:   strconv.Itoa(table.Database.Iid),
		SubResource: pmsplugin.Log,
		Acts:        []string{pmsplugin.ActView},
		DomainType:  pmsplugin.PrefixTable,
		DomainId:    strconv.Itoa(table.ID),
	})
}

func (a userAccess) Allowed(tableID int) (bool, error) {
	table, err := dbmodel.TableInfo(invoker.Db, tableID)
	if err != nil {
		return false, err
	}
	return table.ID != 0 && table.Database != nil && checkTableView(int(a), &table) == nil, nil
}

func (a userAccess) TableIDs() ([]int, error) {
	tables, err := dbmodel.TableList(invoker.Db, egorm.Conds{})
	if err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(tables))
	for _, table := range tables {
		if table.Database != nil && checkTableView(int(a), table) == nil {
			ids = append(ids, table.ID)
		}
	}
	return ids, nil
}

// singleAccess is the id of the only log library an analysis may read
type singleAccess int

func (a singleAccess) Allowed(tableID int) (bool, error) { return tableID == int(a), nil }

func (a singleAccess) TableIDs() ([]int, error) { return []int{int(a)}, nil }

var agentMetricsTool = mcp.Tool{
	Name:        "get_service_metrics",
	Description: "查询 SkyWalking 中一个服务在某个时间前后 5 分钟与之前 1 小时的指标：响应时间、成功率、调用量；给出实例时还有 CPU、堆内存和 GC。",
	InputSchema: mcpSchema([]string{"service", "time"}, mcpObject{
		"service":  mcpProperty("string", "SkyWalking 中的服务名，与链路步骤里的服务名一致"),
		"instance": mcpProperty("string", "服务实例名，可不传"),
		"endpoint": mcpProperty("string", "接口名，可不传"),
		"time":     mcpProperty("string", "时间，如 2026-01-02T15:04:05+08:00"),
	}),
}

func (m *mcpCall) serviceMetrics(raw json.RawMessage) (interface{}, error) {
	var args struct {
		Service  string  `json:"service"`
		Instance string  `json:"instance"`
		Endpoint string  `json:"endpoint"`
		Time     mcpText `json:"time"`
	}
	if err := mcpDecode(raw, &args); err != nil {
		return nil, err
	}
	if args.Service == "" {
		return nil, mcpErrorf("service 不能为空")
	}
	at, err := mcpParseTime("time", args.Time, dbmodel.TimeFieldTypeDT)
	if err != nil {
		return nil, err
	}
	metrics, err := skywalking.QueryServiceMetrics(m.ctx, base.LoadSkywalkingConfig(), args.Service, args.Instance, args.Endpoint, at)
	if err != nil {
		return nil, err
	}
	if len(metrics.Items) == 0 {
		return nil, mcpErrorf("SkyWalking 中没有服务 %s 在这段时间的指标，请检查服务名和时间", args.Service)
	}
	return mcpObject{"service": args.Service, "note": ai.MetricsLegend, "metrics": m.clean("", ai.MetricsText(metrics))}, nil
}

// agentSession gives the model the read-only tools within the given access.
// Every query is recorded in the event center in the name of the user.
func agentSession(user *core.User, access libraryAccess, extra map[string]interface{}) ai.Session {
	tools := make([]ai.Tool, 0, len(mcpTools)+1)
	add := func(tool mcp.Tool) {
		tools = append(tools, ai.Tool{Name: tool.Name, Description: tool.Description, Parameters: tool.InputSchema})
	}
	for _, tool := range mcpTools {
		add(tool)
	}
	if base.LoadSkywalkingConfig().Enabled() {
		add(agentMetricsTool)
	}
	return ai.Session{
		Tools: tools,
		RunTool: func(ctx context.Context, name string, arguments json.RawMessage) (string, bool) {
			ctx, cancel := context.WithTimeout(ctx, mcpToolTimeout)
			defer cancel()
			call := &mcpCall{ctx: ctx, access: access, maxBytes: ai.AgentResultBytes, agent: true}
			started := time.Now()
			text, err := call.run(name, arguments)
			metadata := map[string]interface{}{
				"ai": true, "tool": name, "arguments": string(arguments), "tid": call.request.Tid,
				"count": call.count, "costMs": time.Since(started).Milliseconds(),
			}
			for key, value := range extra {
				metadata[key] = value
			}
			operation := dbmodel.OpnTablesLogsQuery
			if err != nil {
				operation = dbmodel.OpnTablesLogsQueryFail
				text = mcpErrorText(ctx, name, err)
				metadata["error"] = text
			}
			recordAgentEvent(user, operation, metadata)
			return text, err != nil
		},
	}
}

// recordAgentEvent is replaced in tests
var recordAgentEvent = func(user *core.User, operation string, metadata map[string]interface{}) {
	event.Event.InquiryCMDB(user, operation, metadata)
}
