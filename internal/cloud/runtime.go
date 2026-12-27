package cloud

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const logLimit = 1000
const logBytes = 512 << 10

// Only server-defined event names and route templates are accepted.
// Never store raw paths, queries, headers, bodies, IPs, or errors.
type serviceLog struct {
	mu       sync.Mutex
	path     string
	recent   [logLimit]M
	total    int
	degraded bool
}

func (l *serviceLog) remember(m M) {
	l.recent[l.total%logLimit] = m
	l.total++
}
func (l *serviceLog) open(root string) {
	l.path = filepath.Join(root, "runtime.jsonl")
	for _, name := range []string{l.path + ".1", l.path} {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			var m M
			if json.Unmarshal(scanner.Bytes(), &m) == nil && m != nil {
				l.remember(m)
			}
		}
		f.Close()
	}
}
func (l *serviceLog) event(level, message string) {
	l.append(M{"level": level, "message": message})
}
func (l *serviceLog) append(m M) {
	l.mu.Lock()
	defer l.mu.Unlock()
	m["occurredAt"] = millis()
	l.remember(m)
	line := encode(m) + "\n"
	if info, err := os.Stat(l.path); err == nil && info.Size()+int64(len(line)) > logBytes {
		if os.Rename(l.path, l.path+".1") != nil {
			l.degraded = true
			return
		}
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		l.degraded = true
		return
	}
	_, err = f.WriteString(line)
	l.degraded = f.Close() != nil || err != nil
}
func (l *serviceLog) request(r *request, start time.Time, id string) {
	if r.FullPath() == "/api/v1/admin/runtime-logs" {
		return
	}
	status := r.Writer.Status()
	level := "INFO"
	if status >= 500 {
		level = "ERROR"
	} else if status >= 400 {
		level = "WARN"
	}
	l.append(M{"level": level, "message": r.Request.Method + " " + r.FullPath(), "status": status,
		"durationMs": time.Since(start).Milliseconds(), "requestId": id, "errorCode": r.errorCode})
}
func runtimeLogs(r *request) any {
	r.queries("page pageSize level q")
	level := r.Query("level")
	check(one(level, "", "INFO", "WARN", "ERROR"))
	q := strings.ToLower(r.Query("q"))
	l := &r.s.runtime
	l.mu.Lock()
	list := make([]M, 0, logLimit)
	for i := 0; i < min(logLimit, l.total); i++ {
		m := l.recent[(l.total-i-1)%logLimit]
		if level != "" && level != m["level"] {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(str(m["message"])+" "+str(m["requestId"])+" "+str(m["errorCode"])), q) {
			continue
		}
		list = append(list, m)
	}
	degraded := l.degraded
	l.mu.Unlock()
	result := r.page(list, "", false)
	result["memoryOnly"] = degraded
	return result
}
