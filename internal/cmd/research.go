package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/simplebytes-com/domaindetails-cli/internal/rdap"
	"github.com/simplebytes-com/domaindetails-cli/internal/whois"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(
		&cobra.Command{Use: "marketplace <domain>", Short: "Compare fixed asking prices by currency and check marketplace coverage", Args: cobra.ExactArgs(1), RunE: runMarket},
		&cobra.Command{Use: "availability <domain> [domain...]", Aliases: []string{"bulk"}, Short: "Check up to ten domains with independent availability results", Args: cobra.RangeArgs(1, 10), RunE: runAvailability},
		&cobra.Command{Use: "monitored", Short: "List your monitored names and IDs (DOMAINDETAILS_TOKEN)", Args: cobra.NoArgs, RunE: runAccount},
		&cobra.Command{Use: "changes <id>", Short: "Read recent changes for a monitored domain (DOMAINDETAILS_TOKEN)", Args: cobra.ExactArgs(1), RunE: runAccount},
		&cobra.Command{Use: "prices <id>", Short: "Read observed marketplace prices for a monitored domain (DOMAINDETAILS_TOKEN)", Args: cobra.ExactArgs(1), RunE: runAccount},
	)
}

func researchDomain(name string) (string, error) {
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if !isValidDomain(d) || net.ParseIP(d) != nil {
		return "", fmt.Errorf("expected a domain name")
	}
	return d, nil
}

func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	if !jsonOutput {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(v)
}

type availability struct {
	Domain    string `json:"domain"`
	Available *bool  `json:"available"`
	Method    string `json:"method,omitempty"`
}

func runAvailability(cmd *cobra.Command, args []string) error {
	seen := map[string]bool{}
	rows := []availability{}
	for _, name := range args {
		d, err := researchDomain(name)
		if err != nil {
			return err
		}
		if !seen[d] {
			rows = append(rows, availability{Domain: d})
			seen[d] = true
		}
	}
	registry, fallback := rdap.NewClient(false), whois.NewClient(false)
	for i, row := range rows {
		if cmd.Context().Err() != nil {
			return cmd.Context().Err()
		}
		data, err := registry.Lookup(row.Domain)
		if err != nil {
			data, err = fallback.Lookup(row.Domain)
		}
		if err == nil {
			rows[i].Method = data.Method
			rows[i].Available = &data.Available
		}
	}
	return writeAvailability(cmd, rows)
}

func writeAvailability(cmd *cobra.Command, rows []availability) error {
	if jsonOutput {
		return printJSON(cmd, rows)
	}
	for _, row := range rows {
		status := "unknown"
		if row.Available != nil {
			status = "registered"
			if *row.Available {
				status = "no registration found"
			}
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", row.Domain, status, row.Method); err != nil {
			return err
		}
	}
	return nil
}

func fetchResearch(req *http.Request, result any) error {
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req.Header.Set("User-Agent", whois.UserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Domain Details returned HTTP %d", resp.StatusCode)
	}
	body := io.LimitReader(resp.Body, maxResearchSize)
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType == "text/event-stream" && req.Method == http.MethodPost {
		return decodeMarketStream(body, result)
	}
	return json.NewDecoder(body).Decode(result)
}

const maxResearchSize = 4 << 20

// MCP can interleave progress notifications and unrelated messages with the
// requested result. Stop at our response even if the stream remains open.
func decodeMarketStream(body io.Reader, result any) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(nil, maxResearchSize)
	scanner.Split(sseLines())
	var data bytes.Buffer
	first := true
	for scanner.Scan() {
		line := scanner.Text()
		if first {
			// SSE allows one byte order mark at the start of the stream.
			line = strings.TrimPrefix(line, "\uFEFF")
			first = false
		}
		if line != "" {
			if value, ok := strings.CutPrefix(line, "data:"); ok {
				data.WriteString(strings.TrimPrefix(value, " "))
				data.WriteByte('\n')
			}
			continue
		}
		if data.Len() == 0 {
			continue
		}
		var msg struct {
			ID            json.RawMessage
			Result, Error json.RawMessage
		}
		if json.Unmarshal(data.Bytes(), &msg) == nil && string(msg.ID) == "1" && (msg.Result != nil || msg.Error != nil) {
			return json.Unmarshal(data.Bytes(), result)
		}
		data.Reset()
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return fmt.Errorf("marketplace stream ended before the requested response")
}

// sseLines splits on CR, LF or CRLF, the three line endings SSE allows.
// A CR at the end of the buffered data ends its line at once, so a response
// on a stream that stays open is not held back waiting for a possible LF.
func sseLines() bufio.SplitFunc {
	skipLF := false
	return func(data []byte, atEOF bool) (int, []byte, error) {
		start := 0
		if skipLF && len(data) > 0 {
			if data[0] == '\n' {
				start = 1
			}
			skipLF = false
		}
		if i := bytes.IndexAny(data[start:], "\r\n"); i >= 0 {
			end := start + i
			if data[end] == '\r' {
				if end+1 < len(data) && data[end+1] == '\n' {
					return end + 2, data[start:end], nil
				}
				skipLF = end+1 == len(data)
			}
			return end + 1, data[start:end], nil
		}
		if atEOF && len(data) > start {
			return len(data), data[start:], nil
		}
		if start > 0 {
			return start, nil, nil
		}
		return 0, nil, nil
	}
}

