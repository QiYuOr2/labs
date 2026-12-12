package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QiYuOr2/labs/proxy-rules/proxyrules"
	"github.com/QiYuOr2/labs/proxy-rules/serve"
)

const baseProfile = `# banner

[general]

[dns]

[policy]
static=🤖 AI, direct

[server_remote]

[server_local]

[filter_remote]
https://example.com/rules.list, tag=labs-01, force-policy=🎯 全球直连, update-interval=86400, opt-parser=true, enabled=true

[filter_local]
final, 🐟 漏网之鱼

[rewrite_remote]
https://example.com/ad.conf, tag=ad, update-interval=86400, opt-parser=false, enabled=true

[rewrite_local]

[mitm]
skip_validating_cert = true
hostname = -testflight.apple.com
`

func TestMergeQuantumultXKeepsGeneralWithParser(t *testing.T) {
	base := strings.Replace(baseProfile, "[general]\n", "[general]\nfallback_udp_policy=reject\nreflected_routes = 10.7.0.1/32\ndns_exclusion_list = *.example.com\n; keep me\nresource_parser_url=http://example.com/old.js\n", 1)
	subscription := "[server_remote]\nhttps://example.com/nodes, tag=extra, enabled=true\n"
	got, err := MergeQuantumultX(base, subscription, "")
	if err != nil {
		t.Fatal(err)
	}
	want := "[general]\nfallback_udp_policy=reject\ndns_exclusion_list = *.example.com\n; keep me\nresource_parser_url=" + parserURL + "\n"
	if !strings.Contains(got, want) {
		t.Fatalf("[general] lost existing lines or parser\n%s", got)
	}
	if strings.Contains(got, "reflected_routes") {
		t.Fatalf("reflected_routes was not stripped\n%s", got)
	}
	if strings.Count(got, "resource_parser_url=") != 1 || strings.Contains(got, "example.com/old.js") {
		t.Fatalf("resource_parser_url was not replaced once\n%s", got)
	}
}

func TestMergeQuantumultXKeepsRules(t *testing.T) {
	subscription := `
[dns]
no-ipv6
server=223.5.5.5
server=127.0.0.1
# comment
[policy]
static=bad, direct
[server_local]
shadowsocks=1.2.3.4:443, method=aes-128-gcm, password=secret, tag=日本 1
passphrase = hidden
[server_remote]
https://example.com/nodes, tag=extra, update-interval=86400, opt-parser=true, enabled=true
http://127.0.0.1/local, tag=bad, enabled=true
[mitm]
passphrase = hidden
p12 = hidden
hostname = evil.example
`
	got, err := MergeQuantumultX(baseProfile, subscription, "https://example.com/airport")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"no-system",
		"no-ipv6",
		"prefer-doh3",
		"doh-server=https://dns.alidns.com/dns-query,https://doh.pub/dns-query",
		"server=223.5.5.5",
		"static=🤖 AI, direct",
		"shadowsocks=1.2.3.4:443, method=aes-128-gcm, password=secret, udp-relay=true, tag=日本 1",
		"https://example.com/nodes, tag=extra, update-interval=86400, opt-parser=true, enabled=true",
		"https://example.com/rules.list, tag=labs-01",
		"https://example.com/ad.conf, tag=ad",
		"hostname = -testflight.apple.com",
		"resource_parser_url=",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	for _, banned := range []string{"static=bad", "server=127.0.0.1", "127.0.0.1/local", "passphrase", "p12", "evil.example", "https://example.com/airport"} {
		if strings.Contains(got, banned) {
			t.Fatalf("kept %q\n%s", banned, got)
		}
	}
}

func TestMergeFallsBackToSubscriptionURL(t *testing.T) {
	subscription := `
dns:
  ipv6: false
  nameserver:
    - 223.5.5.5
    - https://dns.alidns.com/dns-query
    - 10.0.0.1
  nameserver-policy:
    '+.icloud.com': 119.29.29.29
proxies:
  - name: a
    type: ss
`
	got, err := MergeQuantumultX(baseProfile, subscription, "https://example.com/airport")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"no-ipv6",
		"server=223.5.5.5",
		"doh-server=https://dns.alidns.com/dns-query",
		"server=/*.icloud.com/119.29.29.29",
		"https://example.com/airport, tag=subscription, update-interval=86400, opt-parser=true, enabled=true",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "10.0.0.1") || strings.Contains(got, "type=ss") {
		t.Fatalf("copied unsupported clash content\n%s", got)
	}
}

func TestMergeDecodesBase64Profile(t *testing.T) {
	encoded := "W2Ruc10Kbm8taXB2NgpzZXJ2ZXI9MjIzLjUuNS41Cgpbc2VydmVyX2xvY2FsXQp0cm9qYW49ZXhhbXBsZS5jb206NDQzLCBwYXNzd29yZD1zZWNyZXQsIHRhZz3ml6XmnKw="
	got, err := MergeQuantumultX(baseProfile, encoded, "https://example.com/airport")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "trojan=example.com:443, password=secret, udp-relay=true, tag=日本") || !strings.Contains(got, "server=223.5.5.5") {
		t.Fatalf("decoded profile was not merged\n%s", got)
	}
	if strings.Contains(got, "tag=subscription") {
		t.Fatal("fallback remote added beside decoded nodes")
	}
}

