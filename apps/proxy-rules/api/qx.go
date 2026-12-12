package handler

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/QiYuOr2/labs/proxy-rules/pkg/qxleak"
	"github.com/QiYuOr2/labs/proxy-rules/serve"
)

const parserURL = "https://raw.githubusercontent.com/KOP-XIAO/QuantumultX/master/Scripts/resource-parser.js"

// MergeQuantumultX copies DNS and nodes from subscription into base.
// Policies, filters, rewrites, and the certificate section of base are kept.
// sourceURL is used only when the subscription does not already contain nodes.
func MergeQuantumultX(base, subscription, sourceURL string) (string, error) {
	if strings.TrimSpace(base) == "" {
		return "", fmt.Errorf("规则配置是空的")
	}
	if serve.LooksLikeHTML(subscription) && strings.TrimSpace(sourceURL) == "" {
		return "", fmt.Errorf("配置不是订阅")
	}
	local, remote, dns := serve.NodesForQuantumultX(subscription)
	if len(dns) == 0 {
		dns = clashDNS(normalize(subscription))
	}
	dns = mergeQXDNS(dns)
	if len(local) == 0 && len(remote) == 0 {
		if strings.TrimSpace(sourceURL) == "" {
			return "", fmt.Errorf("没有节点")
		}
		if err := screenURL(sourceURL); err != nil {
			return "", err
		}
		remote = []string{remoteLine(sourceURL)}
	}
	merged, err := replaceSection(base, "dns", strings.Join(dns, "\n"))
	if err != nil {
		return "", err
	}
	merged, err = replaceSection(merged, "server_local", strings.Join(local, "\n"))
	if err != nil {
		return "", err
	}
	merged, err = replaceSection(merged, "server_remote", strings.Join(remote, "\n"))
	if err != nil {
		return "", err
	}
	merged, err = ensureQXGeneral(merged, len(remote) > 0)
	if err != nil {
		return "", err
	}
	// List matching node names in each region policy. Quantumult X leaves a
	// server-tag-regex group empty when the pattern does not fit the whole tag,
	// then the warning icon appears and traffic falls through to DIRECT.
	return bindQXPolicies(merged, local)
}

func bindQXPolicies(config string, local []string) (string, error) {
	tags := qxPolicyTags(local)
	if len(tags) == 0 || !strings.Contains(config, "server-tag-regex=") {
		return config, nil
	}
	sections := splitSections(config)
	lines := sections["policy"]
	if len(lines) == 0 {
		return config, nil
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, bindQXPolicyLine(line, tags))
	}
	return replaceSection(config, "policy", strings.Join(out, "\n"))
}

func bindQXPolicyLine(line string, tags []string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
		return trimmed
	}
	kind, rest, ok := strings.Cut(trimmed, "=")
	if !ok {
		return trimmed
	}
	parts := splitCSV(rest)
	if len(parts) == 0 {
		return trimmed
	}
	var regex string
	var params []string
	var members []string
	for _, part := range parts[1:] {
		key, value, found := strings.Cut(part, "=")
		if found && isQXPolicyParam(key) {
			if strings.EqualFold(strings.TrimSpace(key), "server-tag-regex") {
				regex = strings.TrimSpace(value)
				continue
			}
			params = append(params, strings.TrimSpace(part))
			continue
		}
		members = append(members, part)
	}
	if regex == "" {
		return trimmed
	}
	matched := matchQXTags(regex, tags)
	if len(matched) == 0 {
		return trimmed
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(kind))
	b.WriteByte('=')
	b.WriteString(parts[0])
	for _, tag := range matched {
		b.WriteString(", ")
		b.WriteString(tag)
	}
	for _, member := range members {
		b.WriteString(", ")
		b.WriteString(member)
	}
	for _, param := range params {
		b.WriteString(", ")
		b.WriteString(param)
	}
	return b.String()
}

func isQXPolicyParam(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "server-tag-regex", "resource-tag-regex", "check-interval", "tolerance", "img-url", "alive-checking":
		return true
	default:
		return false
	}
}

func matchQXTags(pattern string, tags []string) []string {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil
	}
	var matched []string
	seen := map[string]bool{}
	for _, tag := range tags {
		if seen[tag] || !re.MatchString(tag) {
			continue
		}
		seen[tag] = true
		matched = append(matched, tag)
	}
	return matched
}

func qxPolicyTags(lines []string) []string {
	var tags []string
	seen := map[string]bool{}
	for _, line := range lines {
		tag, ok := qxServerTag(line)
		if !ok || seen[tag] || skipPolicyTag(tag) || strings.Contains(tag, ",") {
			continue
		}
		seen[tag] = true
		tags = append(tags, tag)
	}
	return tags
}

func qxServerTag(line string) (string, bool) {
	_, rest, ok := strings.Cut(line, "=")
	if !ok {
		return "", false
	}
	for _, part := range strings.Split(rest, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found || !strings.EqualFold(strings.TrimSpace(key), "tag") {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" || strings.ContainsAny(value, "\r\n") {
			return "", false
		}
		return value, true
	}
	return "", false
}

func skipPolicyTag(tag string) bool {
	lower := strings.ToLower(strings.TrimSpace(tag))
	if strings.HasPrefix(lower, "traffic:") || strings.HasPrefix(lower, "expire:") {
		return true
	}
	return strings.Contains(tag, "到期") || strings.Contains(tag, "剩余流量")
}

func extract(body string) (dns, local, remote []string) {
	sections := splitSections(body)
	if len(sections) > 0 {
		dns = filterDNS(sections["dns"])
		local = filterServers(sections["server_local"])
		remote = filterRemotes(sections["server_remote"])
		return dns, local, remote
	}
	return nil, filterServers(strings.Split(body, "\n")), nil
}

func splitSections(body string) map[string][]string {
	sections := make(map[string][]string)
	var name string
	found := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if isHeader(trimmed) {
			name = strings.ToLower(trimmed[1 : len(trimmed)-1])
			if _, ok := sections[name]; !ok {
				sections[name] = nil
			}
			found = true
			continue
		}
		if name != "" {
			sections[name] = append(sections[name], line)
		}
	}
	if !found {
		return nil
	}
	return sections
}

