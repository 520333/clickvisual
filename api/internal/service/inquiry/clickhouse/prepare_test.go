package clickhouse

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func TestPrepareBlankQuery(t *testing.T) {
	c := &ClickHouseX{}
	for in, want := range map[string]string{
		"":                    defaultCondition,
		"\n":                  defaultCondition,
		" \r\n\t ":            defaultCondition,
		"level='x'":           "level='x'",
		"level='x' -- note\n": "level='x' -- note\n", // the line break ends the comment
	} {
		got, err := c.Prepare(view.ReqQuery{Query: in, ST: 1, ET: 2}, nil, false)
		assert.NoError(t, err)
		assert.Equal(t, want, got.Query, "%q", in)
	}
	got, _ := c.Prepare(view.ReqQuery{Query: "\n", ST: 1, ET: 2, Filters: []string{"a=1"}}, nil, false)
	assert.Equal(t, defaultCondition+" and a=1", got.Query)
}