func TestMergeRealProfile(t *testing.T) {
	root := filepath.Join("..")
	files, err := rules.Render(root)
	if err != nil {
		t.Fatal(err)
	}
	base := files["clients/quantumultx.conf"]
	got, err := MergeQuantumultX(base, "[dns]\nno-system\nserver=119.29.29.29\n", "https://example.com/airport")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "server=119.29.29.29") || !strings.Contains(got, "static=AI,") {
		t.Fatalf("real profile merge changed shape\n%s", got[:400])
	}
	for _, want := range []string{"no-system", "prefer-doh3", "fallback_udp_policy=reject", "doh-server=https://dns.alidns.com/dns-query,https://doh.pub/dns-query"} {
		if !strings.Contains(got, want) {
			t.Fatalf("real profile dropped %s", want)
		}
	}
	if strings.Contains(got, "passphrase =") || strings.Contains(got, "p12 =") {
		t.Fatal("certificate material appeared")
	}
}

func TestScreenURL(t *testing.T) {
	rejected := []string{
		"",
		"ftp://example.com/a",
		"file:///etc/passwd",
		"https://localhost/a",
		"https://printer.local/a",
		"http://127.0.0.1/a",
		"http://10.1.2.3/a",
		"http://192.168.1.1/a",
		"http://169.254.169.254/latest",
		"http://[::1]/a",
		"http://100.64.0.1/a",
		"https://example.com/a,b",
	}
	for _, raw := range rejected {
		if err := ScreenURL(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if err := ScreenURL("https://example.com/airport?token=1"); err != nil {
		t.Fatal(err)
	}
}

func TestHandlerMerge(t *testing.T) {
	orig := fetchText
	resetRuleCache()
	t.Cleanup(func() {
		fetchText = orig
		resetRuleCache()
		profileMu.Lock()
		profileBody = ""
		profileAt = profileAt.Add(-timeHour)
		profileMu.Unlock()
	})
	t.Setenv("RULES_PROFILE_URL", "https://example.com/profile")
	fetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/profile":
			return baseProfile, nil
		case "https://example.com/rules.list":
			return "# comment\nDOMAIN-SUFFIX,example.com\nPROCESS-NAME,v2ray\nIP-CIDR,1.2.3.0/24,no-resolve\n", nil
		case "https://example.com/airport":
			return "[dns]\nno-ipv6\n[server_local]\nvmess=example.com:443, method=chacha20-ietf-poly1305, password=secret, tag=日本\n", nil
		default:
			t.Fatalf("unexpected fetch %s", raw)
			return "", nil
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/qx?url=https%3A%2F%2Fexample.com%2Fairport", nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "vmess=example.com:443") || !strings.Contains(body, "no-ipv6") {
		t.Fatalf("body:\n%s", body)
	}
	if !strings.Contains(body, "HOST-SUFFIX,example.com,🎯 全球直连") || !strings.Contains(body, "IP-CIDR,1.2.3.0/24,🎯 全球直连,no-resolve") {
		t.Fatalf("rules were not inlined:\n%s", body)
	}
	stunAt := strings.Index(body, "host-keyword, stun, 默认代理")
	hostAt := strings.Index(body, "HOST-SUFFIX,example.com,🎯 全球直连")
	finalAt := strings.Index(body, "final, 🐟 漏网之鱼")
	if stunAt < 0 || hostAt < 0 || finalAt < 0 || stunAt > hostAt || hostAt > finalAt {
		t.Fatalf("stun filter was not kept ahead of remote rules:\n%s", body)
	}
	if strings.Contains(body, "https://example.com/rules.list") || strings.Contains(body, "PROCESS-NAME") {
		t.Fatalf("remote filter or skipped rule remained:\n%s", body)
	}
	if !strings.Contains(body, "https://example.com/ad.conf") {
		t.Fatalf("rewrite remote was removed:\n%s", body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("cache header %q", rec.Header().Get("Cache-Control"))
	}

	rejected := httptest.NewRequest(http.MethodGet, "/api/qx?url=http%3A%2F%2F127.0.0.1%2Fa", nil)
	rec = httptest.NewRecorder()
	Handler(rec, rejected)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("private url status %d", rec.Code)
	}
}

const timeHour = 60 * 60 * 1e9

func TestExpandFiltersInlinesInOrder(t *testing.T) {
	resetRuleCache()
	t.Cleanup(resetRuleCache)
	orig := fetchText
	t.Cleanup(func() { fetchText = orig })
	profile := `
[filter_remote]
https://example.com/one.list, tag=labs-01, force-policy=🎯 全球直连, update-interval=86400, opt-parser=true, enabled=true
https://example.com/two.list, tag=labs-02, force-policy=🤖 AI, update-interval=86400, opt-parser=true, enabled=true
https://example.com/off.list, tag=labs-03, force-policy=🚫 广告拦截, enabled=false

[filter_local]
final, 🐟 漏网之鱼

[rewrite_remote]
https://example.com/ad.conf, tag=ad, enabled=true
`
	fetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/one.list":
			return "# c\nDOMAIN-SUFFIX,one.example # keep\nDOMAIN-SUFFIX,one.example\nPROCESS-NAME,v2ray\nIP-CIDR6,2001:db8::/32,no-resolve\nIP-CIDR6,113.248.172.245/32,no-resolve\nGEOIP,cn,DIRECT\n", nil
		case "https://example.com/two.list":
			return "DOMAIN,ai.example.com,DIRECT\nDOMAIN-KEYWORD,claude\n", nil
		default:
			t.Fatalf("unexpected fetch %s", raw)
			return "", nil
		}
	}
	got := expandFilters(context.Background(), profile)
	want := []string{
		expandedFilterBanner,
		"HOST-SUFFIX,one.example,🎯 全球直连",
		"IP6-CIDR,2001:db8::/32,🎯 全球直连,no-resolve",
		"IP-CIDR,113.248.172.245/32,🎯 全球直连,no-resolve",
		"GEOIP,CN,🎯 全球直连",
		"HOST,ai.example.com,🤖 AI",
		"HOST-KEYWORD,claude,🤖 AI",
		"final, 🐟 漏网之鱼",
		"https://example.com/ad.conf",
	}
	for i, item := range want {
		if !strings.Contains(got, item) {
			t.Fatalf("missing %q\n%s", item, got)
		}
		if i > 0 && strings.Index(got, want[i-1]) > strings.Index(got, item) {
			t.Fatalf("order broken at %q\n%s", item, got)
		}
	}
	if strings.Contains(got, "IP6-CIDR,113.248.172.245/32") || strings.Contains(got, "https://example.com/one.list") || strings.Contains(got, "PROCESS-NAME") || strings.Count(got, "HOST-SUFFIX,one.example") != 1 {
		t.Fatalf("filter remote leaked or duplicate kept\n%s", got)
	}
}

