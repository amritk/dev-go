// File generated from our OpenAPI spec by Scalar. See README.md for details.

package requestconfig

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/amritk/dev-go/internal/redact"
)

// serverVariable is one `{name}` placeholder of a templated environment URL: the client
// setting that fills it, and what fills it when that setting is unset.
type serverVariable struct {
	// value is the client setting's current value; "" when it is unset or no setting fills it.
	value string
	// fallback is the configured or documented default. It is the URL this SDK addresses when
	// the setting is unset, so it is not held to the rules a caller's value is.
	fallback string
	// option and env name the setting in errors; both are "" when no setting fills the variable.
	option string
	env    string
}

// serverVariables returns every placeholder the SDK's templated environment URLs carry,
// read from cfg after all of a request's options were applied.
func (cfg *RequestConfig) serverVariables() map[string]serverVariable {
	return map[string]serverVariable{
		"path": {fallback: ""},
	}
}

// WithDefaultBaseURLTemplate returns a RequestOption that sets the client's default base URL
// to a template whose `{name}` placeholders the client settings fill.
//
// Nothing is parsed here: the client setting that fills a placeholder can be applied after this
// option, and a base URL set with WithBaseURL never needs the template at all, so the template is
// filled and parsed only when a request is sent without one.
func WithDefaultBaseURLTemplate(template string) RequestOption {
	return RequestOptionFunc(func(r *RequestConfig) error {
		r.DefaultBaseURLTemplate = template
		// A template selected after a plain default replaces it, as a second
		// WithDefaultBaseURL would; an operation's own server, applied later, still wins.
		r.DefaultBaseURL = nil
		return nil
	})
}

// resolveDefaultBaseURLTemplate fills and parses the default base URL template into
// DefaultBaseURL when the request has neither a base URL nor a plain default one.
func (cfg *RequestConfig) resolveDefaultBaseURLTemplate() error {
	if cfg.BaseURL != nil || cfg.DefaultBaseURL != nil || cfg.DefaultBaseURLTemplate == "" {
		return nil
	}
	filled, err := fillServerURL(cfg.DefaultBaseURLTemplate, cfg.serverVariables())
	if err != nil {
		return err
	}
	u, err := url.Parse(filled)
	if err != nil {
		// The parse error quotes the URL; a credential in it is masked like any printed one.
		return redact.URLError(err)
	}
	cfg.DefaultBaseURL = u
	return nil
}

// serverURLPlaceholder matches one `{name}` placeholder of a server URL template.
var serverURLPlaceholder = regexp.MustCompile(`\{([^{}]+)\}`)

// serverURLHostValue is a value allowed in a host label in front of a fixed `.` or `-`: one DNS
// label. Without a `.` it cannot add a label that moves the request under another domain, and
// without `/`, `@`, `:`, `?` or `#` it cannot end the host early, turn the real host into
// userinfo, or push the rest of the URL into a path, query or fragment. A value that has to
// name a whole host belongs in WithBaseURL instead.
var serverURLHostValue = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// serverURLSchemeEnd returns where the `://` that ends a URL's scheme starts, or -1 when it has
// none. Only a `://` before the first `/`, `?` or `#` counts: one in the path or query
// (`?next=https://x`) names no scheme.
func serverURLSchemeEnd(u string) int {
	start := strings.Index(u, "://")
	if start < 0 {
		return -1
	}
	if i := strings.IndexAny(u, "/?#"); i >= 0 && i < start {
		return -1
	}
	return start
}

// serverURLAuthorityEnd returns where a URL's scheme and authority end: the first `/`, `?` or `#`
// after its `://`, or 0 when it has no scheme.
func serverURLAuthorityEnd(u string, start int) int {
	if start < 0 {
		return 0
	}
	if i := strings.IndexAny(u[start+3:], "/?#"); i >= 0 {
		return start + 3 + i
	}
	return len(u)
}

// serverURLSpan is where one placeholder's default lands in the URL the defaults name.
type serverURLSpan struct{ from, to int }

// fillServerURL fills the `{name}` placeholders of a server URL template.
//
// An unset setting takes its default, and without one fails, naming the option and its env var.
// A caller's value is judged by the part of the URL its placeholder's default fills in the URL
// every default names, never by the template's spelling: a default can supply the `:` or `//`
// itself (`{scheme}//{host}`), and a placeholder name can hold `/`. A value whose default spans
// more than one part (`{serverUrl}`) is refused. In the scheme it can only be `https`. In the
// host it must be one DNS label in front of a `.` or `-` (`{region}.api.example.com`), or digits
// after a `:` for the port; it is refused when it would open the host, when the host is an IPv6
// literal, or when its default holds a separator. Glued to the end of the host
// (`https://api.example.com{basePath}`) it must be a path starting with `/`. Anywhere else it is
// escaped as one component, and `.` or `..` fails, because the URL parser would resolve either
// into a different path. So no setting can move a request, and the credentials on it, to a host
// the template does not name.
func fillServerURL(template string, variables map[string]serverVariable) (string, error) {
	matches := serverURLPlaceholder.FindAllStringSubmatchIndex(template, -1)
	// The URL the defaults name, with where each placeholder's default lands in it.
	var defaults strings.Builder
	spans := make([]serverURLSpan, len(matches))
	last := 0
	for i, m := range matches {
		defaults.WriteString(template[last:m[0]])
		from := defaults.Len()
		defaults.WriteString(variables[template[m[2]:m[3]]].fallback)
		spans[i] = serverURLSpan{from, defaults.Len()}
		last = m[1]
	}
	defaults.WriteString(template[last:])
	base := defaults.String()
	start := serverURLSchemeEnd(base)
	end := serverURLAuthorityEnd(base, start)

	var b strings.Builder
	last = 0
	for i, m := range matches {
		name := template[m[2]:m[3]]
		b.WriteString(template[last:m[0]])
		last = m[1]
		value, err := serverURLValue(base, name, variables[name], spans[i], start, end)
		if err != nil {
			return "", err
		}
		b.WriteString(value)
	}
	b.WriteString(template[last:])
	return b.String(), nil
}