func isHeader(line string) bool {
	if len(line) < 3 || line[0] != '[' || line[len(line)-1] != ']' {
		return false
	}
	for _, r := range line[1 : len(line)-1] {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// mergeQXDNS keeps the leak block in front of a subscription's DNS lines.
// server=/example.com/system and server=system are dropped. no-system stays.
// Quantumult X allows only one doh-server line, so every DoH value (from the
// leak block and the subscription) is folded into a single comma-joined line.
func mergeQXDNS(lines []string) []string {
	var out []string
	seen := map[string]struct{}{}
	var doh []string
	dohSeen := map[string]struct{}{}
	addDoh := func(value string) {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			key := strings.ToLower(part)
			if _, ok := dohSeen[key]; ok {
				continue
			}
			dohSeen[key] = struct{}{}
			doh = append(doh, part)
		}
	}
	add := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" || qxDNSUsesSystem(line) {
			return
		}
		// DoH lines are merged into one line below, not kept as separate rows.
		switch {
		case strings.HasPrefix(line, "doh-server="):
			addDoh(strings.TrimPrefix(line, "doh-server="))
			return
		case strings.HasPrefix(line, "doh3-server="):
			addDoh(strings.TrimPrefix(line, "doh3-server="))
			return
		}
		key := strings.ToLower(line)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, line)
	}
	for _, line := range qxleak.QuantumultXDNS() {
		add(line)
	}
	for _, line := range lines {
		add(line)
	}
	if len(doh) > 0 {
		out = append(out, "doh-server="+strings.Join(doh, ","))
	}
	return out
}

func qxDNSUsesSystem(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "no-system" {
		return false
	}
	return strings.HasSuffix(lower, "=system") || strings.HasSuffix(lower, "/system")
}

// ensureQXGeneral adds fallback_udp_policy and dns_exclusion_list when the
// base does not already set them. An existing value is left as it is.
// withParser rewrites resource_parser_url once, matching the remote-node path.
func ensureQXGeneral(config string, withParser bool) (string, error) {
	if !withParser && !qxGeneralMissingLeak(config) {
		return config, nil
	}
	parsers := qxParserLines(config)
	general := ensureQXGeneralLines(sectionLines(config, "general"))
	if withParser {
		general = append(general, "resource_parser_url="+parserURL)
	} else {
		general = append(general, parsers...)
	}
	return replaceSection(config, "general", strings.Join(general, "\n"))
}

func ensureQXGeneralLines(lines []string) []string {
	hasFallback := false
	hasExclusion := false
	out := make([]string, 0, len(lines)+2)
	for _, line := range lines {
		switch qxOptionKey(line) {
		case "fallback_udp_policy":
			hasFallback = true
		case "dns_exclusion_list":
			hasExclusion = true
		case "reflected_routes":
			// Removed in Quantumult X 1.9.1; strip it so cached or older bases stay valid.
			continue
		}
		out = append(out, line)
	}
	if !hasFallback {
		out = append(out, "fallback_udp_policy=reject")
	}
	if !hasExclusion {
		out = append(out, "dns_exclusion_list = "+qxleak.QuantumultXDNSExclusion())
	}
	return out
}

func qxGeneralMissingLeak(config string) bool {
	hasFallback := false
	hasExclusion := false
	for _, line := range sectionLines(config, "general") {
		switch qxOptionKey(line) {
		case "fallback_udp_policy":
			hasFallback = true
		case "dns_exclusion_list":
			hasExclusion = true
		case "reflected_routes":
			return true
		}
	}
	return !hasFallback || !hasExclusion
}

func qxParserLines(config string) []string {
	header := "[general]"
	var out []string
	in := false
	for _, line := range strings.Split(config, "\n") {
		trimmed := strings.TrimSpace(line)
		if isHeader(trimmed) {
			in = strings.EqualFold(trimmed, header)
			continue
		}
		if !in || trimmed == "" {
			continue
		}
		if strings.EqualFold(qxOptionKey(trimmed), "resource_parser_url") {
			out = append(out, trimmed)
		}
	}
	return out
}

func qxOptionKey(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "//") {
		return ""
	}
	key, _, ok := strings.Cut(trimmed, "=")
	if !ok {
		return strings.ToLower(trimmed)
	}
	return strings.ToLower(strings.TrimSpace(key))
}

func filterDNS(lines []string) []string {
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if keepDNS(line) {
			out = append(out, line)
		}
	}
	return out
}

func keepDNS(line string) bool {
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
		return false
	}
	if strings.Contains(line, "[") || strings.Contains(strings.ToLower(line), "passphrase") || strings.Contains(strings.ToLower(line), "p12") {
		return false
	}
	switch {
	case line == "no-ipv6" || line == "no-system" || line == "prefer-doh3":
		return true
	case strings.HasPrefix(line, "server="), strings.HasPrefix(line, "doh-server="), strings.HasPrefix(line, "doh3-server="):
		return dnsTargetOK(line)
	default:
		return false
	}
}

func dnsTargetOK(line string) bool {
	value := strings.TrimSpace(line[strings.IndexByte(line, '=')+1:])
	if value == "" || strings.ContainsAny(value, " \t") {
		return false
	}
	if strings.HasPrefix(line, "doh-server=") || strings.HasPrefix(line, "doh3-server=") {
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return false
		}
		return hostNameAllowed(parsed.Hostname())
	}
	target := value
	if slash := strings.LastIndex(value, "/"); slash >= 0 {
		target = value[slash+1:]
	}
	host := target
	if h, _, err := net.SplitHostPort(target); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	return ip != nil && !rejectedIP(ip)
}

func filterServers(lines []string) []string {
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if isServerLine(line) {
			out = append(out, line)
		}
	}
	return out
}