func TestExpandFiltersKeepsRemoteWhenOneListFails(t *testing.T) {
	resetRuleCache()
	t.Cleanup(resetRuleCache)
	orig := fetchText
	t.Cleanup(func() { fetchText = orig })
	profile := `
[filter_remote]
https://example.com/one.list, tag=labs-01, force-policy=🎯 全球直连, update-interval=86400, opt-parser=true, enabled=true
https://example.com/two.list, tag=labs-02, force-policy=🤖 AI, update-interval=86400, opt-parser=true, enabled=true

[filter_local]
final, 🐟 漏网之鱼
`
	fetchText = func(_ context.Context, raw string) (string, error) {
		if raw == "https://example.com/one.list" {
			return "DOMAIN-SUFFIX,one.example\n", nil
		}
		return "", fmt.Errorf("订阅下载失败")
	}
	got := expandFilters(context.Background(), profile)
	if strings.Contains(got, "HOST-SUFFIX,one.example") || strings.Contains(got, expandedFilterBanner) {
		t.Fatalf("partial inline reordered rules\n%s", got)
	}
	if !strings.Contains(got, "https://example.com/two.list") {
		t.Fatalf("remote rules were dropped\n%s", got)
	}
}

func TestExpandFiltersRejectsHTML(t *testing.T) {
	resetRuleCache()
	t.Cleanup(resetRuleCache)
	orig := fetchText
	t.Cleanup(func() { fetchText = orig })
	profile := `
[filter_remote]
https://example.com/rules.list, tag=labs-01, force-policy=🎯 全球直连, opt-parser=false, enabled=true

[filter_local]
final, 🐟 漏网之鱼
`
	fetchText = func(context.Context, string) (string, error) {
		return "<!DOCTYPE html><html></html>", nil
	}
	got := expandFilters(context.Background(), profile)
	if !strings.Contains(got, "https://example.com/rules.list") || strings.Contains(got, expandedFilterBanner) {
		t.Fatalf("html was inlined\n%s", got)
	}
}

func TestExpandRealProfile(t *testing.T) {
	resetRuleCache()
	t.Cleanup(resetRuleCache)
	orig := fetchText
	t.Cleanup(func() { fetchText = orig })
	files, err := rules.Render(filepath.Join(".."))
	if err != nil {
		t.Fatal(err)
	}
	base := files["clients/quantumultx.conf"]
	sections := splitSections(base)
	refs, ok := parseRemoteRefs(sections["filter_remote"])
	if !ok || len(refs) < 10 {
		t.Fatalf("refs %d ok %v", len(refs), ok)
	}
	fetchText = func(_ context.Context, raw string) (string, error) {
		for i, ref := range refs {
			if raw == ref.url {
				return fmt.Sprintf("DOMAIN-SUFFIX,u%d.example\nIP-CIDR,10.%d.0.0/16,no-resolve\n", i, i%200), nil
			}
		}
		t.Fatalf("unexpected fetch %s", raw)
		return "", nil
	}
	got := expandFilters(context.Background(), base)
	last := -1
	for i, ref := range refs {
		line := fmt.Sprintf("HOST-SUFFIX,u%d.example,%s", i, ref.policy)
		idx := strings.Index(got, line)
		if idx < 0 || idx < last {
			t.Fatalf("missing or unordered %s", line)
		}
		last = idx
	}
	for _, want := range []string{
		"static=AI,",
		"final, 漏网之鱼",
		"https://ddgksf2013.top/rewrite/StartUpAds.conf",
		"[server_remote]",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(got, "https://raw.githubusercontent.com/ACL4SSR/ACL4SSR/master/Clash/BanAD.list") {
		t.Fatal("filter remote remained")
	}
}

func TestRejectsUnknownClient(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/qx?client=nope", nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestDispatchShadowrocketPath(t *testing.T) {
	orig := serve.FetchText
	serve.ResetCache()
	t.Cleanup(func() {
		serve.FetchText = orig
		serve.ResetCache()
	})
	t.Setenv("RULES_SR_URL", "https://example.com/sr.conf")
	serve.FetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/sr.conf":
			return "[General]\nupdate-url = https://example.com/old\n\n[Proxy]\n\n[Proxy Group]\n\n[Rule]\nRULE-SET,https://example.com/one.list,DIRECT\nFINAL,DIRECT\n", nil
		case "https://example.com/one.list":
			return "DOMAIN-SUFFIX,one.example\n", nil
		default:
			t.Fatalf("unexpected %s", raw)
			return "", nil
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/sr", nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DOMAIN-SUFFIX,one.example,DIRECT") {
		t.Fatalf("status %d\n%s", rec.Code, rec.Body.String())
	}
}

