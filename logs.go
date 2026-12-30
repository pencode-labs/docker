package main

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pencode-labs/pencode/textsearch"
)

const logLimit = 300

var logTail = strconv.Itoa(logLimit)

type logView struct {
	filter                          *textsearch.Pattern
	text, query                     string
	rows                            []logRow
	count, expanded                 int
	raw, search, wrap, unfold, utc8 bool
}

type logRow struct {
	raw, day, clock                  string
	level, tone, code, message, size string
	matchStart, matchEnd, count      int
}

func (v *logView) searchFor(query string) {
	if len(query) > 4096 {
		return
	}
	v.query, v.filter = query, nil
	if query = strings.TrimSpace(query); query != "" {
		v.filter, _ = textsearch.Compile(query, textsearch.Options{})
	}
	v.update(v.text)
}

// Keep slices of a single Docker snapshot. A group is a contiguous range of
// original lines, so expanding it never reconstructs timestamps or whitespace.
func (v *logView) update(text string) {
	var open string
	if v.expanded != 0 {
		open, _, _ = strings.Cut(v.rows[v.expanded-1].raw, "\n")
	}
	previous := v.rows
	v.text, v.rows, v.count, v.expanded = text, previous[:0], 0, 0
	var lastBody string
	var last *logRow
	// Index newlines from the end. A driver may emit multiple physical lines
	// per record, and a truncated snapshot includes a leading notice.
	var ends [logLimit + 1]int
	n, offset := len(ends), len(text)
	for n > 0 && offset > 0 {
		if text[offset-1] == '\n' {
			offset--
		}
		n--
		ends[n] = offset
		offset = strings.LastIndexByte(text[:offset], '\n') + 1
	}
	if n == 0 && (offset != 0 || !strings.HasPrefix(text, logTruncated)) {
		offset, n = ends[0]+1, 1
	}
	start := offset
	for _, end := range ends[n:] {
		raw := text[offset:end]
		lineStart := offset
		offset = end + 1
		body, day, clock := logTime(strings.TrimSuffix(raw, "\r"), v.utc8)
		r := logRow{raw: raw, day: day, clock: clock, message: body, count: 1}
		merge := last != nil && !v.unfold && last.day == day && lastBody == body
		if !merge || v.filter != nil {
			r.parse()
			if v.filter != nil && !r.matches(v.filter) {
				last = nil // Filtering must not make distant repetitions adjacent.
				continue
			}
		}
		v.count++
		if merge {
			last.count++
			last.raw = text[start:end]
		} else {
			start, lastBody = lineStart, body
			v.rows = append(v.rows, r)
			last = &v.rows[len(v.rows)-1]
		}
		if open != "" && raw == open && v.expanded == 0 {
			v.expanded = len(v.rows)
		}
	}
	if len(previous) > len(v.rows) {
		clear(previous[len(v.rows):])
	}
}

func logTime(line string, utc8 bool) (body, day, clock string) {
	if len(line) >= 21 && line[10] == 'T' {
		stamp, rest, ok := strings.Cut(line, " ")
		if ok {
			if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				// Docker normally emits nanoseconds in UTC. Borrow the timestamp.
				if utc8 || len(stamp) < 24 || stamp[19] != '.' || stamp[len(stamp)-1] != 'Z' {
					t = t.UTC()
					if utc8 {
						t = t.Add(8 * time.Hour)
					}
					stamp = t.Format("2006-01-02T15:04:05.000")
				}
				return rest, stamp[:10], stamp[11:23]
			}
		}
	}
	return line, "", ""
}

var ansiCSI = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")