func isServerLine(line string) bool {
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.Contains(line, "[") {
		return false
	}
	lower := strings.ToLower(line)
	if strings.Contains(lower, "passphrase") || strings.Contains(lower, "p12") {
		return false
	}
	for _, prefix := range []string{
		"shadowsocks=",
		"shadowsocksr=",
		"vmess=",
		"vless=",
		"trojan=",
		"http=",
		"https=",
		"socks5=",
		"socks5-tls=",
		"hysteria2=",
		"mieru=",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func filterRemotes(lines []string) []string {
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		raw := line
		if comma := strings.IndexByte(line, ','); comma >= 0 {
			raw = strings.TrimSpace(line[:comma])
		}
		if err := screenURL(raw); err != nil {
			continue
		}
		out = append(out, line)
	}
	return out
}

func remoteLine(sourceURL string) string {
	return sourceURL + ", tag=subscription, update-interval=86400, opt-parser=true, enabled=true"
}

func clashDNS(body string) []string {
	scanner := bufio.NewScanner(strings.NewReader(body))
	var lines []string
	inDNS := false
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if !inDNS {
			if trimmed == "dns:" && indent == 0 {
				inDNS = true
			}
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if indent == 0 {
			break
		}
		lines = append(lines, trimmed)
	}
	if len(lines) == 0 {
		return nil
	}
	var out []string
	mode := ""
	for _, line := range lines {
		switch {
		case line == "ipv6: false":
			out = append(out, "no-ipv6")
			mode = ""
		case line == "nameserver:" || line == "fallback:" || line == "default-nameserver:":
			mode = "list"
		case line == "nameserver-policy:":
			mode = "policy"
		case strings.HasPrefix(line, "- ") && mode == "list":
			if dnsLine, ok := clashServer(strings.TrimSpace(strings.TrimPrefix(line, "- "))); ok {
				out = append(out, dnsLine)
			}
		case mode == "policy" && strings.Contains(line, ":"):
			if policy, ok := clashPolicy(line); ok {
				out = append(out, policy)
			}
		default:
			if !strings.HasPrefix(line, "- ") && strings.HasSuffix(line, ":") {
				mode = ""
			}
		}
	}
	return unique(out)
}

func clashServer(value string) (string, bool) {
	value = strings.Trim(value, `"'`)
	if strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "http://") {
		line := "doh-server=" + value
		if keepDNS(line) {
			return line, true
		}
		return "", false
	}
	line := "server=" + value
	if keepDNS(line) {
		return line, true
	}
	return "", false
}

func clashPolicy(line string) (string, bool) {
	key, value, ok := strings.Cut(line, ":")
	if !ok {
		return "", false
	}
	key = strings.Trim(strings.TrimSpace(key), `"'`)
	value = strings.Trim(strings.TrimSpace(value), `"'`)
	if key == "" || strings.Contains(key, "*") || strings.Contains(strings.ToLower(key), "geosite") {
		return "", false
	}
	key = strings.TrimPrefix(key, "+.")
	key = strings.TrimPrefix(key, ".")
	if strings.ContainsAny(key, " /") {
		return "", false
	}
	candidate := "server=/*." + key + "/" + value
	if keepDNS(candidate) {
		return candidate, true
	}
	return "", false
}

func unique(lines []string) []string {
	seen := make(map[string]struct{}, len(lines))
	var out []string
	for _, line := range lines {
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		out = append(out, line)
	}
	return out
}

func decodeBase64(body string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' {
			return -1
		}
		return r
	}, body)
	if len(compact) < 16 || len(compact)%4 != 0 {
		return "", false
	}
	for _, r := range compact {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/', r == '=':
		default:
			return "", false
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return "", false
	}
	text := normalize(string(decoded))
	if strings.Contains(text, "[") || strings.Contains(text, "://") {
		return text, true
	}
	return "", false
}

func normalize(body string) string {
	body = strings.TrimPrefix(body, "\uFEFF")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return body
}

