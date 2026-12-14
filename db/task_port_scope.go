package db

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TaskPortPolicy struct {
	allowed    map[int]struct{}
	excluded   map[int]struct{}
	hasAllowed bool
	restricted bool
}

func (p TaskPortPolicy) Explicit() bool { return p.restricted }

func (p TaskPortPolicy) Allows(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	if !p.restricted {
		return true
	}
	if _, excluded := p.excluded[port]; excluded {
		return false
	}
	if p.hasAllowed {
		_, allowed := p.allowed[port]
		return allowed
	}
	return true
}

func (d *DB) TaskPortPolicy(taskID int64) (TaskPortPolicy, error) {
	if d == nil || taskID <= 0 {
		return TaskPortPolicy{}, fmt.Errorf("task port policy requires a valid task")
	}
	var description, goal string
	if err := d.QueryRow(`SELECT COALESCE(description,''), COALESCE(goal,'') FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&description, &goal); err != nil {
		return TaskPortPolicy{}, err
	}
	return parseTaskPortPolicy(description, goal)
}

func (d *DB) taskTargetPortAllowed(taskID int64, port int) (bool, error) {
	return taskTargetPortAllowed(d, taskID, port)
}

func taskTargetPortAllowed(queryer taskTargetHoneypotQueryer, taskID int64, port int) (bool, error) {
	if queryer == nil || taskID <= 0 {
		return false, fmt.Errorf("task port policy requires a valid task")
	}
	var description, goal string
	err := queryer.QueryRow(`SELECT COALESCE(description,''), COALESCE(goal,'') FROM tasks WHERE id=$1 AND deleted_at IS NULL`, taskID).Scan(&description, &goal)
	if err != nil {
		return false, err
	}
	policy, err := parseTaskPortPolicy(description, goal)
	if err != nil {
		return false, err
	}
	return policy.Allows(port), nil
}

func (s *AssetStore) TaskPortPolicy(taskID int64) (TaskPortPolicy, error) {
	if s == nil || s.db == nil {
		return TaskPortPolicy{}, fmt.Errorf("task asset store is unavailable")
	}
	return s.db.TaskPortPolicy(taskID)
}

func (s *AssetStore) TaskHasAssetHost(taskID int64, rawHost string) (bool, error) {
	if s == nil || s.db == nil || taskID <= 0 {
		return false, fmt.Errorf("task host lookup requires a valid task and asset store")
	}
	host := normalizeHoneypotTargetHost(rawHost)
	if host == "" {
		return false, nil
	}
	rows, err := s.db.Query(`
		SELECT COALESCE(asset.ip,''), COALESCE(asset.domain,''), COALESCE(asset.url,'')
		FROM tasks task
		JOIN assets asset ON task.id=ANY(asset.task_ids)
		WHERE task.id=$1 AND task.deleted_at IS NULL`, taskID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var ip, domain, rawURL string
		if err := rows.Scan(&ip, &domain, &rawURL); err != nil {
			return false, err
		}
		if host == normalizeHoneypotTargetHost(ip) || host == normalizeHoneypotTargetHost(domain) {
			return true, nil
		}
		if parsed, err := url.Parse(strings.TrimSpace(rawURL)); err == nil && parsed != nil && host == normalizeHoneypotTargetHost(parsed.Hostname()) {
			return true, nil
		}
	}
	return false, rows.Err()
}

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

func appendTaskPortPolicySQL(policy TaskPortPolicy, column, where string, args []any) (string, []any) {
	if !policy.restricted {
		return where, args
	}
	if policy.hasAllowed {
		args = append(args, sortedTaskPorts(policy.allowed))
		where += fmt.Sprintf(" AND %s = ANY($%d::bigint[])", column, len(args))
	}
	if len(policy.excluded) > 0 {
		args = append(args, sortedTaskPorts(policy.excluded))
		where += fmt.Sprintf(" AND NOT (%s = ANY($%d::bigint[]))", column, len(args))
	}
	return where, args
}

func sortedTaskPorts(ports map[int]struct{}) []int64 {
	values := make([]int64, 0, len(ports))
	for port := range ports {
		values = append(values, int64(port))
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values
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

func parseTaskPortList(raw string) (map[int]struct{}, error) {
	list := strings.NewReplacer("，", ",", "、", ",", "–", "-", "—", "-").Replace(raw)
	ports := make(map[int]struct{})
	for _, item := range strings.Split(list, ",") {
		item = strings.ReplaceAll(strings.TrimSpace(item), " ", "")
		item = strings.ReplaceAll(item, "\t", "")
		if item == "" {
			return nil, fmt.Errorf("explicit task port scope contains an empty item")
		}
		bounds := strings.Split(item, "-")
		if len(bounds) > 2 {
			return nil, fmt.Errorf("explicit task port scope contains an invalid range")
		}
		first, err := strconv.Atoi(bounds[0])
		if err != nil || first < 1 || first > 65535 {
			return nil, fmt.Errorf("explicit task port scope contains an invalid port")
		}
		last := first
		if len(bounds) == 2 {
			last, err = strconv.Atoi(bounds[1])
			if err != nil || last < first || last > 65535 {
				return nil, fmt.Errorf("explicit task port scope contains an invalid range")
			}
		}
		for port := first; port <= last; port++ {
			ports[port] = struct{}{}
		}
	}
	if len(ports) == 0 {
		return nil, fmt.Errorf("explicit task port scope is empty")
	}
	return ports, nil
}
