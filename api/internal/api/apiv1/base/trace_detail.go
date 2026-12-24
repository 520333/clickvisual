package base

import (
	"strconv"
	"strings"
	"time"

	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/core/elog"
	"github.com/spf13/cast"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/inquiry/clickhouse"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
	"github.com/clickvisual/clickvisual/api/internal/service/skywalking"
)

// TraceDetail
// @Tags         LOGSTORE
// @Summary	     从 SkyWalking 查询一条链路的调用详情
// @Param        id      path  int    true  "table id"
// @Param        traceId query string true  "trace id"
// @Param        anchor  query string false "日志的 _time_nanosecond_ 或 _time_second_"
// @Success      200 {object} core.Res{data=view.RespTraceDetail}
// @Router       /api/v1/tables/{id}/trace [get]
func TraceDetail(c *core.Context) {
	var req view.ReqTraceDetail
	if err := c.Bind(&req); err != nil {
		c.JSONE(core.CodeErr, "invalid parameter: "+err.Error(), err)
		return
	}
	id := cast.ToInt(c.Param("id"))
	traceId := strings.TrimSpace(req.TraceId)
	if id == 0 || traceId == "" {
		c.JSONE(core.CodeErr, "params error", nil)
		return
	}
	tableInfo, err := db.TableInfo(invoker.Db, id)
	if err != nil {
		c.JSONE(core.CodeErr, "table not found", err)
		return
	}
	// 与 TableLogs 相同的权限：日志库的查看权限
	if err = permission.Manager.CheckNormalPermission(view.ReqPermission{
		UserId:      c.Uid(),
		ObjectType:  pmsplugin.PrefixInstance,
		ObjectIdx:   strconv.Itoa(tableInfo.Database.Iid),
		SubResource: pmsplugin.Log,
		Acts:        []string{pmsplugin.ActView},
		DomainType:  pmsplugin.PrefixTable,
		DomainId:    strconv.Itoa(tableInfo.ID),
	}); err != nil {
		c.JSONE(1, "permission verification failed", err)
		return
	}
	conf := loadSkywalkingConfig()
	if !conf.Enabled() {
		c.JSONE(core.CodeErr, "skywalking oap address is not configured", nil)
		return
	}
	at, err := clickhouse.ParseContextAnchor(req.Anchor, tableInfo.TimeFieldType)
	if err != nil {
		at = time.Now()
	}
	spans, err := skywalking.QueryTrace(c.Request.Context(), conf, traceId, at)
	if err != nil {
		// 错误里可能带有 OAP 内网地址，只写日志不返回给前端
		elog.Error("TraceDetail", elog.String("traceId", traceId), elog.FieldErr(err))
		c.JSONE(core.CodeErr, "failed to query the trace from skywalking, see the server log for details", nil)
		return
	}
	c.JSONOK(view.RespTraceDetail{Spans: spans})
}

func loadSkywalkingConfig() skywalking.Config {
	return skywalking.Config{
		OapURL:   econf.GetString("trace.skywalkingOapUrl"),
		Username: econf.GetString("trace.skywalkingOapUsername"),
		Password: econf.GetString("trace.skywalkingOapPassword"),
	}
}