func TestMergeWithoutURLUsesNodes(t *testing.T) {
	got, err := MergeQuantumultX(baseProfile, "[server_local]\ntrojan=example.com:443, password=secret, tag=日本\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "trojan=example.com:443, password=secret, udp-relay=true, tag=日本") {
		t.Fatalf("%s", got)
	}
	if strings.Contains(got, "tag=subscription") {
		t.Fatal("empty url became a remote")
	}
}

func TestMergeWithoutNodesOrURL(t *testing.T) {
	_, err := MergeQuantumultX(baseProfile, "[dns]\nno-ipv6\n", "")
	if err == nil || err.Error() != "没有节点" {
		t.Fatalf("%v", err)
	}
	_, err = MergeQuantumultX(baseProfile, "[dns]\nno-ipv6\n", "http://127.0.0.1/a")
	if err == nil || err.Error() != "订阅链接无效" {
		t.Fatalf("%v", err)
	}
}

func TestMergeConvertsShadowrocket(t *testing.T) {
	body := "[Proxy]\n日本 = ss, example.com, 443, encrypt-method=aes-128-gcm, password=secret\n"
	got, err := MergeQuantumultX(baseProfile, body, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "shadowsocks=example.com:443") || !strings.Contains(got, "password=secret") {
		t.Fatalf("%s", got)
	}
}

