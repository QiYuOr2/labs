package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QiYuOr2/labs/proxy-rules/proxyrules"
)

const sampleSR = `[General]
bypass-system = true
dns-server = system
update-url = https://example.com/old

[Proxy]

[Proxy Group]
🤖 AI = select,DIRECT

[Rule]
RULE-SET,https://example.com/one.list,🎯 全球直连
RULE-SET,https://example.com/two.list,🤖 AI
GEOIP,CN,🎯 全球直连
FINAL,🐟 漏网之鱼

[Host]
`

func TestExpandShadowrocketInlinesInOrder(t *testing.T) {
	resetFetch(t)
	FetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/one.list":
			return "# c\nDOMAIN-SUFFIX,one.example # keep\nDOMAIN-SUFFIX,one.example\nPROCESS-NAME,v2ray\nIP-CIDR,1.2.3.0/24,no-resolve\n", nil
		case "https://example.com/two.list":
			return "DOMAIN,ai.example,DIRECT\nDOMAIN-KEYWORD,claude\n", nil
		default:
			t.Fatalf("unexpected %s", raw)
			return "", nil
		}
	}
	got, ok := expandShadowrocket(context.Background(), sampleSR)
	if !ok {
		t.Fatal("not expanded")
	}
	want := []string{
		srBanner,
		"DOMAIN-SUFFIX,one.example,🎯 全球直连",
		"IP-CIDR,1.2.3.0/24,🎯 全球直连,no-resolve",
		"DOMAIN,ai.example,🤖 AI",
		"DOMAIN-KEYWORD,claude,🤖 AI",
		"GEOIP,CN,🎯 全球直连",
		"FINAL,🐟 漏网之鱼",
	}
	assertOrder(t, got, want)
	if strings.Contains(got, "https://example.com/one.list") || strings.Contains(got, "PROCESS-NAME") || strings.Count(got, "DOMAIN-SUFFIX,one.example,") != 1 {
		t.Fatalf("remote or skipped rule leaked\n%s", got)
	}
}

func TestExpandShadowrocketKeepsRemoteOnFailure(t *testing.T) {
	resetFetch(t)
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw == "https://example.com/one.list" {
			return "DOMAIN-SUFFIX,one.example\n", nil
		}
		return "", fmt.Errorf("订阅下载失败")
	}
	got, ok := expandShadowrocket(context.Background(), sampleSR)
	if ok || strings.Contains(got, "DOMAIN-SUFFIX,one.example") || strings.Contains(got, srBanner) {
		t.Fatalf("partial inline\n%s", got)
	}
	if !strings.Contains(got, "https://example.com/two.list") {
		t.Fatalf("remote dropped\n%s", got)
	}
}

func TestShadowrocketMergesProxyAndDNS(t *testing.T) {
	resetFetch(t)
	t.Setenv("RULES_SR_URL", "https://example.com/sr.conf")
	t.Setenv("RULES_PUBLIC_BASE", "https://proxy-rules.vercel.app")
	FetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/sr.conf":
			return sampleSR, nil
		case "https://example.com/one.list":
			return "DOMAIN-SUFFIX,one.example\n", nil
		case "https://example.com/two.list":
			return "DOMAIN-SUFFIX,two.example\n", nil
		case "https://example.com/airport":
			return "[General]\ndns-server = 223.5.5.5\ndns-server = 127.0.0.1\n[Proxy]\n日本 = ss, example.com, 443, encrypt-method=aes-128-gcm, password=secret\npassphrase = hidden\n[Rule]\nDOMAIN,evil.example,REJECT\n", nil
		default:
			t.Fatalf("unexpected %s", raw)
			return "", nil
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/sr?url=https%3A%2F%2Fexample.com%2Fairport", nil)
	rec := httptest.NewRecorder()
	Shadowrocket(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"DOMAIN-SUFFIX,one.example,🎯 全球直连",
		"日本 = ss, example.com, 443, encrypt-method=aes-128-gcm, password=secret",
		"[Proxy Group]\n🤖 AI = select,DIRECT",
		"dns-server = " + rules.DomesticDoH() + ",223.5.5.5",
		"direct-dns-server = " + rules.DomesticDoH(),
		"fallback-dns-server = " + rules.DomesticDoH(),
		"dns-direct-system = false",
		"always-real-ip = false",
		"udp-policy-not-supported-behaviour = REJECT",
		"DOMAIN-KEYWORD,stun,默认代理",
		"update-url = https://proxy-rules.vercel.app/api/sr?url=https%3A%2F%2Fexample.com%2Fairport",
		"[Host]",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "dns-server = system") || strings.Contains(body, "fallback-dns-server = system") {
		t.Fatalf("system resolver restored\n%s", body)
	}
	stunAt := strings.Index(body, "DOMAIN-KEYWORD,stun,默认代理")
	geoAt := strings.Index(body, "GEOIP,CN,🎯 全球直连")
	if stunAt < 0 || geoAt < 0 || stunAt > geoAt {
		t.Fatalf("stun rule fell behind GEOIP\n%s", body)
	}
	if strings.Contains(body, "127.0.0.1") || strings.Contains(body, "evil.example") || strings.Contains(body, "passphrase") || strings.Contains(body, "https://example.com/one.list") {
		t.Fatalf("copied unwanted content\n%s", body)
	}
}