// sectionLines returns the non-empty lines of a section, without the header.
// Existing resource_parser_url lines are dropped so the caller can set its own.
func sectionLines(config, name string) []string {
	header := "[" + name + "]"
	var out []string
	in := false
	for _, line := range strings.Split(config, "\n") {
		trimmed := strings.TrimSpace(line)
		if isHeader(trimmed) {
			in = trimmed == header
			continue
		}
		if !in || trimmed == "" {
			continue
		}
		key, _, _ := strings.Cut(trimmed, "=")
		if strings.EqualFold(strings.TrimSpace(key), "resource_parser_url") {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func replaceSection(config, name, body string) (string, error) {
	lines := strings.Split(config, "\n")
	header := "[" + name + "]"
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == header {
			start = i
			break
		}
	}
	if start < 0 {
		return "", fmt.Errorf("规则配置里没有 %s", header)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if isHeader(strings.TrimSpace(lines[i])) {
			end = i
			break
		}
	}
	var b strings.Builder
	for i := 0; i <= start; i++ {
		b.WriteString(lines[i])
		b.WriteByte('\n')
	}
	if body != "" {
		b.WriteString(body)
		if !strings.HasSuffix(body, "\n") {
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	for i := end; i < len(lines); i++ {
		b.WriteString(lines[i])
		if i != len(lines)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

const maxBody = 8 << 20

// ScreenURL reports whether raw is safe for this service to fetch.
// It allows public http(s) URLs and rejects local, private, and link-local targets.
func ScreenURL(raw string) error {
	return screenURL(raw)
}

func screenURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("订阅链接无效")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return fmt.Errorf("订阅链接无效")
	}
	if strings.Contains(raw, ",") {
		return fmt.Errorf("订阅链接无效")
	}
	if !hostNameAllowed(parsed.Hostname()) {
		return fmt.Errorf("订阅链接无效")
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && rejectedIP(ip) {
		return fmt.Errorf("订阅链接无效")
	}
	return nil
}

func hostNameAllowed(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return false
	}
	switch host {
	case "metadata.google.internal", "metadata.google.com":
		return false
	default:
		return true
	}
}

func rejectedIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	if ip4[0] == 0 {
		return true
	}
	// Carrier-grade NAT and cloud metadata live outside the private ranges.
	if ip4[0] == 100 && ip4[1]&0xc0 == 64 {
		return true
	}
	return false
}

var safeDialer = &net.Dialer{Timeout: 5 * time.Second}

var safeTransport = &http.Transport{
	Proxy:                 nil,
	MaxIdleConns:          64,
	MaxIdleConnsPerHost:   16,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   5 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var last error
		for _, ip := range ips {
			if rejectedIP(ip.IP) {
				last = errors.New("地址不可用")
				continue
			}
			conn, err := safeDialer.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		if last == nil {
			last = errors.New("地址不可用")
		}
		return nil, last
	},
}

var safeHTTPClient = &http.Client{
	Timeout:   12 * time.Second,
	Transport: safeTransport,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("重定向过多")
		}
		return screenURL(req.URL.String())
	},
}

// GetText downloads a public URL with a size cap.
// Redirects are checked again so a public URL cannot hop to a local address.
func GetText(ctx context.Context, raw string) (string, error) {
	if err := screenURL(raw); err != nil {
		return "", err
	}
	client := safeHTTPClient
	var lastStatus int
	for _, agent := range []string{
		"Quantumult X",
		"Mozilla/5.0",
		"ClashMetaForAndroid/2.11.0",
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
		if err != nil {
			return "", fmt.Errorf("订阅链接无效")
		}
		req.Header.Set("User-Agent", agent)
		req.Header.Set("Accept", "*/*")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		payload, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK && err == nil {
			if len(payload) > maxBody {
				return "", fmt.Errorf("订阅内容过大")
			}
			return string(payload), nil
		}
		if resp.StatusCode != 0 {
			lastStatus = resp.StatusCode
		}
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusServiceUnavailable {
			break
		}
	}
	if lastStatus != 0 {
		return "", fmt.Errorf("订阅下载失败 %d", lastStatus)
	}
	return "", fmt.Errorf("订阅下载失败")
}

var fetchText = GetText

const expandedFilterBanner = "# 分流名单已展开进 [filter_local]，策略沿用原来的 force-policy。重写仍是远程资源。\n"

const ruleTTL = 6 * time.Hour

// Clash lists and native Quantumult X filters share the typed-rule shape.
// The policy in the file is ignored. force-policy from the profile wins.
var supportedRuleTypes = map[string]string{
	"DOMAIN":          "HOST",
	"HOST":            "HOST",
	"DOMAIN-SUFFIX":   "HOST-SUFFIX",
	"HOST-SUFFIX":     "HOST-SUFFIX",
	"DOMAIN-KEYWORD":  "HOST-KEYWORD",
	"HOST-KEYWORD":    "HOST-KEYWORD",
	"DOMAIN-WILDCARD": "HOST-WILDCARD",
	"HOST-WILDCARD":   "HOST-WILDCARD",
	"IP-CIDR":         "IP-CIDR",
	"IP-CIDR6":        "IP6-CIDR",
	"IP6-CIDR":        "IP6-CIDR",
	"GEOIP":           "GEOIP",
	"USER-AGENT":      "USER-AGENT",
}

var skippedRuleTypes = map[string]struct{}{
	"PROCESS-NAME": {},
	"PROCESS-PATH": {},
	"PACKAGE-NAME": {},
	"DOMAIN-REGEX": {},
	"URL-REGEX":    {},
	"AND":          {},
	"OR":           {},
	"NOT":          {},
	"MATCH":        {},
	"FINAL":        {},
	"RULE-SET":     {},
	"DST-PORT":     {},
	"SRC-PORT":     {},
	"IN-PORT":      {},
	"SRC-IP-CIDR":  {},
	"IP-ASN":       {},
	"NETWORK":      {},
	"PROTOCOL":     {},
	"UID":          {},
}

const (
	ruleSkip = iota
	ruleOK
	ruleUnknown
)

type remoteRef struct {
	url    string
	policy string
}

type ruleItem struct {
	body string
	at   time.Time
}

var (
	ruleMu    sync.Mutex
	ruleItems map[string]ruleItem
	ruleWait  map[string]chan struct{}
)

func resetRuleCache() {
	ruleMu.Lock()
	ruleItems = nil
	ruleWait = nil
	ruleMu.Unlock()
}

// expandFilters downloads [filter_remote] and writes Quantumult X rules into [filter_local].
// One failed list keeps the original remote section, so a gap cannot reorder the rest.
func expandFilters(ctx context.Context, config string) string {
	sections := splitSections(config)
	if sections == nil {
		return config
	}
	if _, ok := sections["filter_remote"]; !ok {
		return config
	}
	if _, ok := sections["filter_local"]; !ok {
		return config
	}
	refs, ok := parseRemoteRefs(sections["filter_remote"])
	if !ok || len(refs) == 0 {
		return config
	}
	loaded := make([][]string, len(refs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for i, ref := range refs {
		wg.Add(1)
		go func(i int, ref remoteRef) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			body, err := loadRule(ctx, ref.url)
			if err != nil {
				return
			}
			rules, good := convertRuleList(body, ref.policy)
			if !good {
				forgetRule(ref.url)
				return
			}
			loaded[i] = rules
		}(i, ref)
	}
	wg.Wait()
	for i, ref := range refs {
		if loaded[i] != nil || ctx.Err() != nil {
			continue
		}
		body, err := loadRule(ctx, ref.url)
		if err != nil {
			continue
		}
		rules, good := convertRuleList(body, ref.policy)
		if !good {
			forgetRule(ref.url)
			continue
		}
		loaded[i] = rules
	}
	var head, tail []string
	for _, line := range sections["filter_local"] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if isQXFinal(line) {
			tail = append(tail, line)
			continue
		}
		head = append(head, line)
	}
	if !qxHasStun(head) {
		head = append(append([]string{}, qxleak.QuantumultXStunFilters()...), head...)
	}
	var b strings.Builder
	seen := make(map[string]struct{})
	write := func(line string) {
		if _, ok := seen[line]; ok {
			return
		}
		seen[line] = struct{}{}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	for _, line := range head {
		write(line)
	}
	for i := range refs {
		if loaded[i] == nil {
			return config
		}
		for _, line := range loaded[i] {
			write(line)
		}
	}
	for _, line := range tail {
		write(line)
	}
	body := strings.TrimRight(b.String(), "\n")
	if len(body) > 3_500_000 {
		return config
	}
	updated, err := replaceSection(config, "filter_remote", "")
	if err != nil {
		return config
	}
	updated, err = replaceSection(updated, "filter_local", body)
	if err != nil {
		return config
	}
	if !strings.HasPrefix(updated, expandedFilterBanner) {
		updated = expandedFilterBanner + updated
	}
	return updated
}

func isQXFinal(line string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "final,")
}

func qxHasStun(lines []string) bool {
	for _, line := range lines {
		parts := splitCSV(line)
		if len(parts) >= 2 && strings.EqualFold(parts[0], "host-keyword") && strings.EqualFold(parts[1], "stun") {
			return true
		}
	}
	return false
}

func parseRemoteRefs(lines []string) ([]remoteRef, bool) {
	var refs []remoteRef
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		ref, enabled, ok := parseRemoteRef(line)
		if !enabled {
			continue
		}
		if !ok {
			return nil, false
		}
		refs = append(refs, ref)
	}
	return refs, true
}