func TestUploadMergesBody(t *testing.T) {
	orig := fetchText
	resetRuleCache()
	store := serve.NewMemoryStore()
	serve.SetStore(store)
	t.Cleanup(func() {
		fetchText = orig
		resetRuleCache()
		serve.SetStore(nil)
		profileMu.Lock()
		profileBody = ""
		profileAt = profileAt.Add(-timeHour)
		profileMu.Unlock()
	})
	t.Setenv("RULES_PROFILE_URL", "https://example.com/profile")
	t.Setenv("RULES_PUBLIC_BASE", "https://proxy.example")
	fetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/profile":
			return baseProfile, nil
		case "https://example.com/rules.list":
			return "DOMAIN-SUFFIX,example.com\n", nil
		default:
			t.Fatalf("unexpected fetch %s", raw)
			return "", nil
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx", strings.NewReader("[server_local]\nvmess=example.com:443, method=chacha20-ietf-poly1305, password=secret, tag=日本\n"))
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"url":"https://proxy.example/api/qx?id=`) {
		t.Fatalf("body %s", rec.Body.String())
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimPrefix(payload.URL, "https://proxy.example/api/qx?id=")
	saved, err := store.Get(t.Context(), "subs/qx/"+id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved, "vmess=example.com:443") || !strings.Contains(saved, "HOST-SUFFIX,example.com,🎯 全球直连") {
		t.Fatalf("saved missing pieces\n%s", saved)
	}
	if strings.Contains(saved, "https://example.com/rules.list") {
		t.Fatal("remote filter remained")
	}
	got := httptest.NewRequest(http.MethodGet, "/api/qx?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, got)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), "password=secret") {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}

	// One key per link, so the page can replace a link it did not save.
	key, err := serve.UpdateKey(t.Context(), "qx", id)
	if err != nil || !serve.ValidID(key) {
		t.Fatalf("key %q %v", key, err)
	}
	again := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+id+"&update="+key, strings.NewReader("[server_local]\ntrojan=example.com:8443, password=next, tag=大阪\n"))
	rec = httptest.NewRecorder()
	Handler(rec, again)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id) {
		t.Fatalf("overwrite %d %s", rec.Code, rec.Body.String())
	}
	saved, err = store.Get(t.Context(), "subs/qx/"+id)
	if err != nil || !strings.Contains(saved, "trojan=example.com:8443") || strings.Contains(saved, "vmess=example.com:443") {
		t.Fatalf("overwrite stored %v", err)
	}

	// The page needs the same id back, and the key that keeps updates open.
	var overwritten struct {
		URL       string `json:"url"`
		UpdateKey string `json:"updateKey"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &overwritten); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(overwritten.URL, "/api/qx?id="+id) {
		t.Fatalf("overwrite url %s", overwritten.URL)
	}
	if overwritten.UpdateKey != key {
		t.Fatalf("key came back as %q, want %q", overwritten.UpdateKey, key)
	}

	// A second upload keeps the same key, so the page can reuse it.
	next := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+id+"&update="+key, strings.NewReader("[server_local]\ntrojan=example.com:9443, password=later, tag=大阪\n"))
	rec = httptest.NewRecorder()
	Handler(rec, next)
	if rec.Code != http.StatusOK {
		t.Fatalf("reupload %d %s", rec.Code, rec.Body.String())
	}
	var reuploaded struct {
		UpdateKey string `json:"updateKey"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reuploaded); err != nil {
		t.Fatal(err)
	}
	if reuploaded.UpdateKey != key {
		t.Fatalf("key changed %q -> %q", key, reuploaded.UpdateKey)
	}

	// No key at all is refused once a key exists, so a leaked id alone is not
	// enough to replace the file.
	guessed := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+id, strings.NewReader("[server_local]\ntrojan=example.com:443, password=evil, tag=坏\n"))
	rec = httptest.NewRecorder()
	Handler(rec, guessed)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "更新密钥") {
		t.Fatalf("missing key %d %s", rec.Code, rec.Body.String())
	}

	// A wrong key leaves the stored file alone.
	wrong := strings.Repeat("0", 32)
	stale := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+id+"&update="+wrong, strings.NewReader("[server_local]\ntrojan=example.com:443, password=evil, tag=坏\n"))
	rec = httptest.NewRecorder()
	Handler(rec, stale)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "更新密钥不对") {
		t.Fatalf("wrong key %d %s", rec.Code, rec.Body.String())
	}
	if saved, err := store.Get(t.Context(), "subs/qx/"+id); err != nil || strings.Contains(saved, "evil") {
		t.Fatalf("wrong key wrote %v", err)
	}

	// A link that does not exist cannot be created by guessing an id.
	ghost := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+strings.Repeat("a", 32), strings.NewReader("[server_local]\ntrojan=example.com:443, password=ghost, tag=幽灵\n"))
	rec = httptest.NewRecorder()
	Handler(rec, ghost)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ghost id %d %s", rec.Code, rec.Body.String())
	}

	// A link stored before keys existed has none, and stays writable so the
	// clients already pointing at it can be corrected.
	oldID := strings.Repeat("b", 32)
	if err := store.Put(t.Context(), "subs/qx/"+oldID, "[dns]\n\n[server_local]\nvmess=old.example:443, password=old, tag=旧\n"); err != nil {
		t.Fatal(err)
	}
	legacy := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+oldID, strings.NewReader("[server_local]\ntrojan=legacy.example:443, password=legacy, tag=新\n"))
	rec = httptest.NewRecorder()
	Handler(rec, legacy)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy overwrite %d %s", rec.Code, rec.Body.String())
	}
	if key, err := serve.UpdateKey(t.Context(), "qx", oldID); err != nil || key == "" {
		t.Fatalf("legacy key %q %v", key, err)
	}

	// Updating with the right key writes again and keeps the url.
	right := httptest.NewRequest(http.MethodPost, "/api/qx?client=qx&id="+id+"&update="+key, strings.NewReader("[server_local]\ntrojan=example.com:8443, password=next, tag=东京\n"))
	rec = httptest.NewRecorder()
	Handler(rec, right)
	if rec.Code != http.StatusOK {
		t.Fatalf("right key %d %s", rec.Code, rec.Body.String())
	}
	if saved, err := store.Get(t.Context(), "subs/qx/"+id); err != nil || !strings.Contains(saved, "tag=东京") {
		t.Fatalf("right key stored %v", err)
	}
	// Deleting the link drops the key too, so its id cannot come back.
	del := httptest.NewRequest(http.MethodDelete, "/api/qx?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, del)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete %d %s", rec.Code, rec.Body.String())
	}
	if left, err := serve.UpdateKey(t.Context(), "qx", id); err != nil || left != "" {
		t.Fatalf("key survived delete %q %v", left, err)
	}

	missing := httptest.NewRequest(http.MethodGet, "/api/qx", nil)
	rec = httptest.NewRecorder()
	Handler(rec, missing)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "缺少 url") {
		t.Fatalf("bare get %d %s", rec.Code, rec.Body.String())
	}
	html := httptest.NewRequest(http.MethodPost, "/api/qx", strings.NewReader("<!DOCTYPE html><html></html>"))
	rec = httptest.NewRecorder()
	Handler(rec, html)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "配置不是订阅") {
		t.Fatalf("html %d %s", rec.Code, rec.Body.String())
	}
	bad := httptest.NewRequest(http.MethodGet, "/api/qx?id=nope", nil)
	rec = httptest.NewRecorder()
	Handler(rec, bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id %d", rec.Code)
	}
}