func TestExpandFlClashInlinesRules(t *testing.T) {
	resetFetch(t)
	script := `function main(config) {
  var spec = {"exclude":"到期","groups":[{"name":"🤖 AI","type":"select","proxies":["DIRECT"]}],"rules":[{"kind":"url","group":"🤖 AI","url":"https://example.com/ai.list"},{"kind":"geoip","group":"🎯 全球直连","param":"cn"},{"kind":"final","group":"🐟 漏网之鱼"}]};
  return config;
}
function buildGroup(group, exclude) {
  return { name: group.name, type: group.type, exclude: exclude };
}
`
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw != "https://example.com/ai.list" {
			t.Fatalf("unexpected %s", raw)
		}
		return "DOMAIN-SUFFIX,openai.com\nPROCESS-NAME,v2ray\n", nil
	}
	got, ok := expandFlClash(context.Background(), script)
	if !ok {
		t.Fatal("not expanded")
	}
	for _, want := range []string{
		flBanner,
		`"name":"🤖 AI"`,
		`"proxies":["DIRECT"]`,
		`config["rule-providers"] = {};`,
		`DOMAIN-SUFFIX,openai.com,🤖 AI`,
		`GEOIP,CN,🎯 全球直连`,
		`MATCH,🐟 漏网之鱼`,
		"function buildGroup",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s\n%s", want, got)
		}
	}
	if strings.Contains(got, "https://example.com/ai.list") || strings.Contains(got, "PROCESS-NAME") || strings.Contains(got, "rule.interval") {
		t.Fatalf("remote provider leaked\n%s", got)
	}
	ai := strings.Index(got, "DOMAIN-SUFFIX,openai.com,🤖 AI")
	geo := strings.Index(got, "GEOIP,CN,🎯 全球直连")
	final := strings.Index(got, "MATCH,🐟 漏网之鱼")
	if ai < 0 || ai > geo || geo > final {
		t.Fatal("rule order")
	}
}

func TestClashDropsUserAgent(t *testing.T) {
	resetFetch(t)
	script := `function main(config) {
  var spec = {"groups":[{"name":"🌍 国外媒体","type":"select","proxies":["DIRECT"]}],"rules":[{"kind":"url","group":"🌍 国外媒体","url":"https://example.com/stream.list"},{"kind":"final","group":"🐟 漏网之鱼"}]};
  return config;
}
function buildGroup(group, exclude) { return group; }
`
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw != "https://example.com/stream.list" {
			t.Fatalf("unexpected %s", raw)
		}
		return "USER-AGENT,Deezer*\nDOMAIN-SUFFIX,deezer.com\n", nil
	}
	got, ok := expandFlClash(context.Background(), script)
	if !ok {
		t.Fatal("not expanded")
	}
	if strings.Contains(got, "USER-AGENT") || !strings.Contains(got, "DOMAIN-SUFFIX,deezer.com,🌍 国外媒体") {
		t.Fatalf("flclash kept user-agent\n%s", got)
	}

	t.Setenv("RULES_FLCLASH_URL", "https://example.com/flclash.js")
	ResetCache()
	FetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/flclash.js":
			return script, nil
		case "https://example.com/stream.list":
			return "USER-AGENT,Deezer*\nDOMAIN-SUFFIX,deezer.com\n", nil
		default:
			t.Fatalf("unexpected %s", raw)
			return "", nil
		}
	}
	body := "proxies:\n  - {name: 日本1, type: ss, server: example.com, port: 443, cipher: aes-128-gcm, password: secret}\n"
	profile, err := BuildClash(t.Context(), body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(profile, "USER-AGENT") || !strings.Contains(profile, "DOMAIN-SUFFIX,deezer.com,🌍 国外媒体") {
		t.Fatalf("clash profile kept user-agent\n%s", profile)
	}

	ResetCache()
	sr := `[General]
[Proxy Group]
🌍 国外媒体 = select,DIRECT
[Rule]
RULE-SET,https://example.com/stream.list,🌍 国外媒体
FINAL,🐟 漏网之鱼
`
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw != "https://example.com/stream.list" {
			t.Fatalf("unexpected %s", raw)
		}
		return "USER-AGENT,Deezer*\nDOMAIN-SUFFIX,deezer.com\n", nil
	}
	rocket, ok := expandShadowrocket(context.Background(), sr)
	if !ok || !strings.Contains(rocket, "USER-AGENT,Deezer*,🌍 国外媒体") {
		t.Fatalf("shadowrocket dropped user-agent\n%s", rocket)
	}
}

