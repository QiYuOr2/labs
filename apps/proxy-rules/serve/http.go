package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxBody = 8 << 20

// FetchText downloads a public URL. Tests replace it.
var FetchText = GetText

// Screen reports whether raw is safe to fetch.
func Screen(raw string) error {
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
	host := parsed.Hostname()
	if !HostAllowed(host) {
		return fmt.Errorf("订阅链接无效")
	}
	if ip := net.ParseIP(host); ip != nil && RejectedIP(ip) {
		return fmt.Errorf("订阅链接无效")
	}
	return nil
}

// HostAllowed reports whether host is a public hostname safe to contact.
func HostAllowed(host string) bool {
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

// RejectedIP reports whether ip is private, local, multicast, CGNAT, or unspecified.
func RejectedIP(ip net.IP) bool {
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
			if RejectedIP(ip.IP) {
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
		return Screen(req.URL.String())
	},
}

// GetText downloads a public URL and refuses redirects to local addresses.
func GetText(ctx context.Context, raw string) (string, error) {
	if err := Screen(raw); err != nil {
		return "", err
	}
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
		resp, err := safeHTTPClient.Do(req)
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

type cacheItem struct {
	body string
	at   time.Time
}

var (
	cacheMu sync.Mutex
	cache   map[string]cacheItem
	waiting map[string]chan struct{}
)

// ResetCache drops downloaded profiles and rule lists.
func ResetCache() {
	cacheMu.Lock()
	cache = nil
	waiting = nil
	cacheMu.Unlock()
}

// LoadText returns a cached body, fetching it when the cache is stale.
func LoadText(ctx context.Context, raw string, ttl time.Duration) (string, error) {
	return LoadTextWith(ctx, raw, ttl, FetchText)
}

// LoadTextWith shares the in-memory singleflight cache with a custom fetcher.
func LoadTextWith(ctx context.Context, raw string, ttl time.Duration, fetch func(context.Context, string) (string, error)) (string, error) {
	if fetch == nil {
		fetch = FetchText
	}
	if body, ok := fresh(raw, ttl); ok {
		return body, nil
	}
	cacheMu.Lock()
	if body, ok := freshLocked(raw, ttl); ok {
		cacheMu.Unlock()
		return body, nil
	}
	if waiting == nil {
		waiting = make(map[string]chan struct{})
	}
	if wait, ok := waiting[raw]; ok {
		cacheMu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if body, ok := fresh(raw, ttl); ok {
			return body, nil
		}
		return fetchStore(ctx, raw, fetch)
	}
	wait := make(chan struct{})
	waiting[raw] = wait
	cacheMu.Unlock()

	body, err := fetchStore(ctx, raw, fetch)
	cacheMu.Lock()
	delete(waiting, raw)
	close(wait)
	cacheMu.Unlock()
	return body, err
}

func fetchStore(ctx context.Context, raw string, fetch func(context.Context, string) (string, error)) (string, error) {
	body, err := fetch(ctx, raw)
	if err != nil {
		body, err = fetch(ctx, raw)
	}
	if err != nil {
		if stale, ok := anyCached(raw); ok {
			return stale, nil
		}
		return "", err
	}
	cacheMu.Lock()
	if cache == nil {
		cache = make(map[string]cacheItem)
	}
	cache[raw] = cacheItem{body: body, at: time.Now()}
	cacheMu.Unlock()
	return body, nil
}

func fresh(raw string, ttl time.Duration) (string, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	return freshLocked(raw, ttl)
}

func freshLocked(raw string, ttl time.Duration) (string, bool) {
	item, ok := cache[raw]
	if !ok || time.Since(item.at) >= ttl {
		return "", false
	}
	return item.body, true
}

func anyCached(raw string) (string, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	item, ok := cache[raw]
	if !ok || item.body == "" {
		return "", false
	}
	return item.body, true
}

// Forget removes one cached document so a bad payload is not reused.
func Forget(raw string) {
	cacheMu.Lock()
	delete(cache, raw)
	cacheMu.Unlock()
}