func TestUploadClashAndShadowrocket(t *testing.T) {
	orig := fetchText
	serveOrig := serve.FetchText
	resetRuleCache()
	serve.ResetCache()
	store := serve.NewMemoryStore()
	serve.SetStore(store)
	t.Cleanup(func() {
		fetchText = orig
		serve.FetchText = serveOrig
		resetRuleCache()
		serve.ResetCache()
		serve.SetStore(nil)
	})
	t.Setenv("RULES_SR_URL", "https://example.com/sr.conf")
	t.Setenv("RULES_FLCLASH_URL", "https://example.com/flclash.js")
	t.Setenv("RULES_PUBLIC_BASE", "https://proxy.example")
	srConf := "[General]\ndns-server = system\nupdate-url = https://example.com/old\n\n[Proxy]\n\n[Proxy Group]\n\n[Rule]\nRULE-SET,https://example.com/one.list,DIRECT\nFINAL,DIRECT\n"
	script := `function main(config) { var spec = {"groups":[{"name":"🤖 AI","type":"select","proxies":["DIRECT"]}],"rules":[{"kind":"url","group":"🤖 AI","url":"https://example.com/ai.list"},{"kind":"final","group":"🐟 漏网之鱼"}]}; return config; }
function buildGroup(group, exclude) { return group; }
`
	serve.FetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/sr.conf":
			return srConf, nil
		case "https://example.com/one.list":
			return "DOMAIN-SUFFIX,one.example\n", nil
		case "https://example.com/flclash.js":
			return script, nil
		case "https://example.com/ai.list":
			return "DOMAIN-SUFFIX,openai.com\n", nil
		default:
			t.Fatalf("unexpected %s", raw)
			return "", nil
		}
	}
	clash := "proxies:\n  - {name: 大阪, type: trojan, server: example.com, port: 443, password: secret, sni: example.com}\n"
	req := httptest.NewRequest(http.MethodPost, "/api/qx?client=sr", strings.NewReader(clash))
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("sr %d %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.URL, "https://proxy.example/api/sr?id=") {
		t.Fatalf("url %s", payload.URL)
	}
	id := strings.TrimPrefix(payload.URL, "https://proxy.example/api/sr?id=")
	saved, err := store.Get(t.Context(), "subs/sr/"+id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved, "大阪 = trojan, example.com, 443") || !strings.Contains(saved, "DOMAIN-SUFFIX,one.example,DIRECT") || !strings.Contains(saved, "update-url = "+payload.URL) {
		t.Fatalf("sr saved\n%s", saved)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/qx?client=flclash", strings.NewReader("[Proxy]\n日本 = ss, example.com, 443, encrypt-method=aes-128-gcm, password=secret\n"))
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clash %d %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	id = strings.TrimPrefix(payload.URL, "https://proxy.example/api/flclash?id=")
	saved, err = store.Get(t.Context(), "subs/flclash/"+id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(saved, "aes-128-gcm") || !strings.Contains(saved, "DOMAIN-SUFFIX,openai.com,🤖 AI") || !strings.Contains(saved, "allow-lan: false") {
		t.Fatalf("clash saved\n%s", saved)
	}
	got := httptest.NewRequest(http.MethodGet, "/api/flclash?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, got)
	if rec.Header().Get("Content-Type") != "text/yaml; charset=utf-8" {
		t.Fatalf("type %s", rec.Header().Get("Content-Type"))
	}
}

func TestDeleteStored(t *testing.T) {
	store := serve.NewMemoryStore()
	serve.SetStore(store)
	t.Cleanup(func() { serve.SetStore(nil) })
	const id = "0123456789abcdef0123456789abcdef"
	if err := store.Put(t.Context(), "subs/qx/"+id, "secret-body"); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), "subs/sr/"+id, "sr-body"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/qx?id="+id, nil)
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("delete %d %s", rec.Code, rec.Body.String())
	}
	if _, err := store.Get(t.Context(), "subs/qx/"+id); !serve.IsNotFound(err) {
		t.Fatalf("qx still stored %v", err)
	}
	if got, err := store.Get(t.Context(), "subs/sr/"+id); err != nil || got != "sr-body" {
		t.Fatalf("sr changed %q %v", got, err)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/qx?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("second %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/qx?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "订阅不存在") {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/sr?id="+id, nil)
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("sr delete %d %s", rec.Code, rec.Body.String())
	}
	if _, err := store.Get(t.Context(), "subs/sr/"+id); !serve.IsNotFound(err) {
		t.Fatalf("sr still stored %v", err)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/qx", nil)
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "链接无效") {
		t.Fatalf("missing %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodDelete, "/api/qx?client=flclash&id=nope", nil)
	rec = httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad id %d %s", rec.Code, rec.Body.String())
	}
}

func TestMergeBindsRegionPolicies(t *testing.T) {
	base := strings.Replace(baseProfile, "static=🤖 AI, direct", strings.Join([]string{
		"static=🤖 AI, 🇯🇵 日本节点, direct",
		"static=🇯🇵 日本节点, server-tag-regex=.*(日本|川日|东京|大阪|泉日|埼玉|沪日|深日|JP|Japan).*, img-url=https://cdn.test/jp.png",
		"static=🇭🇰 香港节点, server-tag-regex=.*(港|HK|hk|Hong Kong|HongKong|hongkong).*",
		"url-latency-benchmark=♻️ 日本自动, server-tag-regex=.*(日本|川日|东京|大阪|泉日|埼玉|沪日|深日|JP|Japan).*, check-interval=300, tolerance=50, img-url=https://cdn.test/auto.png",
		"static=🌐 全部节点, server-tag-regex=.*",
	}, "\n"), 1)
	subscription := "[server_local]\n" +
		"trojan=example.com:443, password=secret, tag=🇯🇵 Japan | 01\n" +
		"trojan=example.com:443, password=secret, tag=🇭🇰 Hong Kong | 01\n" +
		"trojan=example.com:443, password=secret, tag=Traffic: 1 GB\n"
	got, err := MergeQuantumultX(base, subscription, "")
	if err != nil {
		t.Fatal(err)
	}
	policy := sectionText(t, got, "policy")
	japan := policyLine(t, policy, "static=🇯🇵 日本节点,")
	if strings.Contains(japan, "server-tag-regex") || !strings.Contains(japan, "Japan | 01") || strings.Contains(japan, "🇯🇵 Japan") || strings.Contains(japan, "Hong Kong") || !strings.HasSuffix(japan, ", img-url=https://cdn.test/jp.png") {
		t.Fatalf("japan policy = %s", japan)
	}
	hongKong := policyLine(t, policy, "static=🇭🇰 香港节点,")
	if strings.Contains(hongKong, "Japan") || !strings.Contains(hongKong, "Hong Kong | 01") || strings.Contains(hongKong, "🇭🇰 Hong") {
		t.Fatalf("hong kong policy = %s", hongKong)
	}
	auto := policyLine(t, policy, "url-latency-benchmark=♻️ 日本自动,")
	if !strings.Contains(auto, "Japan | 01") || strings.Contains(auto, "🇯🇵 Japan") || !strings.Contains(auto, "check-interval=300") || strings.Contains(auto, "server-tag-regex") || !strings.HasSuffix(auto, ", img-url=https://cdn.test/auto.png") {
		t.Fatalf("auto policy = %s", auto)
	}
	all := policyLine(t, policy, "static=🌐 全部节点,")
	if strings.Contains(all, "Traffic") || !strings.Contains(all, "Japan | 01") || !strings.Contains(all, "Hong Kong | 01") {
		t.Fatalf("all policy = %s", all)
	}
	if !strings.Contains(policy, "static=🤖 AI, 🇯🇵 日本节点, direct") {
		t.Fatalf("ai policy changed\n%s", policy)
	}
	if strings.Contains(policy, "password=") || strings.Contains(policy, "example.com") {
		t.Fatal("policy contains a server secret or host")
	}
	servers := sectionText(t, got, "server_local")
	if !strings.Contains(servers, "tag=Japan | 01") || !strings.Contains(servers, "tag=Hong Kong | 01") || strings.Contains(servers, "🇯🇵") || strings.Contains(servers, "🇭🇰") {
		t.Fatalf("server tag kept emoji\n%s", servers)
	}
}

func sectionText(t *testing.T, config, name string) string {
	t.Helper()
	lines := strings.Split(config, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "["+name+"]" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("missing [%s]", name)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			end = i
			break
		}
	}
	return strings.Join(lines[start+1:end], "\n")
}

