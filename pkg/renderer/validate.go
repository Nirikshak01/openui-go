package renderer

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// ValidateField checks a value against OpenUI validation rules.
func ValidateField(val any, rules map[string]any) string {
	if len(rules) == 0 {
		return ""
	}
	s := strings.TrimSpace(anyToString(val))
	empty := val == nil || s == ""
	if arr, ok := val.([]any); ok && len(arr) == 0 {
		empty = true
	}
	if m, ok := val.(map[string]any); ok && len(m) == 0 {
		empty = true
	}

	if req, ok := rules["required"].(bool); ok && req && empty {
		return "This field is required"
	}
	if empty {
		return ""
	}
	if em, ok := rules["email"].(bool); ok && em && !emailRe.MatchString(s) {
		return "Must be a valid email address"
	}
	if u, ok := rules["url"].(bool); ok && u {
		parsed, err := url.ParseRequestURI(s)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return "Must be a valid URL"
		}
	}
	if num, ok := rules["numeric"].(bool); ok && num {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "Must be numeric"
		}
	}
	if pat, ok := rules["pattern"].(string); ok && pat != "" {
		if re, err := regexp.Compile(pat); err == nil {
			if !re.MatchString(s) {
				return "Does not match required pattern"
			}
		}
	}
	if minL, ok := toOptFloat(rules["minLength"]); ok && len([]rune(s)) < int(minL) {
		return fmt.Sprintf("Minimum length is %d", int(minL))
	}
	if maxL, ok := toOptFloat(rules["maxLength"]); ok && len([]rune(s)) > int(maxL) {
		return fmt.Sprintf("Maximum length is %d", int(maxL))
	}
	if minV, ok := toOptFloat(rules["min"]); ok {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || n < minV {
			return fmt.Sprintf("Minimum value is %g", minV)
		}
	}
	if maxV, ok := toOptFloat(rules["max"]); ok {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || n > maxV {
			return fmt.Sprintf("Maximum value is %g", maxV)
		}
	}
	return ""
}

func toOptFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	}
	return 0, false
}

func anyToString(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}
