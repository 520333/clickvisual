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
	"github.com/clickvisual/clickvisual/api/internal/service/event"
	"github.com/clickvisual/clickvisual/api/internal/service/logexport"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
)

// TableLogsExport
// @Tags         LOGSTORE
// @Summary	 	 日志导出
func TableLogsExport(c *core.Context) {
	id := cast.ToInt(c.Param("id"))
	if id == 0 {
		c.JSONE(core.CodeErr, "params error", nil)
		return
	}
	var req view.ReqLogsExport
	if err := c.Bind(&req); err != nil {
		c.JSONE(core.CodeErr, "invalid parameter: "+err.Error(), nil)
		return
	}
	format, err := logexport.ParseFormat(req.Format)
	if err != nil {
		c.JSONE(core.CodeErr, err.Error(), nil)
		return
	}
	tableInfo, err := db.TableInfo(invoker.Db, id)
	if err != nil || tableInfo.ID == 0 || tableInfo.Database == nil {
		c.JSONE(core.CodeErr, "log library not found", err)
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
		recordQueryFail(c, req, err.Error())
		c.JSONE(core.CodeErr, "permission verification failed", err)
		return
	}
	param := exportQuery(req)
	param.Tid = tableInfo.ID
	param.Table = tableInfo.Name
	param.Database = tableInfo.Database.Name
	param.TimeField = db.TimeFieldSecond
	param.TimeFieldType = tableInfo.TimeFieldType
	rawField := ""
	if tableInfo.CreateType == constx.TableCreateTypeExist {
		rawField = tableInfo.RawLogField
		if tableInfo.TimeField != "" {
			param.TimeField = tableInfo.TimeField
		}
	}
	op, err := service.InstanceManager.Load(tableInfo.Database.Iid)
	if err != nil {
		// the raw error may contain the DSN
		recordQueryFail(c, param, "datasource connection failed")
		c.JSONE(core.CodeErr, "clickhouse i/o timeout", err)
		return
	}
	param, err = op.Prepare(param, &tableInfo, false)
	if err != nil {
		recordQueryFail(c, param, err.Error())
		c.JSONE(core.CodeErr, "param prepare failed: "+err.Error(), err)
		return
	}
	res, err := op.GetLogs(param, tableInfo.ID)
	if err != nil {
		recordQueryFail(c, param, err.Error())
		c.JSONE(core.CodeErr, err.Error(), err)
		return
	}
	total, err := op.Count(param)
	if err != nil {
		recordQueryFail(c, param, err.Error())
		c.JSONE(core.CodeErr, err.Error(), err)
		return
	}
	if err = logexport.Send(c.Writer, format, res.Logs, rawField, total); err != nil {
		c.JSONE(core.CodeErr, "export failed: "+err.Error(), err)
		return
	}
	event.Event.InquiryCMDB(c.User(), db.OpnTablesLogsExport, map[string]interface{}{
		"param": param, "format": format, "rows": len(res.Logs), "total": total,
	})
}

// exportQuery exports a single page when one is given, otherwise everything up to the limit
func exportQuery(req view.ReqLogsExport) view.ReqQuery {
	param := view.ReqQuery{ST: req.ST, ET: req.ET, Query: req.Query, Filters: req.Filters, Page: req.Page, PageSize: req.PageSize}
	if param.Page == 0 || param.PageSize == 0 {
		param.Page, param.PageSize = 1, logexport.MaxRows
	}
	if param.PageSize > logexport.MaxRows {
		param.PageSize = logexport.MaxRows
	}
	return param
}
