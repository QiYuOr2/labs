package serve

import (
	"context"
	"sort"
	"strings"
	"time"
)

// LinkInfo is one generated subscription link, reduced to what the table shows.
type LinkInfo struct {
	ID         string `json:"id"`
	Short      string `json:"short"`      // last 8 hex chars of the id, for quick eyeballing
	Client     string `json:"client"`     // qx | sr | flclash
	ClientName string `json:"clientName"` // human label
	UpdatedAt  string `json:"updatedAt"`  // RFC3339, from the blob metadata
	Size       int64  `json:"size"`
}

// MergeOrder is the order merged configs place their server section and DNS.
// Regenerate relies on it to slice a stored file back into the node block that
// came from the upload so rules and profile sections can be refreshed cleanly.
type MergeOrder struct {
	ServerTag string // [server_local] / [Proxy] / proxies:
	DNSMarker string // [dns] / [General] / dns:
}

// Regenerate rebuilds a stored merged config against the current rules and
// returns the body to write back. It always returns the freshly built body
// whenever the stored file yields a rebuildable upload slice, so any change in
// the maintained profile (dns, general, tun loopback) or rule set is picked up
// even when the node block itself did not move. The bool reports whether a
// write is needed; it is false only when there is nothing to rebuild (no server
// block) or the rebuilt body is byte-for-byte identical.
func Regenerate(stored, rebuilt string, order MergeOrder) (string, bool) {
	if StoredUpload(stored, order) == "" {
		return stored, false
	}
	if normalize(stored) == normalize(rebuilt) {
		return stored, false
	}
	return rebuilt, true
}

// StoredUpload returns the node sections of a stored merged file that came from
// the original upload. Regenerate feeds this slice back to the builder so nodes
// (and remote subscription lines) survive while rules are refreshed.
func StoredUpload(stored string, order MergeOrder) string {
	return splitUpload(stored, order)
}

func splitUpload(body string, order MergeOrder) string {
	if isHeader(order.ServerTag) {
		sections := splitSections(body)
		if sections == nil {
			return ""
		}
		var parts []string
		if strings.EqualFold(order.ServerTag, "[server_local]") {
			if block := nonEmptySection("[server_remote]", sections["server_remote"]); block != "" {
				parts = append(parts, block)
			}
			if block := nonEmptySection("[server_local]", sections["server_local"]); block != "" {
				parts = append(parts, block)
			}
		} else {
			name := strings.ToLower(order.ServerTag[1 : len(order.ServerTag)-1])
			if block := nonEmptySection(order.ServerTag, sections[name]); block != "" {
				parts = append(parts, block)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	lines := strings.Split(normalize(body), "\n")
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if order.ServerTag != "" {
			if trimmed == order.ServerTag {
				start = i
				break
			}
			continue
		}
		if order.DNSMarker != "" && strings.HasPrefix(trimmed, order.DNSMarker) {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "" {
			end = i
			break
		}
	}
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if end <= start {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

func nonEmptySection(header string, lines []string) string {
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		kept = append(kept, trimmed)
	}
	if len(kept) == 0 {
		return ""
	}
	return header + "\n" + strings.Join(kept, "\n")
}

// RegenerateOrder returns the markers Regenerate should slice on for a client.
func RegenerateOrder(client string) MergeOrder {
	switch client {
	case "sr":
		return MergeOrder{ServerTag: "[Proxy]", DNSMarker: "[General]"}
	case "flclash":
		return MergeOrder{ServerTag: "proxies:", DNSMarker: "dns:"}
	default:
		return MergeOrder{ServerTag: "[server_local]", DNSMarker: "[dns]"}
	}
}

// ClientLabel is the human-readable name for a stored client key.
func ClientLabel(client string) string {
	switch client {
	case "sr":
		return "Shadowrocket"
	case "flclash":
		return "Clash"
	default:
		return "Quantumult X"
	}
}

// listBlobsFn is the blob lister. Tests swap it so a memory fixture can drive
// ListLinks without a network call.
var listBlobsFn = ListBlobs

// SetLister replaces the blob lister for tests. Pass nil to restore the real one.
func SetLister(fn func(ctx context.Context, prefix string) ([]BlobEntry, error)) {
	if fn == nil {
		listBlobsFn = ListBlobs
		return
	}
	listBlobsFn = fn
}

// ListLinks reads every stored subscription under subs/ and returns them
// newest first. Keys live under keys/ and are skipped on purpose.
func ListLinks(ctx context.Context) ([]LinkInfo, error) {
	entries, err := listBlobsFn(ctx, "subs/")
	if err != nil {
		return nil, err
	}
	links := make([]LinkInfo, 0, len(entries))
	for _, entry := range entries {
		// pathname looks like subs/<client>/<id>
		parts := strings.Split(entry.Pathname, "/")
		if len(parts) != 3 || parts[0] != "subs" {
			continue
		}
		client, id := parts[1], parts[2]
		if !ValidID(id) {
			continue
		}
		short := id
		if len(short) > 8 {
			short = short[len(short)-8:]
		}
		links = append(links, LinkInfo{
			ID:         id,
			Short:      short,
			Client:     client,
			ClientName: ClientLabel(client),
			UpdatedAt:  entry.UploadedAt,
			Size:       entry.Size,
		})
	}
	sort.Slice(links, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, links[i].UpdatedAt)
		tj, _ := time.Parse(time.RFC3339, links[j].UpdatedAt)
		if ti.Equal(tj) {
			return links[i].ID > links[j].ID
		}
		return ti.After(tj)
	})
	return links, nil
}