func TestRealClientsKeepOrder(t *testing.T) {
	resetFetch(t)
	files, err := rules.Render(filepath.Join(".."))
	if err != nil {
		t.Fatal(err)
	}
	sr := files["clients/shadowrocket.conf"]
	sections := splitSections(sr)
	var urls []string
	var policies []string
	for _, line := range sections["rule"] {
		raw, policy, ok := ruleSet(strings.TrimSpace(line))
		if !ok {
			continue
		}
		urls = append(urls, raw)
		policies = append(policies, policy)
	}
	if len(urls) < 10 {
		t.Fatalf("urls %d", len(urls))
	}
	FetchText = func(_ context.Context, raw string) (string, error) {
		for i, u := range urls {
			if raw == u {
				return fmt.Sprintf("DOMAIN-SUFFIX,u%d.example\n", i), nil
			}
		}
		t.Fatalf("unexpected %s", raw)
		return "", nil
	}
	got, ok := expandShadowrocket(context.Background(), sr)
	if !ok {
		t.Fatal("sr not expanded")
	}
	last := -1
	for i, policy := range policies {
		line := fmt.Sprintf("DOMAIN-SUFFIX,u%d.example,%s", i, policy)
		idx := strings.Index(got, line)
		if idx < 0 || idx < last {
			t.Fatalf("sr order %s", line)
		}
		last = idx
	}
	if !strings.Contains(got, "GEOIP,CN,全球直连") || !strings.Contains(got, "FINAL,漏网之鱼") || strings.Contains(got, "https://raw.githubusercontent.com/ACL4SSR/") {
		t.Fatal("sr shape")
	}

	ResetCache()
	script := files["clients/flclash.js"]
	spec, err := parseSpec(script)
	if err != nil {
		t.Fatal(err)
	}
	var flURLs []string
	for _, rule := range spec.Rules {
		if rule.Kind == "url" {
			flURLs = append(flURLs, rule.URL)
		}
	}
	FetchText = func(_ context.Context, raw string) (string, error) {
		for i, u := range flURLs {
			if raw == u {
				return fmt.Sprintf("DOMAIN-SUFFIX,f%d.example\n", i), nil
			}
		}
		t.Fatalf("unexpected %s", raw)
		return "", nil
	}
	out, ok := expandFlClash(context.Background(), script)
	if !ok {
		t.Fatal("flclash not expanded")
	}
	last = -1
	n := 0
	for _, rule := range spec.Rules {
		if rule.Kind != "url" {
			continue
		}
		line := fmt.Sprintf("DOMAIN-SUFFIX,f%d.example,%s", n, rule.Group)
		idx := strings.Index(out, line)
		if idx < 0 || idx < last {
			t.Fatalf("fl order %s", line)
		}
		last = idx
		n++
	}
	if !strings.Contains(out, "MATCH,漏网之鱼") || strings.Contains(out, "rule-providers") && strings.Contains(out, "type\":\"http\"") {
		t.Fatal("fl shape")
	}
	if strings.Count(out, "function applyLeakFixes") != 1 || !strings.Contains(out, "applyLeakFixes(config);") {
		t.Fatal("expanded script dropped the leak fixes")
	}
	if strings.Contains(out, "https://raw.githubusercontent.com/ACL4SSR/") {
		t.Fatal("fl remote remained")
	}
}

