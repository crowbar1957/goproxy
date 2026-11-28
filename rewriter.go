package main

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/publicsuffix"
)

var (
	cssDoublePattern = regexp.MustCompile(`(?i)url\(\s*"([^"]*)"`)
	cssSinglePattern = regexp.MustCompile(`(?i)url\(\s*'([^']*)'`)
	cssPlainPattern  = regexp.MustCompile(`(?i)url\(([^)]+)\)`)
)

type Rewriter struct {
	htmlBaseURL string
}

type rewriteContext struct {
	baseURL    *url.URL
	host       string
	routePrefix string
}

func NewRewriter(htmlBaseURL string) *Rewriter {
	return &Rewriter{htmlBaseURL: strings.TrimRight(htmlBaseURL, "/")}
}

func (r *Rewriter) Rewrite(body []byte, target *url.URL, policy RoutePolicy, markup bool) []byte {
	if target == nil || target.Scheme == "" || target.Host == "" {
		return body
	}
	context := rewriteContext{
		baseURL:     target,
		host:        target.Hostname(),
		routePrefix: policy.PathPrefix,
	}
	content := string(body)
	if markup {
		content = r.rewriteMarkupAttributes(content, context)
	}
	return []byte(r.rewriteCSSURLs(content, context))
}

func (r *Rewriter) rewriteMarkupAttributes(markup string, context rewriteContext) string {
	var rewritten strings.Builder
	rewritten.Grow(len(markup))
	cursor := 0
	for cursor < len(markup) {
		relativeStart := strings.IndexByte(markup[cursor:], '<')
		if relativeStart < 0 {
			rewritten.WriteString(markup[cursor:])
			break
		}
		tagStart := cursor + relativeStart
		rewritten.WriteString(markup[cursor:tagStart])
		tagEnd, isStartTag := findMarkupTagEnd(markup, tagStart)
		if tagEnd < 0 {
			rewritten.WriteString(markup[tagStart:])
			break
		}
		tag := markup[tagStart:tagEnd]
		if isStartTag {
			tag = r.rewriteTagAttributes(tag, context)
		}
		rewritten.WriteString(tag)
		cursor = tagEnd
	}
	return rewritten.String()
}

func findMarkupTagEnd(markup string, tagStart int) (int, bool) {
	if tagStart+1 >= len(markup) {
		return -1, false
	}
	remaining := markup[tagStart:]
	switch {
	case strings.HasPrefix(remaining, "<!--"):
		if index := strings.Index(remaining[4:], "-->"); index >= 0 {
			return tagStart + 4 + index + len("-->"), false
		}
		return -1, false
	case strings.HasPrefix(remaining, "<![CDATA["):
		if index := strings.Index(remaining[9:], "]]>"); index >= 0 {
			return tagStart + 9 + index + len("]]>") , false
		}
		return -1, false
	case strings.HasPrefix(remaining, "<?"):
		if index := strings.Index(remaining[2:], "?>"); index >= 0 {
			return tagStart + 2 + index + len("?>"), false
		}
		return -1, false
	}
	next := markup[tagStart+1]
	if next == '/' || next == '!' {
		return findQuotedTagEnd(markup, tagStart+2), false
	}
	if !isMarkupNameStart(next) {
		return tagStart + 1, false
	}
	return findQuotedTagEnd(markup, tagStart+2), true
}

func findQuotedTagEnd(markup string, start int) int {
	var quote byte
	for index := start; index < len(markup); index++ {
		current := markup[index]
		if quote != 0 {
			if current == quote {
				quote = 0
			}
			continue
		}
		if current == '\'' || current == '"' {
			quote = current
			continue
		}
		if current == '>' {
			return index + 1
		}
	}
	return -1
}

