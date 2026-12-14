package db

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Old tasks and archives stored no numeric scope. Keep this decoder frozen so
// an upgrade cannot discard an existing denial. New tasks never use it.
func parseTaskPortPolicy(description, goal string) (TaskPortPolicy, error) {
	text := description + "\n" + goal
	allowed, hasAllowList, err := taskPortLists(text, []string{
		"授权端口", "授权 tcp 端口", "授权tcp端口", "允许端口", "仅限端口", "仅扫描端口", "只扫描端口", "只访问端口",
		"tcp 端口", "tcp端口", "authorized ports", "authorized tcp ports", "allowed ports", "only ports", "port scope",
	}, true)
	if err != nil {
		return TaskPortPolicy{}, err
	}
	excluded, hasExcludeList, err := taskPortLists(text, []string{
		"排除 tcp 端口", "排除tcp端口", "排除端口", "不测试端口", "不访问端口", "禁止访问端口", "除了以下端口", "除以下端口", "除下列端口",
		"excluded tcp ports", "excluding tcp ports", "except tcp ports", "excluded ports", "excluding ports", "except ports",
	}, false)
	if err != nil {
		return TaskPortPolicy{}, err
	}
	return TaskPortPolicy{
		allowed: allowed, excluded: excluded,
		hasAllowed: hasAllowList,
		restricted: hasAllowList || hasExcludeList,
	}, nil
}

func taskPortLists(text string, markers []string, intersect bool) (map[int]struct{}, bool, error) {
	values := make(map[int]struct{})
	lowerText := strings.ToLower(text)
	found := false
	hasList := false
	for _, marker := range markers {
		lowerMarker := strings.ToLower(marker)
		cursor := 0
		for cursor < len(lowerText) {
			relative := strings.Index(lowerText[cursor:], lowerMarker)
			if relative < 0 {
				break
			}
			markerStart := cursor + relative
			if intersect && taskPortMarkerIsNegated(text, markerStart) {
				cursor = markerStart + len(lowerMarker)
				continue
			}
			start := markerStart + len(lowerMarker)
			rawList, end := taskPortListAfter(text, start)
			if rawList == "" || !strings.ContainsAny(rawList, "0123456789") {
				if clauseList, clauseEnd, ok := taskPortListInScopeClause(text, start); ok {
					rawList, end = clauseList, clauseEnd
				}
			}
			if rawList == "" || !strings.ContainsAny(rawList, "0123456789") {
				if taskPortMarkerHasListSyntax(text, start) {
					found = true
					return nil, true, fmt.Errorf("explicit task port scope is missing a valid port list")
				}
				cursor = start
				continue
			}
			found = true
			ports, err := parseTaskPortList(rawList)
			if err != nil {
				return nil, true, err
			}
			if !hasList {
				for port := range ports {
					values[port] = struct{}{}
				}
				hasList = true
			} else if !intersect {
				for port := range ports {
					values[port] = struct{}{}
				}
			} else {
				for port := range values {
					if _, allowed := ports[port]; !allowed {
						delete(values, port)
					}
				}
			}
			if end <= start {
				break
			}
			cursor = end
		}
	}
	return values, found, nil
}

func taskPortMarkerHasListSyntax(text string, start int) bool {
	i := start
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		if r == ':' || r == '：' {
			return true
		}
		return r >= '0' && r <= '9'
	}
	return false
}

func taskPortMarkerIsNegated(text string, start int) bool {
	prefix := strings.TrimRight(strings.ToLower(text[:start]), " \t\r\n:：")
	for _, negation := range []string{
		"未", "未经", "未授权", "未经授权", "没有", "没有授权", "无", "无授权", "非", "非授权",
		"不", "不允许", "不准", "不可以", "排除",
	} {
		if strings.HasSuffix(prefix, negation) {
			return true
		}
	}
	for _, negation := range []string{"un", "dis", "not"} {
		if hasTaskPortWordSuffix(prefix, negation) {
			return true
		}
	}
	return false
}

func hasTaskPortWordSuffix(value, word string) bool {
	if !strings.HasSuffix(value, word) {
		return false
	}
	start := len(value) - len(word)
	if start == 0 {
		return true
	}
	previous, _ := utf8.DecodeLastRuneInString(value[:start])
	return !unicode.IsLetter(previous) && !unicode.IsDigit(previous) && previous != '_'
}

func taskPortListAfter(text string, start int) (string, int) {
	i := start
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) || r == ':' || r == '：' {
			i += size
			continue
		}
		break
	}
	listStart := i
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if (r >= '0' && r <= '9') || r == ',' || r == '，' || r == '、' || r == '-' || r == '–' || r == '—' || r == ' ' || r == '\t' {
			i += size
			continue
		}
		break
	}
	return strings.TrimSpace(text[listStart:i]), i
}

func taskPortListInScopeClause(text string, start int) (string, int, bool) {
	for i := start; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r == '。' || r == '.' || r == '\n' || r == '\r' {
			return "", start, false
		}
		if r == ':' || r == '：' {
			rawList, end := taskPortListAfter(text, i+size)
			if strings.ContainsAny(rawList, "0123456789") {
				return rawList, end, true
			}
		}
		i += size
	}
	return "", start, false
}