func (r *logRow) parse() {
	if strings.Contains(r.message, "\x1b") {
		r.message = ansiCSI.ReplaceAllString(r.message, "")
	}
	if i := strings.LastIndexByte(r.message, '\r'); i >= 0 {
		r.message = r.message[i+1:]
	}
	r.level = "LOG"
	s := strings.TrimSpace(r.message)
	if r.accessLog(s) {
		return
	}
	// Apache may prefix the actual message with its own clock, module and PID.
	for strings.HasPrefix(s, "[") {
		field, rest, ok := strings.Cut(s[1:], "] ")
		if !ok {
			break
		}
		_, name, module := strings.Cut(field, ":")
		if !module {
			name = field
		}
		if r.severity(name) {
			s = strings.TrimSpace(rest)
			if strings.HasPrefix(s, "[pid ") {
				if _, tail, ok := strings.Cut(s, "] "); ok {
					s = tail
				}
			}
			r.message = s
			break
		}
		s = rest
	}
	if len(s) >= 9 && s[:2] == "AH" && decimal(s[2:7]) && s[7:9] == ": " {
		r.code, r.message = s[:7], s[9:]
		switch r.code {
		case "AH00558":
			r.severity("warn")
			if _, tail, ok := strings.Cut(r.message, ", using "); ok {
				if ip, _, ok := strings.Cut(tail, ". Set the 'ServerName'"); ok {
					r.message = "无法确定服务器域名，使用 " + ip
				}
			}
		case "AH00163":
			if version, ok := strings.CutSuffix(r.message, " configured -- resuming normal operations"); ok {
				r.message = version + " 已就绪"
			}
		case "AH00094":
			if cmd, ok := strings.CutPrefix(r.message, "Command line: '"); ok {
				r.message = strings.TrimSuffix(cmd, "'")
			}
		}
	} else if r.level == "LOG" {
		if label, rest, ok := strings.Cut(s, " "); ok && r.severity(strings.TrimSuffix(label, ":")) {
			r.message = strings.TrimSpace(rest)
		}
	}
}

func (r *logRow) severity(label string) bool {
	switch {
	case strings.EqualFold(label, "warn"), strings.EqualFold(label, "warning"):
		r.level, r.tone = "WARN", "warn"
	case strings.EqualFold(label, "error"), strings.EqualFold(label, "fatal"), strings.EqualFold(label, "panic"), strings.EqualFold(label, "crit"):
		r.level, r.tone = "ERROR", "error"
	case strings.EqualFold(label, "notice"):
		r.level, r.tone = "NOTICE", "info"
	case strings.EqualFold(label, "info"):
		r.level, r.tone = "INFO", "info"
	case strings.EqualFold(label, "debug"):
		r.level = "DEBUG"
	default:
		return false
	}
	return true
}

func decimal(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// Common and combined access logs share the quoted request and response fields.
func (r *logRow) accessLog(s string) bool {
	_, tail, ok := strings.Cut(s, "] \"")
	if !ok {
		return false
	}
	req, result, ok := strings.Cut(tail, "\" ")
	if !ok || len(result) < 5 || result[3] != ' ' || result[0] < '1' || result[0] > '5' || !decimal(result[:3]) {
		return false
	}
	method, rest, _ := strings.Cut(req, " ")
	path, proto, _ := strings.Cut(rest, " ")
	size, _, _ := strings.Cut(result[4:], " ")
	if method == "" || len(method) > 16 || path == "" || !strings.HasPrefix(proto, "HTTP/") || len(size) > 20 || size != "-" && !decimal(size) {
		return false
	}
	r.level, r.code, r.message = result[:3], method, path
	if size != "-" {
		r.size = size
	}
	switch result[0] {
	case '2':
		r.tone = "success"
	case '3':
		r.tone = "info"
	case '4':
		r.tone = "warn"
	case '5':
		r.tone = "error"
	}
	return true
}

func (r *logRow) matches(filter *textsearch.Pattern) bool {
	var buf [1]textsearch.Match
	if hits := filter.FindAll(r.message, buf[:0], 1); len(hits) != 0 {
		r.matchStart, r.matchEnd = hits[0].Start, hits[0].End
		return true
	}
	for _, s := range [...]string{r.code, r.level, r.clock, r.day, r.size} {
		if len(filter.FindAll(s, buf[:0], 1)) != 0 {
			return true
		}
	}
	if hits := filter.FindAll(r.raw, buf[:0], 1); len(hits) != 0 {
		// Surface a match in hidden metadata, e.g. an HTTP user agent.
		r.message = r.raw
		r.matchStart, r.matchEnd = hits[0].Start, hits[0].End
		return true
	}
	return false
}

// Limit only the preview. Reserving room for the escaped original keeps even
// an expanded 256 KiB line below the PEB document limit.
func (r *logRow) preview() {
	if r.matchStart > 32 {
		start := r.matchStart - 16
		for !utf8.RuneStart(r.message[start]) {
			start--
		}
		r.message = r.message[start:]
		r.matchStart -= start
		r.matchEnd -= start
	}
	if end := max(4096, r.matchEnd); len(r.message) > end {
		for !utf8.RuneStart(r.message[end]) {
			end--
		}
		r.message = r.message[:end] + "…"
	}
}