// serverURLValue returns what replaces one placeholder, checked against the part of base (the URL
// the defaults name) that its default fills.
func serverURLValue(base, name string, variable serverVariable, span serverURLSpan, start, end int) (string, error) {
	value := variable.value
	if value == "" {
		if variable.fallback != "" {
			return variable.fallback, nil
		}
		if variable.option == "" {
			return "", fmt.Errorf("requestconfig: the API URL needs a value for its {%s} variable, which no client option sets; set option.WithBaseURL instead", name)
		}
		if variable.env == "" {
			return "", fmt.Errorf("requestconfig: the %s client option is required by this request; pass %s(...) to the client", variable.option, variable.option)
		}
		return "", fmt.Errorf("requestconfig: the %s client option is required by this request; either set the %s environment variable, or pass %s(...) to the client", variable.option, variable.env, variable.option)
	}
	// Restating the default is not a new value, and the default is not held to these rules.
	if value == variable.fallback {
		return value, nil
	}
	before, after := byte(0), byte(0)
	if span.from > 0 {
		before = base[span.from-1]
	}
	if span.to < len(base) {
		after = base[span.to]
	}
	switch {
	case start >= 0 && span.to <= start:
		// A value in the scheme can only select https: `http` would send the client's credentials
		// in cleartext, and a caller who means another scheme names the whole URL with WithBaseURL.
		if value != "https" {
			return "", fmt.Errorf("requestconfig: the %s client option can only select the https scheme; set option.WithBaseURL instead", variable.option)
		}
		return value, nil
	case start >= 0 && span.from >= start+3 && span.to <= end && (span.from < end || span.from == start+3 || before == ':'):
		// An empty default at the end of the authority is still in it when it opens the host
		// (`https://{host}/v1`, the whole host) or follows the port's `:`; otherwise it is glued to
		// the host's end and handled as a path below.
		// A host written as an IPv6 literal (`[fe80::{x}]`) has no label a value could be confined
		// to, so no part of its authority takes a caller value.
		if strings.Contains(base[start+3:end], "[") {
			return "", fmt.Errorf("requestconfig: the %s client option fills part of an API host written as an IPv6 address, which no value can be checked in; set option.WithBaseURL instead", variable.option)
		}
		// A default that supplies a separator (`x@api.example.com` after a `:`) splits the
		// authority differently from any value allowed here, so replacing it could move the host.
		if strings.ContainsAny(base[span.from:span.to], "@:[]/?#") {
			return "", fmt.Errorf("requestconfig: the %s client option replaces a default that shapes the API host, which no value can be checked in; set option.WithBaseURL instead", variable.option)
		}
		if before == ':' {
			if strings.Trim(value, "0123456789") != "" {
				return "", fmt.Errorf("requestconfig: the %s client option fills the API port, so it may only contain digits", variable.option)
			}
			return value, nil
		}
		// One label in front of a fixed `.` or `-` cannot name another domain; a placeholder
		// that ends the host, or sits before userinfo's `@` or the port, could.
		if after != '.' && after != '-' {
			return "", fmt.Errorf("requestconfig: the %s client option fills a part of the API host that no value can be checked in; set option.WithBaseURL instead", variable.option)
		}
		if !serverURLHostValue.MatchString(value) {
			return "", fmt.Errorf("requestconfig: the %s client option fills part of the API host, so it may only contain letters, digits and '-'", variable.option)
		}
		return value, nil
	case start >= 0 && span.from == start+3:
		// It opens the host but its default does not (`https://{basePath}` with `/v1`): a value
		// there would be the host itself.
		return "", fmt.Errorf("requestconfig: the %s client option fills the start of the API host, which no value can be checked in; set option.WithBaseURL instead", variable.option)
	case span.from == end && end > 0 && before != '/':
		// Glued to the end of the host, only a path that starts a segment of its own can go there.
		if !strings.HasPrefix(value, "/") {
			return "", fmt.Errorf("requestconfig: the %s client option continues the API host, so it must be a path starting with '/'", variable.option)
		}
		segments := strings.Split(value, "/")
		for i, segment := range segments {
			if i > 0 && (segment == "" || segment == "." || segment == "..") {
				return "", fmt.Errorf("requestconfig: the %s client option cannot contain an empty, '.' or '..' path segment", variable.option)
			}
			segments[i] = escapeServerURLComponent(segment)
		}
		return strings.Join(segments, "/"), nil
	case span.from >= end && (end > 0 || before == '/'):
		if value == "." || value == ".." {
			return "", fmt.Errorf("requestconfig: the %s client option cannot be '.' or '..'", variable.option)
		}
		return escapeServerURLComponent(value), nil
	default:
		// The default spans more than one part of the URL (`{serverUrl}`), or the URL has no
		// scheme to place it against: no single rule can check a value there.
		return "", fmt.Errorf("requestconfig: the %s client option names more of the API URL than can be checked; set option.WithBaseURL instead", variable.option)
	}
}

// escapeServerURLComponent escapes a value as encodeURIComponent would, or stricter: everything but
// letters, digits and `-_.~`. url.PathEscape is not enough, because it leaves `&`, `=`, `+`, `$`,
// `:` and `@` alone, and a value filled into a query-bearing template could add a parameter.
func escapeServerURLComponent(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}