func parseRemoteRef(line string) (remoteRef, bool, bool) {
	parts := splitCSV(line)
	if len(parts) == 0 || (!strings.HasPrefix(parts[0], "https://") && !strings.HasPrefix(parts[0], "http://")) {
		return remoteRef{}, true, false
	}
	ref := remoteRef{url: parts[0]}
	enabled := true
	for _, part := range parts[1:] {
		key, value, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "force-policy":
			ref.policy = strings.TrimSpace(value)
		case "enabled":
			enabled = strings.EqualFold(strings.TrimSpace(value), "true")
		}
	}
	if ref.policy == "" {
		return ref, enabled, false
	}
	return ref, enabled, true
}

func splitCSV(line string) []string {
	raw := strings.Split(line, ",")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func loadRule(ctx context.Context, raw string) (string, error) {
	if body, ok := cachedRule(raw); ok {
		return body, nil
	}
	ruleMu.Lock()
	if body, ok := cachedRuleLocked(raw); ok {
		ruleMu.Unlock()
		return body, nil
	}
	if ruleWait == nil {
		ruleWait = make(map[string]chan struct{})
	}
	if wait, ok := ruleWait[raw]; ok {
		ruleMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if body, ok := cachedRule(raw); ok {
			return body, nil
		}
		return fetchRule(ctx, raw)
	}
	wait := make(chan struct{})
	ruleWait[raw] = wait
	ruleMu.Unlock()

	body, err := fetchRule(ctx, raw)
	ruleMu.Lock()
	delete(ruleWait, raw)
	close(wait)
	ruleMu.Unlock()
	return body, err
}

func fetchRule(ctx context.Context, raw string) (string, error) {
	body, err := fetchText(ctx, raw)
	if err != nil {
		body, err = fetchText(ctx, raw)
	}
	if err != nil {
		if stale, ok := staleRule(raw); ok {
			return stale, nil
		}
		return "", err
	}
	ruleMu.Lock()
	if ruleItems == nil {
		ruleItems = make(map[string]ruleItem)
	}
	ruleItems[raw] = ruleItem{body: body, at: time.Now()}
	ruleMu.Unlock()
	return body, nil
}

func cachedRule(raw string) (string, bool) {
	ruleMu.Lock()
	defer ruleMu.Unlock()
	return cachedRuleLocked(raw)
}

func cachedRuleLocked(raw string) (string, bool) {
	item, ok := ruleItems[raw]
	if !ok || time.Since(item.at) >= ruleTTL {
		return "", false
	}
	return item.body, true
}

func staleRule(raw string) (string, bool) {
	ruleMu.Lock()
	defer ruleMu.Unlock()
	item, ok := ruleItems[raw]
	if !ok || item.body == "" {
		return "", false
	}
	return item.body, true
}

func forgetRule(raw string) {
	ruleMu.Lock()
	delete(ruleItems, raw)
	ruleMu.Unlock()
}

func convertRuleList(body, policy string) ([]string, bool) {
	if badRuleDocument(body) || strings.TrimSpace(policy) == "" {
		return nil, false
	}
	var rules []string
	unknown := 0
	seen := make(map[string]struct{})
	for line := range strings.SplitSeq(normalize(body), "\n") {
		out, status := classifyRule(line, policy)
		switch status {
		case ruleOK:
			if _, ok := seen[out]; ok {
				continue
			}
			seen[out] = struct{}{}
			rules = append(rules, out)
		case ruleUnknown:
			unknown++
		}
	}
	if len(rules) == 0 || unknown > len(rules) {
		return nil, false
	}
	return rules, true
}

func badRuleDocument(body string) bool {
	head := strings.ToLower(strings.TrimSpace(body))
	if len(head) > 240 {
		head = head[:240]
	}
	return strings.Contains(head, "<!doctype") || strings.Contains(head, "<html") || strings.HasPrefix(head, "{")
}

func classifyRule(line, policy string) (string, int) {
	line = stripInlineComment(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "!") || line == "payload:" {
		return "", ruleSkip
	}
	parts := splitCSV(line)
	if len(parts) < 2 {
		return "", ruleSkip
	}
	kind := strings.ToUpper(parts[0])
	if _, skip := skippedRuleTypes[kind]; skip {
		return "", ruleSkip
	}
	mapped, ok := supportedRuleTypes[kind]
	if !ok {
		return "", ruleUnknown
	}
	pattern := parts[1]
	noResolve := false
	for _, extra := range parts[2:] {
		if strings.EqualFold(extra, "no-resolve") {
			noResolve = true
		}
	}
	if pattern == "" || strings.ContainsAny(pattern, " \t[]") || strings.Contains(pattern, "://") || len(pattern) > 512 {
		return "", ruleUnknown
	}
	switch mapped {
	case "IP-CIDR", "IP6-CIDR":
		canonical, v4, ok := canonicalCIDR(pattern)
		if !ok {
			return "", ruleUnknown
		}
		pattern = canonical
		if v4 {
			mapped = "IP-CIDR"
		} else {
			mapped = "IP6-CIDR"
		}
	case "GEOIP":
		if len(pattern) != 2 {
			return "", ruleUnknown
		}
		pattern = strings.ToUpper(pattern)
		noResolve = false
	case "HOST", "HOST-SUFFIX", "HOST-WILDCARD":
		pattern = strings.TrimSuffix(pattern, ".")
		if pattern == "" {
			return "", ruleUnknown
		}
		noResolve = false
	default:
		noResolve = false
	}
	out := mapped + "," + pattern + "," + policy
	if noResolve {
		out += ",no-resolve"
	}
	return out, ruleOK
}

func canonicalCIDR(pattern string) (string, bool, bool) {
	_, network, err := net.ParseCIDR(pattern)
	if err != nil {
		return "", false, false
	}
	canonical := network.String()
	return canonical, !strings.Contains(canonical, ":"), true
}

func stripInlineComment(line string) string {
	line = strings.TrimSpace(line)
	if i := strings.Index(line, " #"); i >= 0 {
		line = line[:i]
	}
	if i := strings.Index(line, " //"); i >= 0 {
		line = line[:i]
	}
	return strings.TrimSpace(line)
}

// writeError answers with msg and records the status. Messages are fixed
// strings; do not pass subscription URLs or node lines.
func writeError(w http.ResponseWriter, msg string, status int) {
	log.Printf("qx status=%d msg=%q", status, msg)
	http.Error(w, msg, status)
}

// handleList answers /api/list with every generated link. HTML table by default;
// ?format=json returns structured JSON for the page UI.
// It is protected by the LIST_PASSWORD env var, sent as X-List-Password.
func handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, "只接受 GET", http.StatusMethodNotAllowed)
		return
	}
	if !listAuthorized(r) {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, "需要密码", http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	links, err := serve.ListLinks(ctx)
	if err != nil {
		status := http.StatusBadGateway
		if err.Error() == "存储还没配好" {
			status = http.StatusServiceUnavailable
		}
		writeError(w, err.Error(), status)
		return
	}
	if strings.EqualFold(r.URL.Query().Get("format"), "json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead {
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			Count int              `json:"count"`
			Links []serve.LinkInfo `json:"links"`
		}{Count: len(links), Links: links})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(renderLinkListHTML(links)))
}

