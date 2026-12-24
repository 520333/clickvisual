package ai

import (
	"fmt"
	"regexp"
	"strings"
)

type redactRule struct {
	pattern *regexp.Regexp
	replace string
}

const redactMark = "[已脱敏]"

// sensitiveName matches the name of a setting or header that carries a credential
const sensitiveName = `[\w.-]*(?:password|passwd|pwd|secret|token|credential|api[_-]?key|access[_-]?key|private[_-]?key|authorization)[\w.-]*`

// The order matters: multi-line and structured values go before the generic ones.
var builtinRedactRules = []redactRule{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----(?s:.*?)(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), redactMark},
	{regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^\s/@"']+@`), "${1}" + redactMark + "@"},
	{regexp.MustCompile(`(?i)((?:set-)?cookie\\*["']?\s*[:=]\s*)[^\r\n]+`), "${1}" + redactMark},
	{regexp.MustCompile(`(?i)(` + sensitiveName + `\\*["']?\s*[:=]\s*)(?:"(?:[^"\\]|\\.)*"|'[^']*'|\\+"[^"\\]*|(?:bearer|basic)\s+[^\s"',;&}\\]+|[^\s"',;&}\\]+)`), "${1}" + redactMark},
	{regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`), "${1} " + redactMark},
	{regexp.MustCompile(`\beyJ[\w-]+\.[\w-]+(?:\.[\w-]*)?`), redactMark},
	{regexp.MustCompile(`\b(?:sk-[\w-]{16,}|AKIA[0-9A-Z]{16}|LTAI[0-9A-Za-z]{12,})`), redactMark},
	{regexp.MustCompile(`[\w.%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`), redactMark},
	// Chinese ID card with a valid birth date, so ordinary 18-digit ids are kept
	{regexp.MustCompile(`\b[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b`), redactMark},
	{regexp.MustCompile(`\b(?:86)?1[3-9]\d{9}\b`), redactMark},
}

var cardPattern = regexp.MustCompile(`\b[3-6]\d{15,18}\b`)

type redactor struct {
	rules []redactRule
}

// newRedactor adds the configured patterns to the built-in ones. A broken pattern is an error:
// skipping it would send data the administrator wanted to hide.
func newRedactor(custom []string) (*redactor, error) {
	r := &redactor{rules: builtinRedactRules[:len(builtinRedactRules):len(builtinRedactRules)]}
	for _, item := range custom {
		if strings.TrimSpace(item) == "" {
			continue
		}
		pattern, err := regexp.Compile(item)
		if err != nil {
			return nil, fmt.Errorf("invalid redact pattern %q: %w", item, err)
		}
		r.rules = append(r.rules, redactRule{pattern, strings.ReplaceAll(redactMark, "$", "$$")})
	}
	return r, nil
}

func (r *redactor) text(s string) string {
	for _, rule := range r.rules {
		s = rule.pattern.ReplaceAllString(s, rule.replace)
	}
	return cardPattern.ReplaceAllStringFunc(s, func(number string) string {
		if isCardNumber(number) {
			return redactMark
		}
		return number
	})
}

// Redactor hides sensitive data in structured values
type Redactor struct {
	all     *redactor
	builtin *redactor
}

// NewRedactor uses the built-in rules and the given patterns
func NewRedactor(custom []string) (*Redactor, error) {
	all, err := newRedactor(custom)
	if err != nil {
		return nil, err
	}
	return &Redactor{all: all, builtin: &redactor{rules: builtinRedactRules}}, nil
}

// Field redacts a decoded JSON value. A credential in its own field can only be told by the field name.
func (r *Redactor) Field(name string, value interface{}) interface{} {
	switch v := value.(type) {
	case nil, bool:
		return v
	case map[string]interface{}:
		res := make(map[string]interface{}, len(v))
		for key, item := range v {
			res[r.all.text(key)] = r.Field(key, item)
		}
		return res
	case []interface{}:
		res := make([]interface{}, len(v))
		for i, item := range v {
			res[i] = r.Field(name, item)
		}
		return res
	case string:
		if v != "" && r.sensitiveName(name) {
			return redactMark
		}
		return r.all.text(v)
	default:
		text := fmt.Sprint(v)
		if r.sensitiveName(name) || r.all.text(text) != text {
			return redactMark
		}
		return v
	}
}

func (r *Redactor) sensitiveName(name string) bool {
	probe := name + "=x"
	return name != "" && r.builtin.text(probe) == strings.TrimSuffix(probe, "x")+redactMark
}

// isCardNumber is the Luhn check
func isCardNumber(number string) bool {
	sum := 0
	for i := 0; i < len(number); i++ {
		digit := int(number[len(number)-1-i] - '0')
		if i%2 == 1 {
			if digit *= 2; digit > 9 {
				digit -= 9
			}
		}
		sum += digit
	}
	return sum%10 == 0
}