func isMarkupNameStart(value byte) bool {
	return value == ':' || value == '_' || value >= 0x80 ||
		(value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z')
}

func isMarkupSpace(value byte) bool {
	switch value {
	case ' ', '\t', '\n', '\r', '\f':
		return true
	default:
		return false
	}
}

func (r *Rewriter) rewriteTagAttributes(tag string, context rewriteContext) string {
	index := 1
	for index < len(tag) && !isMarkupSpace(tag[index]) && tag[index] != '/' && tag[index] != '>' {
		index++
	}
	var rewritten strings.Builder
	rewritten.Grow(len(tag))
	lastWritten, changed := 0, false
	for index < len(tag) {
		for index < len(tag) && isMarkupSpace(tag[index]) {
			index++
		}
		if index >= len(tag) || tag[index] == '>' || (tag[index] == '/' && index+1 < len(tag) && tag[index+1] == '>') {
			break
		}
		attributeStart := index
		for index < len(tag) && !isMarkupSpace(tag[index]) && tag[index] != '=' && tag[index] != '>' && tag[index] != '/' {
			index++
		}
		if index == attributeStart {
			index++
			continue
		}
		for index < len(tag) && isMarkupSpace(tag[index]) {
			index++
		}
		if index >= len(tag) || tag[index] != '=' {
			continue
		}
		index++
		for index < len(tag) && isMarkupSpace(tag[index]) {
			index++
		}
		if index >= len(tag) {
			break
		}
		valueStart, valueEnd := index, index
		if tag[index] == '\'' || tag[index] == '"' {
			quote := tag[index]
			valueStart++
			valueEnd = valueStart
			for valueEnd < len(tag) && tag[valueEnd] != quote {
				valueEnd++
			}
			if valueEnd >= len(tag) {
				break
			}
			index = valueEnd + 1
		} else {
			for valueEnd < len(tag) && !isMarkupSpace(tag[valueEnd]) && tag[valueEnd] != '>' &&
				!(tag[valueEnd] == '/' && valueEnd+1 < len(tag) && tag[valueEnd+1] == '>') {
				valueEnd++
			}
			index = valueEnd
		}
		newValue, valueChanged := r.rewriteAttributeValue(tag[valueStart:valueEnd], context)
		if !valueChanged {
			continue
		}
		rewritten.WriteString(tag[lastWritten:valueStart])
		rewritten.WriteString(newValue)
		lastWritten, changed = valueEnd, true
	}
	if !changed {
		return tag
	}
	rewritten.WriteString(tag[lastWritten:])
	return rewritten.String()
}

func (r *Rewriter) rewriteAttributeValue(value string, context rewriteContext) (string, bool) {
	prefixEnd := len(value)
	for index := 0; index < len(value); index++ {
		if isMarkupSpace(value[index]) {
			prefixEnd = index
			break
		}
	}
	prefix := value[:prefixEnd]
	normalized, ok := r.normalizeAttributePath(prefix, context)
	if !ok {
		return value, false
	}
	rewritten, changed := r.rewriteURL(normalized, context)
	if !changed {
		return value, false
	}
	return rewritten + value[prefixEnd:], true
}

func (r *Rewriter) normalizeAttributePath(value string, context rewriteContext) (string, bool) {
	if value == "" || strings.HasPrefix(value, r.htmlBaseURL+"/") ||
		strings.HasPrefix(value, "#") || strings.HasPrefix(value, "?") {
		return value, false
	}
	if hasRequestHostPathPrefix(value, context.host) {
		return context.baseURL.Scheme + "://" + value, true
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return value, false
	}
	if parsed.IsAbs() {
		if isHTTPURL(parsed) && sameRequestHost(parsed.Hostname(), context.host) {
			return value, true
		}
		return value, false
	}
	if parsed.Host != "" {
		if sameRequestHost(parsed.Hostname(), context.host) {
			return value, true
		}
		return value, false
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "./") || strings.HasPrefix(value, "../") {
		return value, true
	}
	return value, false
}

func hasRequestHostPathPrefix(value, requestHostname string) bool {
	slashIndex := strings.IndexByte(value, '/')
	if slashIndex <= 0 {
		return false
	}
	authority := value[:slashIndex]
	parsed, err := url.Parse("//" + authority)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Host != authority {
		return false
	}
	return sameRequestHost(parsed.Hostname(), requestHostname)
}

func isHTTPURL(value *url.URL) bool {
	return (strings.EqualFold(value.Scheme, "http") || strings.EqualFold(value.Scheme, "https")) && value.Host != ""
}

func sameRequestHost(left, right string) bool {
	left = normalizeHostname(left)
	right = normalizeHostname(right)
	if left == "" || right == "" {
		return false
	}
	if left == right {
		return true
	}
	leftDomain, leftOK := registrableDomain(left)
	rightDomain, rightOK := registrableDomain(right)
	return leftOK && rightOK && leftDomain == rightDomain
}

func normalizeHostname(value string) string {
	return strings.ToLower(strings.TrimSuffix(value, "."))
}

func registrableDomain(hostname string) (string, bool) {
	if net.ParseIP(hostname) != nil {
		return "", false
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(hostname)
	if err != nil {
		return "", false
	}
	return strings.ToLower(domain), true
}

func (r *Rewriter) rewriteURL(value string, context rewriteContext) (string, bool) {
	lowerValue := strings.ToLower(value)
	if value == "" || strings.HasPrefix(value, "#") || strings.HasPrefix(value, "?") ||
		strings.HasPrefix(lowerValue, "javascript:") || lowerValue == "about:blank" ||
		strings.HasPrefix(value, r.htmlBaseURL+"/") {
		return value, false
	}
	reference, err := url.Parse(value)
	if err != nil {
		return value, false
	}
	if reference.IsAbs() {
		if !isHTTPURL(reference) || !sameRequestHost(reference.Hostname(), context.host) {
			return value, false
		}
	} else if reference.Host != "" && !sameRequestHost(reference.Hostname(), context.host) {
		return value, false
	}
	resolved := context.baseURL.ResolveReference(reference)
	if !isHTTPURL(resolved) {
		return value, false
	}
	resolved.Scheme = strings.ToLower(resolved.Scheme)
	return r.htmlBaseURL + "/" + context.routePrefix + resolved.String(), true
}

func (r *Rewriter) rewriteCSSURLs(css string, context rewriteContext) string {
	css = r.rewriteQuotedCSSURL(css, cssDoublePattern, `url("`, `"`, context)
	css = r.rewriteQuotedCSSURL(css, cssSinglePattern, "url('", "'", context)
	return cssPlainPattern.ReplaceAllStringFunc(css, func(match string) string {
		parts := cssPlainPattern.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		value := strings.TrimSpace(parts[1])
		if value == "" || value[0] == '\'' || value[0] == '"' {
			return match
		}
		rewritten, changed := r.rewriteURL(value, context)
		if !changed {
			return match
		}
		return "url(" + rewritten + ")"
	})
}

func (r *Rewriter) rewriteQuotedCSSURL(css string, pattern *regexp.Regexp, prefix, suffix string, context rewriteContext) string {
	return pattern.ReplaceAllStringFunc(css, func(match string) string {
		parts := pattern.FindStringSubmatch(match)
		if len(parts) != 2 {
			return match
		}
		rewritten, changed := r.rewriteURL(parts[1], context)
		if !changed {
			return match
		}
		return prefix + rewritten + suffix
	})
}
