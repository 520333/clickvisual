package router

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gotomicro/ego/core/econf"
	"github.com/gotomicro/ego/server/egin"

	"github.com/clickvisual/clickvisual/api/internal/api/agent"
	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/initialize"
	"github.com/clickvisual/clickvisual/api/internal/api/apiv1/user"
	"github.com/clickvisual/clickvisual/api/internal/api/apiv2/alert"
	"github.com/clickvisual/clickvisual/api/internal/api/apiv2/base"
	queryv2 "github.com/clickvisual/clickvisual/api/internal/api/apiv2/query"
	"github.com/clickvisual/clickvisual/api/internal/invoker"
	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
	"github.com/clickvisual/clickvisual/api/internal/pkg/utils"
	"github.com/clickvisual/clickvisual/api/internal/router/middlewares"
	"github.com/clickvisual/clickvisual/api/internal/ui/v2dist"
)

func GetServerRouter() *egin.Component {
	_, appSubUrl, err := utils.ParseAppUrlAndSubUrl(econf.GetString("app.rootURL"))
	if err != nil {
		panic(err.Error())
	}
	serveFromSubPath := econf.GetBool("app.serveFromSubPath")
	r := invoker.Gin
	r.Use(invoker.Session)
	r.NoRoute(egin.Gzip(egin.DefaultCompression, egin.WithGzipExcludedExtensions([]string{"", ".html"})), core.Handle(func(c *core.Context) {
		prefix := "/api/"
		if serveFromSubPath {
			prefix = appSubUrl + prefix
		}
		if strings.HasPrefix(c.Request.URL.Path, prefix) {
			c.JSONE(http.StatusNotFound, "", nil)
			return
		}
		serveStatic(c, strings.Replace(c.Request.URL.Path, appSubUrl, "", 1), r.HTTPEmbedFs())
	}))
	apiPrefix := ""
	if serveFromSubPath {
		apiPrefix = appSubUrl
	}
	g := r.Group(apiPrefix)
	r.Group(apiPrefix).GET("/api/share/:s-code", middlewares.AuthChecker(), core.Handle(base.ShortURLRedirect))

	v1Open := g.Group("/api/v1")
	{
		v1Open.POST("/install", core.Handle(initialize.Install))
		v1Open.GET("/install", core.Handle(initialize.IsInstall))
		v1Open.POST("/prometheus/alerts", core.Handle(alert.Webhook))
	}
	admin := g.Group("/api/admin")
	{
		admin.GET("/login/:oauth", core.Handle(user.Oauth)) // non-authentication api
		admin.GET("/login-methods", core.Handle(user.LoginMethods))
		admin.POST("/users/login", core.Handle(user.Login))
	}
	v2Open := g.Group("/api/v2")
	{
		v2Open.POST("/query/token/run", core.Handle(queryv2.TokenRun))
	}

	mcpRoutes(g)

	v1(g)
	v2(g)

	return r
}

// mcpRoutes checks the query token itself, there is no login session
func mcpRoutes(g *gin.RouterGroup) {
	g.POST("/api/mcp", core.Handle(queryv2.MCP))
	g.GET("/api/mcp", core.Handle(queryv2.MCPMethodNotAllowed))
	g.DELETE("/api/mcp", core.Handle(queryv2.MCPMethodNotAllowed))
}

func GetAgentRouter() *egin.Component {
	g := egin.Load("server.http").Build()
	k8sAgent := agent.NewAgent()
	g.GET("/api/v1/search", core.Handle(k8sAgent.Search))
	g.GET("/api/v1/charts", core.Handle(k8sAgent.Charts))
	return g
}

// serveStatic lets browsers keep scripts and styles, but never the pages that name them: a kept
// page would go on loading the scripts of an old version after an update.
func serveStatic(c *core.Context, file string, files http.FileSystem) {
	ext := path.Ext(file)
	cacheable := ext != "" && ext != ".html"
	if isV2Asset(file) {
		if cacheable {
			// falls back to the page for unknown files, which resets this
			setCacheHeader(c)
		} else {
			c.Header("Cache-Control", "no-cache")
		}
		v2dist.Serve(c, file)
		return
	}
	if cacheable {
		// a file of another version is missing only until the next update
		f, err := files.Open(file)
		if err == nil {
			_ = f.Close()
		}
		cacheable = err == nil
	}
	if cacheable {
		setCacheHeader(c)
	} else {
		c.Header("Cache-Control", "no-cache")
	}
	c.FileFromFS(file, files)
}

func setCacheHeader(c *core.Context) {
	maxAge := econf.GetInt("server.http.maxAge")
	if maxAge == 0 {
		maxAge = 31536000
	}
	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAge))
}

func isV2Asset(path string) bool {
	if path == "/v2" || path == "/share" {
		return true
	}
	return strings.HasPrefix(path, "/v2/") || strings.HasPrefix(path, "/share/")
}