// listAuthorized checks the shared list password. When LIST_PASSWORD is unset
// the list stays closed, so a missing env var cannot leak every link.
func listAuthorized(r *http.Request) bool {
	want := strings.TrimSpace(os.Getenv("LIST_PASSWORD"))
	if want == "" {
		return false
	}
	got := strings.TrimSpace(r.Header.Get("X-List-Password"))
	if got == "" {
		got = strings.TrimSpace(r.URL.Query().Get("password"))
	}
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func renderLinkListHTML(links []serve.LinkInfo) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(`<title>已生成的链接</title><style>`)
	b.WriteString(`body{margin:0;padding:24px;font:15px/1.5 -apple-system,"Segoe UI",Roboto,"Noto Sans SC",sans-serif;color:#1c1c1c}`)
	b.WriteString(`h1{font-size:20px;margin:0 0 4px}p.hint{color:#666;margin:0 0 16px;font-size:13px}`)
	b.WriteString(`table{border-collapse:collapse;width:100%;max-width:900px}`)
	b.WriteString(`th,td{border:1px solid #ddd;padding:6px 10px;text-align:left;font-size:14px;vertical-align:top}`)
	b.WriteString(`th{background:#f5f5f5;font-weight:600}td.mono{font-family:ui-monospace,Consolas,monospace}`)
	b.WriteString(`.tag{display:inline-block;padding:1px 8px;border-radius:10px;font-size:12px;color:#fff}`)
	b.WriteString(`.qx{background:#2f6fed}.sr{background:#3ba55c}.flclash{background:#8b5cf6}.other{background:#888}`)
	b.WriteString(`</style></head><body>`)
	b.WriteString("<h1>已生成的链接</h1>")
	b.WriteString(`<p class="hint">按最后更新时间倒序。id 尾号是链接 <code>?id=</code> 后的最后 8 位。共 `)
	b.WriteString(fmt.Sprintf("%d", len(links)))
	b.WriteString(` 条。</p>`)
	if len(links) == 0 {
		b.WriteString(`<p>还没有生成过链接。</p></body></html>`)
		return b.String()
	}
	b.WriteString(`<table><thead><tr><th>id 尾号</th><th>客户端类型</th><th>最后更新时间</th><th>大小</th></tr></thead><tbody>`)
	for _, link := range links {
		cls := link.Client
		switch cls {
		case "qx", "sr", "flclash":
		default:
			cls = "other"
		}
		when := link.UpdatedAt
		if t, err := time.Parse(time.RFC3339, link.UpdatedAt); err == nil {
			when = t.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
		}
		b.WriteString("<tr>")
		b.WriteString(`<td class="mono">` + htmlEscape(link.Short) + "</td>")
		b.WriteString(`<td><span class="tag ` + cls + `">` + htmlEscape(link.ClientName) + "</span></td>")
		b.WriteString(`<td>` + htmlEscape(when) + "</td>")
		b.WriteString(`<td>` + humanSize(link.Size) + "</td>")
		b.WriteString("</tr>")
	}
	b.WriteString(`</tbody></table></body></html>`)
	return b.String()
}