func TestExpandedFlClashAppliesLeakFixes(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatal("node is required")
	}
	resetFetch(t)
	script := `function main(config) {
  var spec = {"groups":[{"name":"默认代理","type":"select","proxies":["DIRECT"]},{"name":"漏网之鱼","type":"select","proxies":["默认代理","DIRECT"]}],"rules":[{"kind":"url","group":"默认代理","url":"https://example.com/a.list"},{"kind":"final","group":"漏网之鱼"}]};
  return config;
}
function buildGroup(group, exclude) { return group; }
`
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw != "https://example.com/a.list" {
			t.Fatalf("unexpected %s", raw)
		}
		return "DOMAIN-SUFFIX,example.com\n", nil
	}
	out, ok := expandFlClash(context.Background(), script)
	if !ok {
		t.Fatal("not expanded")
	}
	if strings.Count(out, "function applyLeakFixes") != 1 || !strings.Contains(out, "applyLeakFixes(config);") {
		t.Fatal("helpers were not appended")
	}
	got := runFlClashScript(t, out, map[string]any{
		"allow-lan": true,
		"dns":       map[string]any{"nameserver": []string{"system"}},
		"proxies": []any{
			map[string]any{"name": "Unset", "type": "ss"},
			map[string]any{"name": "Off", "type": "vmess", "udp": false},
			map[string]any{"name": "Web", "type": "http"},
		},
		"rules": []string{"MATCH,OLD"},
	})
	if got["allow-lan"] != true {
		t.Fatal("allow-lan changed")
	}
	dns := got["dns"].(map[string]any)
	if dns["enhanced-mode"] != "fake-ip" || dns["respect-rules"] != true {
		t.Fatalf("dns %#v", dns)
	}
	tun := got["tun"].(map[string]any)
	if tun["enable"] != true || tun["dns-mode"] != "hijack" {
		t.Fatalf("tun %#v", tun)
	}
	proxies := got["proxies"].([]any)
	unset := proxies[0].(map[string]any)
	off := proxies[1].(map[string]any)
	web := proxies[2].(map[string]any)
	if unset["udp"] != true || off["udp"] != false {
		t.Fatalf("udp %#v %#v", unset, off)
	}
	if _, ok := web["udp"]; ok {
		t.Fatalf("http %#v", web)
	}
	ruleset := got["rules"].([]any)
	if ruleset[0] != "DOMAIN-KEYWORD,stun,默认代理" {
		t.Fatalf("first %#v", ruleset[0])
	}
	joined := make([]string, len(ruleset))
	for i, rule := range ruleset {
		joined[i] = rule.(string)
	}
	text := strings.Join(joined, "\n")
	if !strings.Contains(text, "DOMAIN-SUFFIX,example.com,默认代理") || !strings.HasSuffix(text, "MATCH,漏网之鱼") || strings.Contains(text, "OLD") {
		t.Fatalf("rules %s", text)
	}
	if strings.Count(text, "DOMAIN-KEYWORD,stun,默认代理") != 1 {
		t.Fatalf("stun duplicated %s", text)
	}
}

func runFlClashScript(t *testing.T, script string, input any) map[string]any {
	t.Helper()
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "flclash.js")
	inputPath := filepath.Join(dir, "input.json")
	runnerPath := filepath.Join(dir, "run.js")
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inputPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	runner := `const fs = require("fs");
const vm = require("vm");
const code = fs.readFileSync(process.argv[2], "utf8");
const input = JSON.parse(fs.readFileSync(process.argv[3], "utf8"));
const sandbox = {};
vm.createContext(sandbox);
vm.runInContext(code, sandbox, { filename: "flclash.js" });
process.stdout.write(JSON.stringify(sandbox.main(input)));
`
	if err := os.WriteFile(runnerPath, []byte(runner), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", runnerPath, scriptPath, inputPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return got
}

func TestScreenRejectsLocal(t *testing.T) {
	if err := Screen("http://127.0.0.1/a"); err == nil {
		t.Fatal("accepted local")
	}
	if err := Screen("https://example.com/airport?token=1"); err != nil {
		t.Fatal(err)
	}
}

func resetFetch(t *testing.T) {
	t.Helper()
	orig := FetchText
	ResetCache()
	t.Cleanup(func() {
		FetchText = orig
		ResetCache()
	})
}

func assertOrder(t *testing.T, body string, want []string) {
	t.Helper()
	prev := -1
	for _, item := range want {
		idx := strings.Index(body, item)
		if idx < 0 || idx < prev {
			t.Fatalf("missing or unordered %q\n%s", item, body)
		}
		prev = idx
	}
}

