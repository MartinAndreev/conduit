package schedules

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParsedCron represents a validated standard 5-field cron schedule:
// minute (0-59), hour (0-23), day-of-month (1-31), month (1-12), day-of-week (0-6, 0=Sun).
type ParsedCron struct {
	Minute      [60]bool
	Hour        [24]bool
	DayOfMonth  [32]bool // 1..31
	Month       [13]bool // 1..12
	DayOfWeek   [7]bool  // 0..6
	domWildcard bool
	dowWildcard bool
}

// ParseCron parses and validates a standard 5-field cron expression (or common
// macros @hourly, @daily, @weekly, @monthly, @yearly).
func ParseCron(expr string) (ParsedCron, error) {
	trimmed := strings.TrimSpace(expr)
	switch strings.ToLower(trimmed) {
	case "@hourly":
		trimmed = "0 * * * *"
	case "@daily", "@midnight":
		trimmed = "0 0 * * *"
	case "@weekly":
		trimmed = "0 0 * * 0"
	case "@monthly":
		trimmed = "0 0 1 * *"
	case "@yearly", "@annually":
		trimmed = "0 0 1 1 *"
	}
	fields := strings.Fields(trimmed)
	if len(fields) != 5 {
		return ParsedCron{}, fmt.Errorf("cron expression must have 5 fields (got %d)", len(fields))
	}
	var out ParsedCron
	out.domWildcard = fields[2] == "*"
	out.dowWildcard = fields[4] == "*"

	if err := parseCronField(fields[0], 0, 59, false, out.Minute[:]); err != nil {
		return ParsedCron{}, fmt.Errorf("invalid cron minute: %w", err)
	}
	if err := parseCronField(fields[1], 0, 23, false, out.Hour[:]); err != nil {
		return ParsedCron{}, fmt.Errorf("invalid cron hour: %w", err)
	}
	if err := parseCronField(fields[2], 1, 31, false, out.DayOfMonth[:]); err != nil {
		return ParsedCron{}, fmt.Errorf("invalid cron day-of-month: %w", err)
	}
	if err := parseCronField(fields[3], 1, 12, false, out.Month[:]); err != nil {
		return ParsedCron{}, fmt.Errorf("invalid cron month: %w", err)
	}
	if err := parseCronField(fields[4], 0, 7, true, out.DayOfWeek[:]); err != nil {
		return ParsedCron{}, fmt.Errorf("invalid cron day-of-week: %w", err)
	}
	return out, nil
}

// Next returns the first timestamp strictly after `after` (in `loc`) matching the cron expression.
// Search is bounded to 5 years (to cleanly cover leap-day schedules like Feb 29).
func (c ParsedCron) Next(after time.Time, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.UTC
	}
	t := after.In(loc).Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)

	for !t.After(limit) {
		if !c.Month[int(t.Month())] {
			// Advance to the 1st of the next month at 00:00.
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.matchesDay(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
			continue
		}
		if !c.Hour[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, loc)
			continue
		}
		if !c.Minute[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		// Guard against DST fall-back duplicates landing <= after in UTC.
		if !t.After(after) {
			t = t.Add(time.Minute)
			continue
		}
		return t.UTC(), true
	}
	return time.Time{}, false
}

func (c ParsedCron) matchesDay(t time.Time) bool {
	domMatch := c.DayOfMonth[t.Day()]
	dowMatch := c.DayOfWeek[int(t.Weekday())]
	// Standard Vixie cron semantics: when both DOM and DOW are restricted,
	// either matching satisfies the day predicate; otherwise both must match.
	if !c.domWildcard && !c.dowWildcard {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

func parseCronField(field string, minVal, maxVal int, wrapSevenToZero bool, dst []bool) error {
	if field == "" {
		return fmt.Errorf("empty field")
	}
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty list entry in %q", field)
		}
		step := 1
		rangeExpr := part
		if strings.Contains(part, "/") {
			pieces := strings.Split(part, "/")
			if len(pieces) != 2 {
				return fmt.Errorf("invalid step expression %q", part)
			}
			s, err := strconv.Atoi(pieces[1])
			if err != nil || s <= 0 {
				return fmt.Errorf("step must be positive integer in %q", part)
			}
			step = s
			rangeExpr = pieces[0]
		}

		start, end := minVal, maxVal
		if wrapSevenToZero && maxVal == 7 && rangeExpr == "*" {
			end = 6
		}
		if rangeExpr != "*" {
			if strings.Contains(rangeExpr, "-") {
				bounds := strings.Split(rangeExpr, "-")
				if len(bounds) != 2 {
					return fmt.Errorf("invalid range %q", rangeExpr)
				}
				lo, err1 := strconv.Atoi(bounds[0])
				hi, err2 := strconv.Atoi(bounds[1])
				if err1 != nil || err2 != nil || lo < minVal || hi > maxVal || lo > hi {
					return fmt.Errorf("range %q out of bounds [%d,%d]", rangeExpr, minVal, maxVal)
				}
				start, end = lo, hi
			} else {
				val, err := strconv.Atoi(rangeExpr)
				if err != nil || val < minVal || val > maxVal {
					return fmt.Errorf("value %q out of bounds [%d,%d]", rangeExpr, minVal, maxVal)
				}
				start = val
				if strings.Contains(part, "/") {
					end = maxVal
					if wrapSevenToZero && end == 7 {
						end = 6
					}
				} else {
					end = val
				}
			}
		}

		for v := start; v <= end; v += step {
			idx := v
			if wrapSevenToZero && idx == 7 {
				idx = 0
			}
			if idx < 0 || idx >= len(dst) {
				return fmt.Errorf("value %d out of range", v)
			}
			dst[idx] = true
		}
	}
	return nil
}
