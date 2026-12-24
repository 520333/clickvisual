package user

import (
	"strings"

	"github.com/gotomicro/cetus/pkg/kauth"
	"github.com/gotomicro/ego/core/econf"

	"github.com/clickvisual/clickvisual/api/internal/pkg/component/core"
)

// LoginMethods
// @Tags         USER
// @Summary	     登录页可用的第三方登录方式，免登录，只返回类型
// @Success      200 {object} core.Res{data=[]string}
// @Router       /api/admin/login-methods [get]
func LoginMethods(c *core.Context) {
	var infos []kauth.OAuthInfo
	_ = econf.UnmarshalKey("auth.tps", &infos)
	c.JSONOK(loginMethods(infos))
}

// loginMethods 只保留能用的方式：默认配置里启用了 Keycloak 但没有填 clientId，这种不显示
func loginMethods(infos []kauth.OAuthInfo) []string {
	enabled := map[string]bool{}
	for _, info := range infos {
		if info.Enable && strings.TrimSpace(info.ClientId) != "" {
			enabled[info.Typ] = true
		}
	}
	res := make([]string, 0, len(enabled))
	for _, typ := range []string{"generic_oauth", "gitlab", "github", "google"} {
		if enabled[typ] {
			res = append(res, typ)
		}
	}
	return res
}
