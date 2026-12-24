package base

import (
	"strconv"

	"github.com/spf13/cast"

	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	"github.com/clickvisual/clickvisual/api/internal/pkg/constx"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
)

// logsContextGetter 只有 ClickHouse 数据源实现了上下文查询
type logsContextGetter interface {
	GetLogsContext(param view.ReqQuery, tid int, req view.ReqLogsContext) (view.RespLogsContext, error)
}

// TableLogsContext
// @Tags         LOGSTORE
// @Summary	     查询某条日志前后的上下文日志
// @Param        id     path  int    true  "table id"
// @Param        anchor query string true  "定位时间，取日志的 _time_nanosecond_ 或 _time_second_"
// @Param        field  query string false "限定字段，如 hostname"
// @Param        value  query string false "限定字段的值"
// @Param        before query int    false "向前行数（含定位行），默认 50，最大 500"
// @Param        after  query int    false "向后行数，默认 50，最大 500"
// @Param        window query int    false "单侧时间窗口（秒），默认 3600，最大 86400"
// @Success      200 {object} core.Res{data=view.RespLogsContext}
// @Router       /api/v1/tables/{id}/logs/context [get]
func TableLogsContext(c *core.Context) {
	var req view.ReqLogsContext
	if err := c.Bind(&req); err != nil {
		c.JSONE(core.CodeErr, "invalid parameter: "+err.Error(), err)
		return
	}
	id := cast.ToInt(c.Param("id"))
	if id == 0 {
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

	param := view.ReqQuery{
		Tid:           tableInfo.ID,
		Database:      tableInfo.Database.Name,
		Table:         tableInfo.Name,
		TimeField:     db.TimeFieldSecond,
		TimeFieldType: tableInfo.TimeFieldType,
	}
	if tableInfo.CreateType == constx.TableCreateTypeExist && tableInfo.TimeField != "" {
		param.TimeField = tableInfo.TimeField
	}
	if param.Database == "" || param.Table == "" {
		c.JSONE(core.CodeErr, "db and table are required fields", nil)
		return
	}

	op, err := service.InstanceManager.Load(tableInfo.Database.Iid)
	if err != nil {
		c.JSONE(core.CodeErr, "clickhouse i/o timeout", err)
		return
	}
	getter, ok := op.(logsContextGetter)
	if !ok {
		c.JSONE(core.CodeErr, "the datasource of this log library does not support log context", nil)
		return
	}
	res, err := getter.GetLogsContext(param, tableInfo.ID, req)
	if err != nil {
		c.JSONE(core.CodeErr, err.Error(), err)
		return
	}
	c.JSONOK(res)
}
