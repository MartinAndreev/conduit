package execution

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// RateLimitInfo describes a structured provider quota/rate-limit failure
// detected during a harness turn, along with parsed reset timing and actionable
// recovery guidance for chat and orchestration.
type RateLimitInfo struct {
	Limited           bool       `json:"limited"`
	ProviderName      string     `json:"provider_name,omitempty"`
	Code              string     `json:"code,omitempty"`
	ResetsAt          *time.Time `json:"resets_at,omitempty"`
	RetryAfterSeconds int64      `json:"retry_after_seconds,omitempty"`
	Reason            string     `json:"reason,omitempty"`
	Guidance          string     `json:"guidance,omitempty"`
}

var (
	reRFC3339       = regexp.MustCompile(`\b20\d{2}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})\b`)
	reRetryAfterSec = regexp.MustCompile(`(?i)(?:retry[- ]?after|try again in|wait)\s+(\d+)\s*(?:s|sec|secs|second|seconds)\b`)
	reResetsInHM    = regexp.MustCompile(`(?i)(?:resets?|try again|available)\s+in\s+(?:(\d+)\s*d(?:ays?)?\s*)?(?:(\d+)\s*h(?:ours?|rs?)?\s*)?(?:(\d+)\s*m(?:in(?:utes?|s)?)?\b)?`)
)

// ClassifyRateLimit deterministically evaluates native turn errors and terminal
// reasons for provider rate-limit / quota exhaustion conditions.
func ClassifyRateLimit(providerName, errText, nativeCode string, now time.Time) RateLimitInfo {
	combined := strings.TrimSpace(errText + " " + nativeCode)
	if combined == "" {
		return RateLimitInfo{}
	}
	lower := strings.ToLower(combined)

	matched := false
	code := "rate_limited"
	switch {
	case strings.Contains(lower, "usage_limit") || strings.Contains(lower, "usage limit") || strings.Contains(lower, "quota exceeded") || strings.Contains(lower, "quota_exceeded") || strings.Contains(lower, "spending cap") || strings.Contains(lower, "weekly limit") || strings.Contains(lower, "5-hour limit") || strings.Contains(lower, "session limit"):
		matched = true
		code = "quota_exhausted"
	case strings.Contains(lower, "rate_limit") || strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many requests") || strings.Contains(lower, "http 429") || strings.Contains(lower, "status 429") || strings.Contains(lower, "error 429") || strings.Contains(lower, "429 too many"):
		matched = true
		code = "rate_limited"
	case strings.Contains(lower, "overloaded_error") || strings.Contains(lower, "overloaded") && strings.Contains(lower, "529"):
		matched = true
		code = "provider_overloaded"
	}
	if !matched {
		return RateLimitInfo{}
	}

	nowUTC := now.UTC()
	var resetsAt *time.Time
	var retrySec int64

	if match := reRFC3339.FindString(combined); match != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, match); err == nil {
			u := parsed.UTC()
			resetsAt = &u
			if delta := int64(u.Sub(nowUTC).Seconds()); delta > 0 {
				retrySec = delta
			}
		}
	}
	if resetsAt == nil {
		if m := reRetryAfterSec.FindStringSubmatch(combined); len(m) == 2 {
			if sec, err := strconv.ParseInt(m[1], 10, 64); err == nil && sec > 0 {
				retrySec = sec
				t := nowUTC.Add(time.Duration(sec) * time.Second)
				resetsAt = &t
			}
		}
	}
	if resetsAt == nil {
		if m := reResetsInHM.FindStringSubmatch(combined); len(m) == 4 {
			days, _ := strconv.Atoi(m[1])
			hours, _ := strconv.Atoi(m[2])
			mins, _ := strconv.Atoi(m[3])
			total := time.Duration(days)*24*time.Hour + time.Duration(hours)*time.Hour + time.Duration(mins)*time.Minute
			if total > 0 {
				retrySec = int64(total.Seconds())
				t := nowUTC.Add(total)
				resetsAt = &t
			}
		}
	}

	provLabel := strings.TrimSpace(providerName)
	if provLabel == "" {
		provLabel = "provider"
	}
	guidance := fmt.Sprintf("Rate limit reached on %s. Switch this bot to another harness/model in Settings or retry after the limit resets.", provLabel)
	if resetsAt != nil {
		guidance = fmt.Sprintf("Rate limit reached on %s (resets at %s). Send /resume after reset or switch this bot to a secondary harness.", provLabel, resetsAt.Format(time.RFC3339))
	}

	reason := strings.TrimSpace(errText)
	if len(reason) > 240 {
		reason = reason[:240] + "…"
	}
	return RateLimitInfo{
		Limited:           true,
		ProviderName:      provLabel,
		Code:              code,
		ResetsAt:          resetsAt,
		RetryAfterSeconds: retrySec,
		Reason:            reason,
		Guidance:          guidance,
	}
}