func policyLine(t *testing.T, policy, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(policy, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("missing %s\n%s", prefix, policy)
	return ""
}

func TestMergeQuantumultXDropsSystemDNS(t *testing.T) {
	subscription := "[dns]\nserver=/example.com/system\nserver=system\nserver=223.5.5.5\n[server_local]\ntrojan=example.com:443, password=pwd, tag=日本\n"
	got, err := MergeQuantumultX(baseProfile, subscription, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"no-system",
		"prefer-doh3",
		"doh-server=https://dns.alidns.com/dns-query,https://doh.pub/dns-query",
		"server=223.5.5.5",
		"fallback_udp_policy=reject",
		"dns_exclusion_list = ",
		"*.cmpassport.com",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s\n%s", want, got)
		}
	}
	if strings.Contains(got, "/system") || strings.Contains(got, "server=system") {
		t.Fatalf("system resolver kept\n%s", got)
	}
	if strings.Contains(got, "reflected_routes") {
		t.Fatalf("reflected_routes must not appear in merged QX config\n%s", got)
	}
}

func TestRegenEndpointGuarded(t *testing.T) {
	t.Setenv("LIST_PASSWORD", "s3cret-pass")
	serve.SetLister(func(ctx context.Context, prefix string) ([]serve.BlobEntry, error) {
		return nil, nil
	})
	t.Cleanup(func() { serve.SetLister(nil) })

	for _, pass := range []string{"", "wrong"} {
		req := httptest.NewRequest(http.MethodGet, "/api/regenerate", nil)
		if pass != "" {
			req.Header.Set("X-List-Password", pass)
		}
		rec := httptest.NewRecorder()
		Handler(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("pass %q got %d, want 401", pass, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/regenerate", nil)
	req.Header.Set("X-List-Password", "s3cret-pass")
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("empty rebuild %d %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Scanned int `json:"scanned"`
		Updated int `json:"updated"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Scanned != 0 || payload.Updated != 0 {
		t.Fatalf("empty listing produced work: %+v", payload)
	}
}

// TestRegenEndpointNarrowsToOne checks ?client=&id= processes only the one
// requested link, so a row-level button never rewrites the whole list.
func TestRegenEndpointNarrowsToOne(t *testing.T) {
	t.Setenv("LIST_PASSWORD", "s3cret-pass")
	t.Setenv("RULES_PROFILE_URL", "https://example.com/profile")
	t.Setenv("RULES_PUBLIC_BASE", "https://proxy.example")
	orig := fetchText
	resetRuleCache()
	store := serve.NewMemoryStore()
	serve.SetStore(store)
	t.Cleanup(func() {
		fetchText = orig
		resetRuleCache()
		serve.SetStore(nil)
		profileMu.Lock()
		profileBody = ""
		profileAt = profileAt.Add(-timeHour)
		profileMu.Unlock()
	})
	fetchText = func(_ context.Context, raw string) (string, error) {
		switch raw {
		case "https://example.com/profile":
			return baseProfile, nil
		case "https://example.com/rules.list":
			return "DOMAIN-SUFFIX,example.com\n", nil
		default:
			t.Fatalf("unexpected fetch %s", raw)
			return "", nil
		}
	}

	idA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa01"
	idB := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbb02"
	bodyA := "[dns]\nno-system\n[server_local]\nvmess=example.com:443, method=chacha20-ietf-poly1305, password=a, tag=日本\n\n[filter_local]\nfinal, direct\n"
	bodyB := "[dns]\nno-system\n[server_local]\nvmess=example.com:443, method=chacha20-ietf-poly1305, password=b, tag=日本\n\n[filter_local]\nfinal, direct\n"
	if err := store.Put(t.Context(), "subs/qx/"+idA, bodyA); err != nil {
		t.Fatal(err)
	}
	if err := store.Put(t.Context(), "subs/qx/"+idB, bodyB); err != nil {
		t.Fatal(err)
	}
	serve.SetLister(func(ctx context.Context, prefix string) ([]serve.BlobEntry, error) {
		t.Fatalf("single-target regenerate should not list all blobs")
		return nil, nil
	})
	t.Cleanup(func() { serve.SetLister(nil) })

	req := httptest.NewRequest(http.MethodGet, "/api/qx?regen=1&client=qx&id="+idB, nil)
	req.Header.Set("X-List-Password", "s3cret-pass")
	rec := httptest.NewRecorder()
	Handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("regen narrow %d %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Scanned int `json:"scanned"`
		Results []struct {
			ID string `json:"id"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Scanned != 1 || len(payload.Results) != 1 || payload.Results[0].ID != idB {
		t.Fatalf("narrowed regen touched wrong links: %+v", payload)
	}
	// idA was never touched: it keeps the placeholder body unchanged.
	if untouched, err := store.Get(t.Context(), "subs/qx/"+idA); err != nil || untouched != bodyA {
		t.Fatalf("idA changed: err=%v\n%s", err, untouched)
	}
}

func TestListEndpoint(t *testing.T) {
	t.Setenv("LIST_PASSWORD", "s3cret-pass")
	serve.SetLister(func(ctx context.Context, prefix string) ([]serve.BlobEntry, error) {
		return []serve.BlobEntry{
			{Pathname: "subs/qx/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa01", Size: 2048, UploadedAt: "2026-11-20T03:00:00Z"},
			{Pathname: "subs/sr/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbb02", Size: 500, UploadedAt: "2026-11-25T05:30:00Z"},
			{Pathname: "subs/flclash/cccccccccccccccccccccccccccccc03", Size: 1024 * 1024, UploadedAt: "2026-11-22T10:00:00Z"},
			{Pathname: "keys/qx/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa01", Size: 32, UploadedAt: "2026-11-20T03:00:00Z"},
			{Pathname: "subs/qx/not-a-valid-id", Size: 1, UploadedAt: "2026-11-20T03:00:00Z"},
		}, nil
	})
	t.Cleanup(func() { serve.SetLister(nil) })

	// No password and wrong password are refused.
	for _, pass := range []string{"", "wrong"} {
		req := httptest.NewRequest(http.MethodGet, "/api/list", nil)
		if pass != "" {
			req.Header.Set("X-List-Password", pass)
		}
		rec := httptest.NewRecorder()
		Handler(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("pass %q got %d, want 401", pass, rec.Code)
		}
	}

	// HTML table: newest first, keys/ and invalid ids skipped, type labels shown.
	htmlReq := httptest.NewRequest(http.MethodGet, "/api/list", nil)
	htmlReq.Header.Set("X-List-Password", "s3cret-pass")
	rec := httptest.NewRecorder()
	Handler(rec, htmlReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("list html %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"bbbbbb02", "cccccc03", "aaaaaa01", "Shadowrocket", "Clash", "Quantumult X", "<table>", "1.0 MB"} {
		if !strings.Contains(body, want) {
			t.Fatalf("html missing %q\n%s", want, body)
		}
	}
	if strings.Contains(body, "not-a-valid-id") {
		t.Fatal("invalid id leaked into html")
	}
	// Newest (sr, 2026-11-25) must appear before the oldest (qx, 2026-11-20).
	if strings.Index(body, "bbbbbb02") > strings.Index(body, "aaaaaa01") {
		t.Fatal("html not sorted newest first")
	}

	// JSON shape.
	jsonReq := httptest.NewRequest(http.MethodGet, "/api/list?format=json", nil)
	jsonReq.Header.Set("X-List-Password", "s3cret-pass")
	rec = httptest.NewRecorder()
	Handler(rec, jsonReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("list json %d %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Count int              `json:"count"`
		Links []serve.LinkInfo `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Count != 3 || len(payload.Links) != 3 {
		t.Fatalf("count %d links %d", payload.Count, len(payload.Links))
	}
	if payload.Links[0].Client != "sr" || payload.Links[0].Short != "bbbbbb02" {
		t.Fatalf("first link %+v", payload.Links[0])
	}
}
