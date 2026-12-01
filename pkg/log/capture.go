package log

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Entry is one captured log line, exposed to the UI (Auditoria -> Logs).
type Entry struct {
	ID    int64     `json:"id"`
	Time  time.Time `json:"time"`
	Level string    `json:"level"` // debug | info | warn | error | fatal
	Text  string    `json:"text"`
}

// ring is a bounded in-memory buffer of recent log lines. It implements
// io.Writer so it can be teed off the main logger's output.
type ring struct {
	mu      sync.Mutex
	buf     []Entry
	max     int
	seq     int64
	partial []byte
}

var capture = &ring{max: 2000}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.partial = append(r.partial, p...)
	for {
		i := bytes.IndexByte(r.partial, '\n')
		if i < 0 {
			break
		}
		line := string(r.partial[:i])
		r.partial = append(r.partial[:0], r.partial[i+1:]...)
		r.add(line)
	}
	return len(p), nil
}

func (r *ring) add(line string) {
	clean := strings.TrimRight(ansiRE.ReplaceAllString(line, ""), "\r \t")
	if strings.TrimSpace(clean) == "" {
		return
	}
	r.seq++
	r.buf = append(r.buf, Entry{ID: r.seq, Time: time.Now(), Level: inferLevel(clean), Text: clean})
	if len(r.buf) > r.max {
		r.buf = append(r.buf[:0], r.buf[len(r.buf)-r.max:]...)
	}
}

// inferLevel guesses the level from charmbracelet's label tokens (INFO/WARN/
// ERRO/DEBU/FATA), which appear near the start of each formatted line.
func inferLevel(s string) string {
	head := s
	if len(head) > 12 {
		head = head[:12]
	}
	u := strings.ToUpper(head)
	switch {
	case strings.Contains(u, "ERRO"):
		return "error"
	case strings.Contains(u, "FATA"):
		return "fatal"
	case strings.Contains(u, "WARN"):
		return "warn"
	case strings.Contains(u, "DEBU"):
		return "debug"
	default:
		return "info"
	}
}

// Tail returns captured entries with ID greater than afterID (0 = from the
// start of the buffer), capped to the most recent n when n > 0.
func Tail(afterID int64, n int) []Entry {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	out := make([]Entry, 0, len(capture.buf))
	for _, e := range capture.buf {
		if e.ID > afterID {
			out = append(out, e)
		}
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// ClearCapture empties the buffer (the sequence keeps advancing so pollers that
// hold a last-seen ID do not re-receive old lines).
func ClearCapture() {
	capture.mu.Lock()
	capture.buf = nil
	capture.partial = nil
	capture.mu.Unlock()
}