type listing struct {
	Marketplace string   `json:"marketplace"`
	ListingType string   `json:"listingType"`
	Price       *float64 `json:"price"`
	Currency    string   `json:"currency"`
	URL         string   `json:"url"`
}

type dnsSale struct {
	Status string `json:"status"`
	Prices []struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	} `json:"prices"`
}

type marketData struct {
	DirectSale  *dnsSale             `json:"directSale,omitempty"`
	Domain      string               `json:"domain"`
	Found       *bool                `json:"found"`
	Coverage    string               `json:"coverageStatus"`
	Checked     []string             `json:"checkedMarketplaces"`
	Unreachable []string             `json:"unreachableMarketplaces"`
	Listings    []listing            `json:"listings"`
	Fixed       map[string][]listing `json:"fixedPricesByCurrency"`
}

func (data *marketData) compare() {
	data.Fixed = map[string][]listing{}
	checked := map[string]bool{}
	for _, m := range data.Checked {
		checked[m] = true
	}
	for _, m := range data.Unreachable {
		delete(checked, m)
	}
	filtered := []listing{}
	for _, l := range data.Listings {
		if !checked[l.Marketplace] {
			continue
		}
		filtered = append(filtered, l)
		if l.ListingType == "buy_now" && l.Price != nil && *l.Price > 0 && l.Currency != "" {
			data.Fixed[l.Currency] = append(data.Fixed[l.Currency], l)
		}
	}
	data.Listings = filtered
	for _, group := range data.Fixed {
		sort.SliceStable(group, func(i, j int) bool { return *group[i].Price < *group[j].Price })
	}
	if len(filtered) > 0 {
		v := true
		data.Found = &v
	} else if data.Coverage != "complete" || len(checked) == 0 || len(data.Unreachable) > 0 || (data.Found != nil && *data.Found) {
		data.Found = nil
	}
}

func runMarket(cmd *cobra.Command, args []string) error {
	d, err := researchDomain(args[0])
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "marketplace_search", "arguments": map[string]string{"domain": d}}})
	req, err := http.NewRequestWithContext(cmd.Context(), http.MethodPost, "https://mcp.domaindetails.com/mcp", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	var msg struct {
		ID     int
		Result struct{ StructuredContent marketData }
	}
	if err := fetchResearch(req, &msg); err != nil {
		return err
	}
	data := msg.Result.StructuredContent
	if msg.ID != 1 || data.Domain != d || data.Checked == nil || data.Unreachable == nil || data.Listings == nil {
		return fmt.Errorf("no reliable marketplace response")
	}
	data.compare()
	return printJSON(cmd, data)
}

func accountPath(name string, args []string) (string, error) {
	if name == "monitored" {
		return "/monitored-domains", nil
	}
	id, err := strconv.ParseUint(args[0], 10, 31)
	if err != nil || id == 0 {
		return "", fmt.Errorf("expected a positive monitored domain ID")
	}
	switch name {
	case "changes":
		return fmt.Sprintf("/domain-history/%d?changesOnly=true&limit=50", id), nil
	case "prices":
		return fmt.Sprintf("/aftermarket-monitor/%d/price-series?limit=100", id), nil
	default:
		return "", fmt.Errorf("unknown monitor command")
	}
}

func runAccount(cmd *cobra.Command, args []string) error {
	path, err := accountPath(cmd.Name(), args)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(os.Getenv("DOMAINDETAILS_TOKEN"))
	if token == "" {
		return fmt.Errorf("set DOMAINDETAILS_TOKEN to a Domain Details session bearer token")
	}
	req, err := http.NewRequestWithContext(cmd.Context(), http.MethodGet, "https://api.domaindetails.com/api"+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	// Avoid printing account notes and entire registration snapshots.
	var payload any
	switch cmd.Name() {
	case "monitored":
		payload = &struct {
			Domains []struct {
				ID          int     `json:"id"`
				Domain      string  `json:"domain"`
				LastChecked *string `json:"last_checked"`
				Paused      bool    `json:"paused"`
			} `json:"domains"`
		}{}
	case "changes":
		payload = &struct {
			History []struct {
				LookupTime string          `json:"lookupTime"`
				Changes    json.RawMessage `json:"changes"`
			} `json:"history"`
		}{}
	case "prices":
		payload = &json.RawMessage{}
	}
	if err := fetchResearch(req, payload); err != nil {
		return err
	}
	return printJSON(cmd, payload)
}
