package permission

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
	"github.com/clickvisual/clickvisual/api/internal/service/permission/pmsplugin"
)

func TestCasbinItemsWithoutDomain(t *testing.T) {
	req := view.ReqPermission{UserId: 4, ObjectType: pmsplugin.PrefixInstance, ObjectIdx: "3", SubResource: pmsplugin.Log}
	got, err := getCasbinItemsFromReqPermission(&req)
	assert.NoError(t, err)
	assert.Equal(t, "*", got.ReqDom)
	assert.NotEmpty(t, got.ReqSub)
	assert.NotEmpty(t, got.ReqObj)
	req.DomainType, req.DomainId = pmsplugin.PrefixTable, "5"
	got, err = getCasbinItemsFromReqPermission(&req)
	assert.NoError(t, err)
	assert.Equal(t, "BaseTable__5", got.ReqDom)
}
