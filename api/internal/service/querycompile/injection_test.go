package querycompile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

var injectionContext = CompileContext{TableName: "`default`.`logs`", TimeField: "_time_second_", RawJSONColumn: "_raw_log_"}

// stripLiterals removes quoted strings and identifiers the way ClickHouse reads them, what is left is code
func stripLiterals(t *testing.T, sql string) string {
	t.Helper()
	var out strings.Builder
	quote := byte(0)
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
		case c == '\'' || c == '`' || c == '"':
			quote = c
		default:
			out.WriteByte(c)
		}
	}
	require.Zero(t, quote, "unterminated literal: %s", sql)
	return out.String()
}

func compileOne(field view.QueryFieldRef, op view.QueryOperator, value, valueTo interface{}) (string, error) {
	sql, _, err := Compile(view.QueryRequestV2{Tid: 1, ST: 1, ET: 2, Conditions: []view.QueryConditionV2{
		{Field: field, Operator: op, Value: value, ValueTo: valueTo},
	}}, injectionContext)
	return sql, err
}

func TestCompileKeepsInputInsideLiterals(t *testing.T) {
	for _, payload := range []string{
		`INJECTED`,
		`' OR INJECTED --`,
		`\' OR INJECTED --`,
		`\\' OR INJECTED --`,
		"` OR INJECTED --",
		"\\` OR INJECTED --",
		"\\\\` OR INJECTED --",
		`" OR INJECTED --`,
		`\" ' OR INJECTED --`,
		`INJECTED\`,
	} {
		column := view.QueryFieldRef{Source: view.QueryFieldSourceColumn, Path: "app", ValueType: view.QueryValueTypeString}
		rawLog := view.QueryFieldRef{Source: view.QueryFieldSourceColumn, Path: "_raw_log_", ValueType: view.QueryValueTypeString}
		for _, field := range []view.QueryFieldRef{column, rawLog} {
			for _, op := range []view.QueryOperator{view.QueryOperatorEQ, view.QueryOperatorNEQ, view.QueryOperatorContains, view.QueryOperatorNotContains, view.QueryOperatorGT} {
				sql, err := compileOne(field, op, payload, nil)
				require.NoError(t, err)
				assert.NotContains(t, stripLiterals(t, sql), "INJECTED", sql)
			}
			sql, err := compileOne(field, view.QueryOperatorIn, []interface{}{payload, "x"}, nil)
			require.NoError(t, err)
			assert.NotContains(t, stripLiterals(t, sql), "INJECTED", sql)
			sql, err = compileOne(field, view.QueryOperatorBetween, payload, payload)
			require.NoError(t, err)
			assert.NotContains(t, stripLiterals(t, sql), "INJECTED", sql)
		}
		for _, field := range []view.QueryFieldRef{
			{Source: view.QueryFieldSourceColumn, Path: payload},
			{Source: view.QueryFieldSourceColumn, Path: "app", IsAccelerated: true, AcceleratedCol: payload},
			{Source: view.QueryFieldSourceJSONPath, Path: payload},
			{Source: view.QueryFieldSourceJSONPath, Path: "a." + payload + ".b"},
			{Source: view.QueryFieldSourceDerived, Path: payload, ValueType: view.QueryValueTypeNumber},
			{Source: view.QueryFieldSourceTagPath, Path: "tags." + payload},
			{Source: view.QueryFieldSourceTagPath, Path: payload + ".key"},
		} {
			sql, err := compileOne(field, view.QueryOperatorExists, nil, nil)
			require.NoError(t, err)
			assert.NotContains(t, stripLiterals(t, sql), "INJECTED", sql)
			stats, total, _, err := CompileFieldStats(view.QueryFieldStatsRequest{Field: field}, injectionContext)
			require.NoError(t, err)
			assert.NotContains(t, stripLiterals(t, stats), "INJECTED", stats)
			assert.NotContains(t, stripLiterals(t, total), "INJECTED", total)
		}
	}
}

func TestCompileRejectsFakeNumbers(t *testing.T) {
	field := view.QueryFieldRef{Source: view.QueryFieldSourceColumn, Path: "cost", ValueType: view.QueryValueTypeNumber}
	for _, value := range []interface{}{"1 OR 1=1", "sleep(3)", "", "1;", "0x10", nil, []interface{}{1}, "1\n--"} {
		_, err := compileOne(field, view.QueryOperatorEQ, value, nil)
		assert.Error(t, err, "%v", value)
		_, err = compileOne(field, view.QueryOperatorIn, []interface{}{1, value}, nil)
		assert.Error(t, err, "%v", value)
		_, err = compileOne(field, view.QueryOperatorBetween, 1, value)
		assert.Error(t, err, "%v", value)
	}
	for value, want := range map[interface{}]string{
		"12": "12", " -1.5 ": "-1.5", 7: "7", float64(0.25): "0.25", float64(1735000000000): "1.735e+12", json.Number("9007199254740993"): "9007199254740993",
	} {
		sql, err := compileOne(field, view.QueryOperatorEQ, value, nil)
		require.NoError(t, err)
		assert.Contains(t, sql, "`cost` = "+want+" ")
	}
}

func TestCompileEscapesBackslashes(t *testing.T) {
	field := view.QueryFieldRef{Source: view.QueryFieldSourceColumn, Path: "path", ValueType: view.QueryValueTypeString}
	sql, err := compileOne(field, view.QueryOperatorEQ, `C:\new`, nil)
	require.NoError(t, err)
	assert.Contains(t, sql, "`path` = 'C:\\\\new'")
	sql, err = compileOne(field, view.QueryOperatorContains, `C:\new`, nil)
	require.NoError(t, err)
	assert.Contains(t, sql, "`path` LIKE '%C:\\\\\\\\new%'")
	sql, err = compileOne(view.QueryFieldRef{Source: view.QueryFieldSourceTagPath, Path: "tags.a+b"}, view.QueryOperatorExists, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, sql, "extract(toString(`tags`), 'a\\\\+b=([^\",\\\\]]+)')")
}

func TestCompileMillisecondTimeField(t *testing.T) {
	sql, _, err := Compile(view.QueryRequestV2{ST: 10, ET: 20}, CompileContext{TableName: "t", TimeField: "ts", TimeFieldType: 2})
	require.NoError(t, err)
	assert.Contains(t, sql, "ts >= 10000 AND ts < 20000")
}
