package rules

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type MatchAction int

const (
	ActionNoAction MatchAction = iota
	ActionBan
	ActionSkip
)

type rawRule struct {
	Method  string          `json:"method"`
	Content string          `json:"content"`
	Min     *int            `json:"min"`
	Max     *int            `json:"max"`
	Hit     string          `json:"hit"`
	Miss    string          `json:"miss"`
	If      json.RawMessage `json:"if"`
}

// StringRule implements PeerBanHelper's JSON rule format
// (STARTS_WITH, ENDS_WITH, CONTAINS, EQUALS, LENGTH, REGEX + if/hit/miss)
// as well as the shorthand syntax METHOD:content (e.g. STARTS_WITH:-XL).
type StringRule struct {
	Raw     string
	Method  string
	Content string
	Min     *int
	Max     *int
	Regex   *regexp.Regexp
	Hit     MatchAction
	Miss    MatchAction
	IfBool  *bool
	IfRule  *StringRule
}

func ParseStringRule(raw string) (*StringRule, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty rule")
	}
	if !strings.HasPrefix(raw, "{") {
		return parseShorthandRule(raw)
	}
	var rr rawRule
	if err := json.Unmarshal([]byte(raw), &rr); err != nil {
		return nil, fmt.Errorf("parse rule json %q: %w", raw, err)
	}
	method := strings.ToUpper(strings.TrimSpace(rr.Method))
	r := &StringRule{
		Raw:     raw,
		Method:  method,
		Content: rr.Content,
		Min:     rr.Min,
		Max:     rr.Max,
		Hit:     parseAction(rr.Hit, ActionBan),
		Miss:    parseAction(rr.Miss, ActionNoAction),
	}
	if method == "REGEX" {
		re, err := regexp.Compile(rr.Content)
		if err != nil {
			return nil, fmt.Errorf("compile regex %q: %w", rr.Content, err)
		}
		r.Regex = re
	}
	if len(rr.If) > 0 && string(rr.If) != "null" {
		var b bool
		if err := json.Unmarshal(rr.If, &b); err == nil {
			r.IfBool = &b
		} else {
			var num int
			if err := json.Unmarshal(rr.If, &num); err == nil {
				v := num != 0
				r.IfBool = &v
			} else {
				sub, err := ParseStringRule(string(rr.If))
				if err != nil {
					return nil, fmt.Errorf("parse nested if rule: %w", err)
				}
				r.IfRule = sub
			}
		}
	}
	return r, nil
}

func parseShorthandRule(raw string) (*StringRule, error) {
	idx := strings.IndexByte(raw, ':')
	if idx <= 0 {
		return nil, fmt.Errorf("invalid rule %q: expected JSON or METHOD:content (e.g. STARTS_WITH:-XL)", raw)
	}
	method := strings.ToUpper(strings.TrimSpace(raw[:idx]))
	content := raw[idx+1:]
	switch method {
	case "STARTS_WITH", "ENDS_WITH", "CONTAINS", "EQUALS":
		if content == "" {
			return nil, fmt.Errorf("empty content for %s rule %q", method, raw)
		}
		return &StringRule{
			Raw:     raw,
			Method:  method,
			Content: content,
			Hit:     ActionBan,
			Miss:    ActionNoAction,
		}, nil
	case "REGEX":
		if content == "" {
			return nil, fmt.Errorf("empty content for REGEX rule %q", raw)
		}
		re, err := regexp.Compile(content)
		if err != nil {
			return nil, fmt.Errorf("compile regex %q: %w", content, err)
		}
		return &StringRule{
			Raw:     raw,
			Method:  method,
			Content: content,
			Regex:   re,
			Hit:     ActionBan,
			Miss:    ActionNoAction,
		}, nil
	case "LENGTH":
		content = strings.TrimSpace(content)
		if content == "" {
			return nil, fmt.Errorf("empty content for LENGTH rule %q", raw)
		}
		r := &StringRule{
			Raw:     raw,
			Method:  method,
			Content: content,
			Hit:     ActionBan,
			Miss:    ActionNoAction,
		}
		if parts := strings.SplitN(content, "-", 2); len(parts) == 2 {
			if s := strings.TrimSpace(parts[0]); s != "" {
				v, err := strconv.Atoi(s)
				if err != nil {
					return nil, fmt.Errorf("invalid LENGTH min in %q: %w", raw, err)
				}
				r.Min = &v
			}
			if s := strings.TrimSpace(parts[1]); s != "" {
				v, err := strconv.Atoi(s)
				if err != nil {
					return nil, fmt.Errorf("invalid LENGTH max in %q: %w", raw, err)
				}
				r.Max = &v
			}
			if r.Min == nil && r.Max == nil {
				return nil, fmt.Errorf("invalid LENGTH range in %q", raw)
			}
		} else {
			v, err := strconv.Atoi(content)
			if err != nil {
				return nil, fmt.Errorf("invalid LENGTH value in %q: %w", raw, err)
			}
			r.Min = &v
			r.Max = &v
		}
		return r, nil
	default:
		return nil, fmt.Errorf("unsupported rule method %q in %q (supported: STARTS_WITH, ENDS_WITH, CONTAINS, EQUALS, REGEX, LENGTH)", method, raw)
	}
}

func ParseStringRules(raws []string) []*StringRule {
	out := make([]*StringRule, 0, len(raws))
	for _, s := range raws {
		if r, err := ParseStringRule(s); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func ParseStringRulesStrict(raws []string) ([]*StringRule, error) {
	out := make([]*StringRule, 0, len(raws))
	for _, s := range raws {
		r, err := ParseStringRule(s)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (r *StringRule) Match(input string) MatchAction {
	if r.IfBool != nil && !*r.IfBool {
		return ActionNoAction
	}
	if r.IfRule != nil {
		act := r.IfRule.Match(input)
		if act != ActionBan {
			return ActionNoAction
		}
	}
	matched := false
	switch r.Method {
	case "STARTS_WITH":
		matched = strings.HasPrefix(strings.ToLower(input), strings.ToLower(r.Content))
	case "ENDS_WITH":
		matched = strings.HasSuffix(strings.ToLower(input), strings.ToLower(r.Content))
	case "CONTAINS":
		matched = strings.Contains(strings.ToLower(input), strings.ToLower(r.Content))
	case "EQUALS":
		matched = strings.EqualFold(input, r.Content)
	case "LENGTH":
		l := len([]rune(input))
		ok := true
		if r.Min != nil && l < *r.Min {
			ok = false
		}
		if r.Max != nil && l > *r.Max {
			ok = false
		}
		matched = ok
	case "REGEX":
		if r.Regex != nil {
			matched = r.Regex.MatchString(input)
		}
	}
	if matched {
		return r.Hit
	}
	return r.Miss
}

func MatchRuleList(list []*StringRule, input string) (MatchAction, *StringRule) {
	for _, r := range list {
		act := r.Match(input)
		if act != ActionNoAction {
			return act, r
		}
	}
	return ActionNoAction, nil
}

func parseAction(s string, def MatchAction) MatchAction {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TRUE":
		return ActionBan
	case "FALSE":
		return ActionSkip
	case "DEFAULT":
		return ActionNoAction
	default:
		return def
	}
}
