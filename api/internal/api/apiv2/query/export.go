package query

import (
	"strconv"

	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	dbmodel "github.com/clickvisual/clickvisual/api/internal/pkg/model/db"
	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service"
	"github.com/clickvisual/clickvisual/api/internal/service/event"
	"github.com/clickvisual/clickvisual/api/internal/service/logexport"
	"github.com/clickvisual/clickvisual/api/internal/service/permission"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
)

// Export godoc
// @Summary      导出结构化日志查询结果
// @Tags         QUERY
// @Accept       json
// @Router       /api/v2/query/export [post]
func Export(c *core.Context) {
	var req view.QueryExportRequest
	if err := c.Bind(&req); err != nil {
		c.JSONE(1, "invalid parameter: "+err.Error(), nil)
		return
	}
	format, err := logexport.ParseFormat(req.Format)
	if err != nil {
		c.JSONE(1, err.Error(), nil)
		return
	}
	ctx, tableInfo, err := buildRunContext(req.Tid)
	if err != nil {
		c.JSONE(1, err.Error(), nil)
		return
	}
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
	op, err := service.InstanceManager.Load(tableInfo.Database.Iid)
	if err != nil {
		c.JSONE(core.CodeErr, "clickhouse i/o timeout", err)
		return
	}
	req.Page, req.PageSize = 1, logexport.MaxRows
	result, err := runStructuredQueryWithFallback(c.Request.Context(), op, req.QueryRequestV2, ctx)
	if err != nil {
		if isRequestCanceled(err) {
			return
		}
		c.JSONE(core.CodeErr, err.Error(), err)
		return
	}
	if err = logexport.Send(c.Writer, format, result.Logs, ctx.RawJSONColumn, result.Count); err != nil {
		c.JSONE(core.CodeErr, "export failed: "+err.Error(), err)
		return
	}
	event.Event.InquiryCMDB(c.User(), dbmodel.OpnTablesLogsExport, map[string]interface{}{
		"param": req, "format": format, "rows": len(result.Logs), "total": result.Count,
	})
}