func htmlEscape(s string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return replacer.Replace(s)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

const defaultProfileURL = "https://raw.githubusercontent.com/QiYuOr2/labs/main/apps/proxy-rules/clients/quantumultx.conf"

// Handler is the Vercel function entry. Quantumult X calls /api/qx?url=...
func Handler(w http.ResponseWriter, r *http.Request) {
	client := clientFrom(r)
	// /api/list is a read-only index of generated links. It never writes, and it
	// is meant to be opened in a browser, so it has no key of its own.
	if client == "list" {
		handleList(w, r)
		return
	}
	if client == "regen" {
		handleRegenerate(w, r)
		return
	}
	switch client {
	case "qx", "sr", "flclash":
	default:
		writeError(w, "不支持的客户端", http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodDelete {
		handleDelete(w, r, client)
		return
	}
	if r.Method == http.MethodPost || strings.TrimSpace(r.URL.Query().Get("id")) != "" {
		handleUpload(w, r, client)
		return
	}
	switch client {
	case "sr":
		serve.Shadowrocket(w, r)
		return
	case "flclash":
		serve.FlClash(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, "只接受 GET", http.StatusMethodNotAllowed)
		return
	}
	raw := r.URL.Query().Get("url")
	if raw == "" {
		writeError(w, "缺少 url", http.StatusBadRequest)
		return
	}
	if err := screenURL(raw); err != nil {
		writeError(w, "订阅链接无效", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	type fetched struct {
		body string
		err  error
	}
	baseCh := make(chan fetched, 1)
	subCh := make(chan fetched, 1)
	go func() {
		body, err := profile(ctx)
		if err == nil {
			body = expandFilters(ctx, body)
		}
		baseCh <- fetched{body, err}
	}()
	go func() {
		body, err := fetchText(ctx, raw)
		subCh <- fetched{body, err}
	}()
	baseRes := <-baseCh
	subRes := <-subCh
	if baseRes.err != nil {
		writeError(w, "规则配置下载失败", http.StatusBadGateway)
		return
	}
	if subRes.err != nil {
		writeError(w, subRes.err.Error(), http.StatusBadGateway)
		return
	}
	merged, err := MergeQuantumultX(baseRes.body, subRes.body, raw)
	if err != nil {
		writeError(w, "合并失败", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(merged))
}

var (
	profileMu   sync.Mutex
	profileBody string
	profileAt   time.Time
)

func profile(ctx context.Context) (string, error) {
	profileMu.Lock()
	defer profileMu.Unlock()
	if profileBody != "" && time.Since(profileAt) < 10*time.Minute {
		return profileBody, nil
	}
	body, err := fetchText(ctx, profileURL())
	if err != nil {
		if profileBody != "" {
			return profileBody, nil
		}
		return "", err
	}
	for _, name := range []string{"general", "dns", "server_remote", "server_local"} {
		if _, err := replaceSection(body, name, ""); err != nil {
			return "", err
		}
	}
	profileBody = body
	profileAt = time.Now()
	return body, nil
}

func profileURL() string {
	if value := os.Getenv("RULES_PROFILE_URL"); value != "" {
		return value
	}
	return defaultProfileURL
}

func clientFrom(r *http.Request) string {
	// The path wins: /api/regenerate and /api/list also accept a ?client= to
	// narrow their work, and that query must not turn them into a plain client.
	// /api/regenerate is rewritten to /api/qx?regen=1 in vercel.json, so the
	// regen flag survives as a query param even though the path is /api/qx.
	path := strings.TrimSuffix(r.URL.Path, "/")
	if strings.TrimSpace(r.URL.Query().Get("regen")) != "" {
		return "regen"
	}
	switch {
	case strings.HasSuffix(path, "/api/list"):
		return "list"
	case strings.HasSuffix(path, "/api/regenerate"):
		return "regen"
	}
	if c := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("client"))); c != "" {
		switch c {
		case "sr", "shadowrocket":
			return "sr"
		case "flclash", "clash":
			return "flclash"
		case "qx", "quantumultx":
			return "qx"
		default:
			return c
		}
	}
	switch {
	case strings.HasSuffix(path, "/api/sr"):
		return "sr"
	case strings.HasSuffix(path, "/api/flclash"):
		return "flclash"
	default:
		return "qx"
	}
}

const maxUpload = 2 << 20

// handleRegenerate rebuilds stored merged links against the current rules.
// The page calls it once per row (/?client=<c>&id=<id>) so a single link can
// be refreshed without touching the others. Omitting the filters rebuilds
// every stored link, which is handy from a shell. Either way the address never
// changes: only the rule set and any rule-derived section move to the latest
// version, and a link already up to date is left untouched.
func handleRegenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeError(w, "只接受 GET 或 POST", http.StatusMethodNotAllowed)
		return
	}
	if !listAuthorized(r) {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, "需要密码", http.StatusUnauthorized)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	// Optional ?client= or ?id= narrows the run to one link/client.
	onlyClient := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("client")))
	onlyID := strings.TrimSpace(r.URL.Query().Get("id"))
	var links []serve.LinkInfo
	singleTarget := onlyClient != "" && onlyID != ""
	if singleTarget {
		if _, err := serve.SubPath(onlyClient, onlyID); err == nil {
			links = []serve.LinkInfo{{Client: onlyClient, ID: onlyID}}
		}
	} else {
		var err error
		links, err = serve.ListLinks(ctx)
		if err != nil {
			status := http.StatusBadGateway
			if err.Error() == "存储还没配好" {
				status = http.StatusServiceUnavailable
			}
			writeError(w, err.Error(), status)
			return
		}
	}
	type result struct {
		ID     string `json:"id"`
		Client string `json:"client"`
		Status string `json:"status"` // fresh | updated | skipped | error
		Detail string `json:"detail,omitempty"`
	}
	var results []result
	var updated, skipped, failed int
	for _, link := range links {
		if onlyClient != "" && link.Client != onlyClient {
			continue
		}
		if onlyID != "" && link.ID != onlyID {
			continue
		}
		item := result{ID: link.ID, Client: link.Client}
		path, err := serve.SubPath(link.Client, link.ID)
		if err != nil {
			item.Status, item.Detail = "error", "链接无效"
			failed++
			results = append(results, item)
			continue
		}
		stored, err := serve.LoadTextSaved(ctx, path)
		if err != nil {
			if serve.IsNotFound(err) {
				if singleTarget {
					continue
				}
				item.Status, item.Detail = "skipped", "文件不在了"
				skipped++
				results = append(results, item)
				continue
			}
			item.Status, item.Detail = "error", "读取失败"
			failed++
			results = append(results, item)
			continue
		}
		subscription := serve.StoredUpload(stored, serve.RegenerateOrder(link.Client))
		rebuilt, err := buildUpload(ctx, link.Client, subscription, serve.PublicLink(requestBase(r), link.Client, link.ID))
		if err != nil {
			item.Status, item.Detail = "error", err.Error()
			failed++
			results = append(results, item)
			continue
		}
		body, changed := serve.Regenerate(stored, rebuilt, serve.RegenerateOrder(link.Client))
		if !changed {
			item.Status = "fresh"
			skipped++
			results = append(results, item)
			continue
		}
		if err := serve.SaveText(ctx, path, body); err != nil {
			status := "写入失败"
			if err.Error() != "存储还没配好" {
				status = err.Error()
			}
			item.Status, item.Detail = "error", status
			failed++
			results = append(results, item)
			continue
		}
		item.Status = "updated"
		updated++
		results = append(results, item)
	}
	log.Printf("qx regenerate scanned=%d updated=%d skipped=%d failed=%d", len(results), updated, skipped, failed)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Scanned int      `json:"scanned"`
		Updated int      `json:"updated"`
		Skipped int      `json:"skipped"`
		Failed  int      `json:"failed"`
		Results []result `json:"results"`
	}{Scanned: len(results), Updated: updated, Skipped: skipped, Failed: failed, Results: results})
}

