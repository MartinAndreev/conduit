package pluginsinfra

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"sync"

	credrules "github.com/MartinAndreev/conduit/internal/credentials/rules"
	"github.com/MartinAndreev/conduit/internal/lockscope"
	"github.com/MartinAndreev/conduit/internal/plugins"
)

const (
	maxErrorChars = 2000
	// Of a secret with several lines, such as a private key, each line of this
	// length is hidden too, because logs come line by line.
	minSecretLine = 16
)

// redactor hides the secrets of one process in all that comes out of it. A
// secret stays known until the process ends, also after its connection closes.
type redactor struct {
	mu    sync.Mutex
	forms []string
}

func newRedactor(secrets []string) *redactor {
	r := &redactor{}
	r.add(secrets...)
	return r
}

func (r *redactor) add(secrets ...string) {
	var forms []string
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		forms = append(forms, secretForms(secret)...)
		if lines := strings.Split(secret, "\n"); len(lines) > 1 {
			for _, line := range lines {
				if line = strings.TrimSpace(line); len(line) >= minSecretLine {
					forms = append(forms, line)
				}
			}
		}
	}
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		all := slices.Concat(r.forms, forms)
		// The longest first: a shorter one can be a part of it.
		slices.SortFunc(all, func(a, b string) int {
			if len(a) != len(b) {
				return len(b) - len(a)
			}
			return strings.Compare(a, b)
		})
		r.forms = slices.Compact(all)
		return nil
	})
}

func secretForms(secret string) []string {
	raw := []byte(secret)
	quoted, _ := json.Marshal(secret)
	return []string{
		secret,
		strings.Trim(string(quoted), `"`),
		url.QueryEscape(secret),
		url.PathEscape(secret),
		base64.StdEncoding.EncodeToString(raw),
		base64.RawStdEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw),
		base64.RawURLEncoding.EncodeToString(raw),
	}
}

func (r *redactor) known() []string {
	var forms []string
	_ = lockscope.WithMutexLock(&r.mu, func() error {
		forms = r.forms
		return nil
	})
	return forms
}

func (r *redactor) text(s string) string { return credrules.RedactSecrets(s, r.known()...) }

func hideKnown(s string, forms []string) string {
	for _, form := range forms {
		if len(form) >= 4 {
			s = strings.ReplaceAll(s, form, credrules.RedactedPlaceholder)
		}
	}
	return s
}

// json hides the secrets in all strings of a JSON value. A value without them
// comes back byte for byte.
func (r *redactor) json(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	forms := r.known()
	if len(forms) == 0 {
		return raw, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	value, changed := hideInValue(value, forms)
	if !changed {
		return raw, nil
	}
	return json.Marshal(value)
}

func hideInValue(value any, forms []string) (any, bool) {
	switch v := value.(type) {
	case string:
		clean := hideKnown(v, forms)
		return clean, clean != v
	case json.Number:
		if clean := hideKnown(v.String(), forms); clean != v.String() {
			return clean, true
		}
	case []any:
		changed := false
		for i, item := range v {
			clean, hit := hideInValue(item, forms)
			v[i], changed = clean, changed || hit
		}
		return v, changed
	case map[string]any:
		out := make(map[string]any, len(v))
		changed := false
		for key, item := range v {
			cleanKey := hideKnown(key, forms)
			clean, hit := hideInValue(item, forms)
			out[cleanKey], changed = clean, changed || hit || cleanKey != key
		}
		return out, changed
	}
	return value, false
}

// err hides the secrets in an error and keeps its code and its cause.
func (r *redactor) err(err error) error {
	call, ok := err.(*plugins.CallError)
	if !ok {
		return credrules.SanitizeError(err, r.known()...)
	}
	clean := *call
	clean.Message = truncate(r.text(call.Message), maxErrorChars)
	data, dataErr := r.json(call.Data)
	if dataErr != nil || len(data) > maxErrorChars {
		data = nil
	}
	clean.Data = data
	return &clean
}

func truncate(s string, limit int) string {
	if runes := []rune(s); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return s
}
