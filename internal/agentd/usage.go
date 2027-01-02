package agentd

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Antigravity has no ACP quota extension. It has the command /usage, which it
// answers itself, without a model and without a trace in the conversation. Cot
// sends it in the background and reads the limits from the text. Google allows
// other apps this way only: not `agy -p`, nor calls to its servers.

const (
	usageEvery   = time.Minute      // the least time between two readings
	usageTimeout = 15 * time.Second // the next message waits for a reading
)

// usageReading is a /usage that the agent is answering.
type usageReading struct {
	text strings.Builder
	done chan struct{}
}

// offerUsage notes whether the agent's commands include /usage.
func (s *Session) offerUsage(commands json.RawMessage) {
	var cs []struct {
		Name string `json:"name"`
	}
	if s.Harness != "antigravity" || json.Unmarshal(commands, &cs) != nil {
		return
	}
	has := slices.ContainsFunc(cs, func(c struct {
		Name string `json:"name"`
	}) bool {
		return c.Name == "usage"
	})
	s.mu.Lock()
	s.usageCmd = has
	s.readUsageLocked(false)
	s.mu.Unlock()
}

// readUsageLocked starts a reading if the agent offers one and is idle; now
// skips the pause between two.
func (s *Session) readUsageLocked(now bool) {
	if !s.usageCmd || s.state != StateIdle || s.reading != nil || !now && time.Since(s.usageRead) < usageEvery {
		return
	}
	r := &usageReading{done: make(chan struct{})}
	s.reading, s.usageRead = r, time.Now()
	sid := s.providerID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), usageTimeout)
		defer cancel()
		err := s.conn.Call(ctx, "session/prompt", map[string]any{
			"sessionId": sid,
			"prompt":    []map[string]any{{"type": "text", "text": "/usage"}},
		}, nil)
		if err != nil && ctx.Err() != nil {
			_ = s.conn.Notify("session/cancel", map[string]string{"sessionId": sid})
		}
		s.mu.Lock()
		s.reading = nil
		if err != nil {
			s.usageCmd = false // not worth a wait before every message
		}
		text := r.text.String()
		s.mu.Unlock()
		if pools := usagePools(text, time.Local); err == nil && len(pools) > 0 {
			raw, _ := json.Marshal(map[string]any{"pools": pools})
			s.onQuota(raw, true)
		}
		close(r.done)
	}()
}

type usageMeter struct {
	MeterID     string  `json:"meterId"`
	Label       string  `json:"label"`
	UsedPercent float64 `json:"usedPercent"`
	Window      string  `json:"window,omitempty"`
	ResetsAt    string  `json:"resetsAt,omitempty"`
	Status      string  `json:"status"`
}

type usagePool struct {
	PoolID string       `json:"poolId"`
	Label  string       `json:"label"`
	State  string       `json:"state"`
	Meters []usageMeter `json:"meters"`
}

var (
	usageGroup = regexp.MustCompile(`^- \*\*(.+?)\*\*`)
	usageLimit = regexp.MustCompile(`^\s+- (.+?) Limit Remaining: ([\d.]+)%(?: \(resets (.+)\))?\s*$`)
	notID      = regexp.MustCompile(`[^a-z0-9]+`)
)

// usagePools reads the limits from the answer to /usage. Each group of models
// has its own, so each is a pool:
//
//	### Quota
//	- **Gemini Models**
//	  - Weekly Limit Remaining: 80% (resets 2027-01-02 22:36 UTC)
//	  - Five Hour Limit Remaining: 100%
//
// Lines without a percentage are left out. loc is the agent's time zone.
func usagePools(text string, loc *time.Location) []usagePool {
	var pools []usagePool
	group, in := "", false
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "#") {
			in = strings.TrimSpace(strings.TrimLeft(line, "#")) == "Quota"
			continue
		}
		if !in {
			continue
		}
		if m := usageGroup.FindStringSubmatch(line); m != nil {
			group = m[1]
			continue
		}
		m := usageLimit.FindStringSubmatch(line)
		if m == nil || group == "" {
			continue
		}
		left, err := strconv.ParseFloat(m[2], 64)
		if err != nil || left > 100 {
			continue
		}
		id := strings.Trim(notID.ReplaceAllString(strings.ToLower(group), "_"), "_")
		if len(pools) == 0 || pools[len(pools)-1].PoolID != id {
			pools = append(pools, usagePool{PoolID: id, Label: group, State: "available"})
		}
		p := &pools[len(pools)-1]
		name, window := strings.ToLower(m[1]), ""
		switch name {
		case "five hour":
			name, window = "5-hour", "PT5H"
		case "weekly":
			window = "P7D"
		}
		models := group
		if s := " models"; strings.HasSuffix(strings.ToLower(group), s) {
			models = group[:len(group)-len(s)]
		}
		meter := usageMeter{
			MeterID:     id + "_" + notID.ReplaceAllString(name, "_"),
			Label:       models + " " + name + " limit",
			UsedPercent: math.Round((100-left)*100) / 100,
			Window:      window, ResetsAt: usageReset(m[3], loc), Status: "ok",
		}
		switch {
		case left <= 0:
			meter.Status, p.State = "exceeded", "exhausted"
		case left <= 20:
			meter.Status = "warning"
		}
		p.Meters = append(p.Meters, meter)
	}
	return pools
}

// usageReset reads a time such as "2027-01-02 22:36 UTC"; "" if its zone is
// neither UTC nor the agent's own, as its offset is then unknown.
func usageReset(v string, loc *time.Location) string {
	t, err := time.ParseInLocation("2006-01-02 15:04 MST", v, loc)
	if err != nil || t.Location() != loc && t.Location() != time.UTC {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