func handleDelete(w http.ResponseWriter, r *http.Request, client string) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if _, err := serve.SubPath(client, id); err != nil {
		writeError(w, "链接无效", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := serve.DeleteLink(ctx, client, id); err != nil {
		status := http.StatusBadGateway
		if err.Error() == "存储还没配好" {
			status = http.StatusServiceUnavailable
		}
		writeError(w, err.Error(), status)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func handleUpload(w http.ResponseWriter, r *http.Request, client string) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id != "" && !serve.ValidID(id) {
		writeError(w, "链接无效", http.StatusBadRequest)
		return
	}
	update := strings.TrimSpace(r.URL.Query().Get("update"))
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if id == "" {
			writeError(w, "链接无效", http.StatusBadRequest)
			return
		}
		writeStored(w, r, client, id)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, "只接受 POST", http.StatusMethodNotAllowed)
		return
	}
	if id != "" {
		// Overwriting one link is the update path. It stays open so a
		// bookmark keeps working; ?update= is only the extra permission the
		// page asks for before it replaces a link that was not saved here.
		checkCtx, checkCancel := context.WithTimeout(r.Context(), 15*time.Second)
		checkErr := checkUpdate(checkCtx, client, id, update)
		checkCancel()
		if checkErr != nil {
			status := http.StatusNotFound
			switch {
			case checkErr.Error() == "存储还没配好":
				status = http.StatusServiceUnavailable
			case errors.Is(checkErr, errKeyRequired), errors.Is(checkErr, errKeyWrong):
				// The link exists; the caller may retry with the right key.
				status = http.StatusForbidden
			}
			writeError(w, checkErr.Error(), status)
			return
		}
	}
	payload, err := io.ReadAll(io.LimitReader(r.Body, maxUpload+1))
	if err != nil {
		writeError(w, "配置读取失败", http.StatusBadRequest)
		return
	}
	if len(payload) > maxUpload {
		writeError(w, "文件过大", http.StatusRequestEntityTooLarge)
		return
	}
	if len(strings.TrimSpace(string(payload))) == 0 {
		writeError(w, "缺少配置", http.StatusBadRequest)
		return
	}
	isUpdate := id != ""
	if !isUpdate {
		id, err = serve.NewID()
		if err != nil {
			writeError(w, "合并失败", http.StatusBadGateway)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	link := serve.PublicLink(requestBase(r), client, id)
	merged, err := buildUpload(ctx, client, string(payload), link)
	if err != nil {
		status := http.StatusBadRequest
		if err.Error() == "规则配置下载失败" || err.Error() == "合并失败" {
			status = http.StatusBadGateway
		}
		writeError(w, err.Error(), status)
		return
	}
	path, err := serve.SubPath(client, id)
	if err != nil {
		writeError(w, "链接无效", http.StatusBadRequest)
		return
	}
	if err := serve.SaveText(ctx, path, merged); err != nil {
		status := http.StatusBadGateway
		if err.Error() == "存储还没配好" {
			status = http.StatusServiceUnavailable
		}
		writeError(w, err.Error(), status)
		return
	}
	// One key per link, kept out of the download URL. The page shows it once
	// so a link saved in another browser can still be replaced later.
	key, err := serve.EnsureUpdateKey(ctx, client, id)
	if err != nil && err.Error() != "存储还没配好" {
		log.Printf("qx update key client=%s failed", client)
	}
	log.Printf("qx upload client=%s bytes=%d update=%t ok", client, len(payload), isUpdate)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		URL       string `json:"url"`
		UpdateKey string `json:"updateKey,omitempty"`
	}{URL: link, UpdateKey: key})
}

// checkUpdate accepts a matching ?update= before one stored link is replaced.
// A link with no key is downloadable by anyone, so the page may replace it.
func checkUpdate(ctx context.Context, client, id, key string) error {
	path, err := serve.SubPath(client, id)
	if err != nil {
		return err
	}
	stored, err := serve.UpdateKey(ctx, client, id)
	if err != nil && err.Error() != "存储还没配好" {
		return err
	}
	if stored == "" {
		// Links made before keys existed stay writable, otherwise every client
		// that already points at one could never be corrected.
		if _, err := serve.LoadTextSaved(ctx, path); err != nil {
			if serve.IsNotFound(err) {
				return errLinkMissing
			}
			return err
		}
		return nil
	}
	// The link exists and already has a key: the caller must send that key.
	if key == "" {
		return errKeyRequired
	}
	if key != stored {
		return errKeyWrong
	}
	return nil
}

var (
	errLinkMissing = fmt.Errorf("这条链接不存在，检查地址或重新生成")
	errKeyRequired = fmt.Errorf("这条链接需要更新密钥才能覆盖，密钥在首次生成时显示")
	errKeyWrong    = fmt.Errorf("更新密钥不对")
)

func writeStored(w http.ResponseWriter, r *http.Request, client, id string) {
	path, err := serve.SubPath(client, id)
	if err != nil {
		writeError(w, "链接无效", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	body, err := serve.LoadTextSaved(ctx, path)
	if err != nil {
		if serve.IsNotFound(err) {
			writeError(w, "订阅不存在", http.StatusNotFound)
			return
		}
		writeError(w, "存储失败", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", serve.StoredType(client))
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(body))
}

func buildUpload(ctx context.Context, client, subscription, link string) (string, error) {
	switch client {
	case "sr":
		return serve.MergedShadowrocket(ctx, subscription, link)
	case "flclash":
		return serve.BuildClash(ctx, subscription)
	default:
		base, err := profile(ctx)
		if err != nil {
			return "", fmt.Errorf("规则配置下载失败")
		}
		base = expandFilters(ctx, base)
		return MergeQuantumultX(base, subscription, "")
	}
}

func requestBase(r *http.Request) string {
	if value := strings.TrimSpace(os.Getenv("RULES_PUBLIC_BASE")); value != "" {
		return strings.TrimRight(value, "/")
	}
	host := r.Host
	if host == "" || strings.ContainsAny(host, " /\\") {
		return serve.PublicBase()
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto != "http" && proto != "https" {
		proto = "https"
	}
	return proto + "://" + host
}
