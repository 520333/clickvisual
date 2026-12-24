package querycompile

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	view "github.com/clickvisual/clickvisual/api/internal/pkg/model/view"
)

func compileOperator(expr string, op view.QueryOperator, value interface{}, valueTo interface{}, typ view.QueryValueType) (string, error) {
	switch typ {
	case view.QueryValueTypeBoolean:
		if op != view.QueryOperatorIsTrue && op != view.QueryOperatorIsFalse && op != view.QueryOperatorExists && op != view.QueryOperatorNotExists {
			return "", fmt.Errorf("operator %s is not supported for boolean field", op)
		}
	}
	switch op {
	case view.QueryOperatorEQ:
		return compileComparison(expr, "=", value, typ)
	case view.QueryOperatorNEQ:
		return compileComparison(expr, "!=", value, typ)
	case view.QueryOperatorContains:
		if typ != view.QueryValueTypeString && typ != view.QueryValueTypeUnknown {
			return "", fmt.Errorf("operator %s is not supported for %s field", op, typ)
		}
		return fmt.Sprintf("%s LIKE '%%%s%%'", expr, escapeLikeString(value)), nil
	case view.QueryOperatorNotContains:
		if typ != view.QueryValueTypeString && typ != view.QueryValueTypeUnknown {
			return "", fmt.Errorf("operator %s is not supported for %s field", op, typ)
		}
		return fmt.Sprintf("%s NOT LIKE '%%%s%%'", expr, escapeLikeString(value)), nil
	case view.QueryOperatorGT, view.QueryOperatorGTE, view.QueryOperatorLT, view.QueryOperatorLTE:
		return compileComparison(expr, string(op), value, typ)
	case view.QueryOperatorBetween:
		from, err := compileComparison(expr, ">=", value, typ)
		if err != nil {
			return "", err
		}
		to, err := compileComparison(expr, "<=", valueTo, typ)
		if err != nil {
			return "", err
		}
		return from + " AND " + to, nil
	case view.QueryOperatorExists:
		return fmt.Sprintf("isNotNull(%s)", expr), nil
	case view.QueryOperatorNotExists:
		return fmt.Sprintf("isNull(%s)", expr), nil
	case view.QueryOperatorIsTrue:
		return fmt.Sprintf("%s = true", expr), nil
	case view.QueryOperatorIsFalse:
		return fmt.Sprintf("%s = false", expr), nil
	case view.QueryOperatorIn:
		var items []string
		switch values := value.(type) {
		case []interface{}:
			for _, item := range values {
				quoted, err := quoteValue(item, typ)
				if err != nil {
					return "", err
				}
				items = append(items, quoted)
			}
		case []string:
			for _, item := range values {
				quoted, err := quoteValue(item, typ)
				if err != nil {
					return "", err
				}
				items = append(items, quoted)
			}
		default:
			return "", fmt.Errorf("operator %s requires array value", op)
		}
		if len(items) == 0 {
			return "", fmt.Errorf("operator %s requires at least one value", op)
		}
		return fmt.Sprintf("%s IN (%s)", expr, strings.Join(items, ", ")), nil
	default:
		return "", fmt.Errorf("unsupported operator: %s", op)
	}
}

func compileComparison(expr string, op string, value interface{}, typ view.QueryValueType) (string, error) {
	quoted, err := quoteValue(value, typ)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %s %s", expr, op, quoted), nil
}

var numberLiteral = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)

// quoteValue renders a value as a ClickHouse literal. Numbers and booleans are written without quotes,
// so they are only accepted when they really are one.
func quoteValue(value interface{}, typ view.QueryValueType) (string, error) {
	switch typ {
	case view.QueryValueTypeNumber:
		text := strings.TrimSpace(fmt.Sprintf("%v", value))
		if !numberLiteral.MatchString(text) {
			return "", fmt.Errorf("%q is not a number", text)
		}
		return text, nil
	case view.QueryValueTypeBoolean:
		parsed, err := strconv.ParseBool(strings.TrimSpace(fmt.Sprintf("%v", value)))
		if err != nil {
			return "", fmt.Errorf("%q is not a boolean", fmt.Sprintf("%v", value))
		}
		return strconv.FormatBool(parsed), nil
	default:
		return quoteString(fmt.Sprintf("%v", value)), nil
	}
}

func quoteString(value string) string {
	return "'" + escapeString(value) + "'"
}

// quoteIdentifier renders a column name coming from the request
func quoteIdentifier(name string) string {
	return "`" + strings.NewReplacer(`\`, `\\`, "`", "\\`").Replace(name) + "`"
}

// escapeLikeString escapes twice: a backslash is special in a LIKE pattern and again in the string literal.
// % and _ stay wildcards.
func escapeLikeString(value interface{}) string {
	return escapeString(strings.ReplaceAll(fmt.Sprintf("%v", value), `\`, `\\`))
}

func escapeString(value string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value)
}