func TestParseListFixesCIDRFamily(t *testing.T) {
	rules, ok := ParseList("IP-CIDR6,113.248.172.245/32,no-resolve\nIP6-CIDR,2001:db8::/32\nIP-CIDR,2001:db8:1::/48\n")
	if !ok || len(rules) != 3 {
		t.Fatalf("%v %#v", ok, rules)
	}
	if rules[0].Type != "IP-CIDR" || rules[0].Value != "113.248.172.245/32" || !rules[0].NoResolve {
		t.Fatalf("v4 %#v", rules[0])
	}
	if rules[1].Type != "IP-CIDR6" || rules[1].Value != "2001:db8::/32" {
		t.Fatalf("v6 %#v", rules[1])
	}
	if rules[2].Type != "IP-CIDR6" || rules[2].Value != "2001:db8:1::/48" {
		t.Fatalf("relabel %#v", rules[2])
	}
}

func TestRegenerateDetectsFreshVersusStale(t *testing.T) {
	order := RegenerateOrder("qx")
	stored := "[dns]\nno-system\n[policy]\nstatic=a, direct\n[server_local]\ntrojan=example.com:443, password=pwd, tag=日本\n\n[filter_remote]\n[filter_local]\nfinal, direct\n"
	if got := StoredUpload(stored, order); got != "[server_local]\ntrojan=example.com:443, password=pwd, tag=日本" {
		t.Fatalf("stored upload slice = %q", got)
	}
	// Byte-identical rebuild writes nothing.
	if _, changed := Regenerate(stored, stored, order); changed {
		t.Fatal("identical body should not need a write")
	}
	// The critical case: the node block is unchanged but the profile's general
	// section changed. It must still write so profile updates propagate.
	profileChanged := "[general]\nfallback_udp_policy=reject\n" + stored
	body, changed := Regenerate(stored, profileChanged, order)
	if !changed || body != profileChanged {
		t.Fatalf("general-section change must write, got changed=%v", changed)
	}
	// Remote-only QX config (empty [server_local], URL in [server_remote]) must
	// still slice out [server_remote] so regenerate does not fail with no nodes.
	remoteOnly := "[general]\nfallback_udp_policy=reject\n[server_remote]\nhttps://example.com/sub, tag=sub, enabled=true\n\n[server_local]\n\n[filter_local]\nfinal, direct\n"
	if got := StoredUpload(remoteOnly, order); got != "[server_remote]\nhttps://example.com/sub, tag=sub, enabled=true" {
		t.Fatalf("remote-only stored upload = %q", got)
	}
	// A rebuilt body whose server block differs also replaces stored.
	stale := "[server_local]\ntrojan=example.com:8443, tag=日本 2\n\n[filter_remote]\n[filter_local]\nfinal, direct\n"
	body, changed = Regenerate(stored, stale, order)
	if !changed || body != stale {
		t.Fatalf("expected update, got changed=%v body=%q", changed, body)
	}
	// No rebuildable server block: nothing to do.
	noUpload := "[dns]\nno-system\n[filter_local]\nfinal, direct\n"
	if _, changed := Regenerate(noUpload, stale, order); changed {
		t.Fatal("body without a server block should not be rewritten")
	}
}

func TestExpandFlClashPreservesStripNodeEmoji(t *testing.T) {
	orig := FetchText
	ResetCache()
	t.Cleanup(func() {
		FetchText = orig
		ResetCache()
	})
	FetchText = func(_ context.Context, raw string) (string, error) {
		if raw == "https://example.com/list.txt" {
			return "DOMAIN-SUFFIX,example.com\n", nil
		}
		return "", fmt.Errorf("unexpected %s", raw)
	}
	script := `function main(config) {
  stripNodeEmoji(config);
  var spec = {"groups":[{"name":"默认代理","type":"select","proxies":["DIRECT"]}],"rules":[{"kind":"url","group":"默认代理","url":"https://example.com/list.txt","interval":86400},{"kind":"final","group":"默认代理"}]};
  return config;
}

function stripNodeEmoji(config) { return config; }
function buildGroup(group) { return group; }
`
	got, ok := expandFlClash(t.Context(), script)
	if !ok {
		t.Fatal("expandFlClash returned ok=false")
	}
	if !strings.Contains(got, "stripNodeEmoji(config);") || !strings.Contains(got, "function stripNodeEmoji(config)") {
		t.Fatalf("expanded FlClash script dropped stripNodeEmoji:\n%s", got)
	}
}
