package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/spf13/cobra"
)

func TestMarketContract(t *testing.T) {
	var contract struct{ Examples []struct{ Marketplace *bool } }
	b, err := os.ReadFile("../../contracts/domain-v1.json")
	if err != nil || json.Unmarshal(b, &contract) != nil || len(contract.Examples) == 0 {
		t.Fatal("missing lookup examples")
	}
	for _, row := range contract.Examples {
		data := marketData{Checked: []string{"sedo"}, Found: row.Marketplace, Coverage: "complete"}
		if row.Marketplace == nil {
			data.Unreachable = []string{"atom"}
		} else if *row.Marketplace {
			data.Listings = []listing{{Marketplace: "sedo"}}
		}
		data.compare()
		if (data.Found == nil) != (row.Marketplace == nil) || (data.Found != nil && *data.Found != *row.Marketplace) {
			t.Fatal("marketplace tri-state not preserved")
		}
	}
}

func TestComparison(t *testing.T) {
	var market marketData
	if err := json.Unmarshal([]byte(`{"checkedMarketplaces":["a","b","c","d","e"],"unreachableMarketplaces":["e"],"listings":[
 {"marketplace":"a","listingType":"buy_now","price":80,"currency":"USD"},
 {"marketplace":"b","listingType":"buy_now","price":40,"currency":"USD"},
 {"marketplace":"c","listingType":"buy_now","price":20,"currency":"EUR"},
 {"marketplace":"d","listingType":"auction","price":1,"currency":"USD"},
 {"marketplace":"e","listingType":"buy_now","price":2,"currency":"USD"}]}`), &market); err != nil {
		t.Fatal(err)
	}
	market.compare()
	if len(market.Fixed["USD"]) != 2 || *market.Fixed["USD"][0].Price != 40 || len(market.Fixed["EUR"]) != 1 || len(market.Listings) != 4 {
		t.Fatal(market)
	}
}

func TestAccountPath(t *testing.T) {
	for _, id := range []string{"0", "-1", "1?token", "..", "1e4"} {
		if _, err := accountPath("prices", []string{id}); err == nil {
			t.Error(id)
		}
	}
	p, err := accountPath("changes", []string{"12"})
	if err != nil || p != "/domain-history/12?changesOnly=true&limit=50" {
		t.Fatal(p, err)
	}
	for _, bad := range []string{"http://example.com", "127.0.0.1", "example.com/query"} {
		if _, err := researchDomain(bad); err == nil {
			t.Error(bad)
		}
	}
}

func TestFetchResearchTransport(t *testing.T) {
	for _, tc := range []struct {
		contentType, body string
		wantErr           bool
	}{
		{"application/json", `{"id":1,"result":"ok"}`, false},
		{"text/event-stream; charset=utf-8", ": ping\r\n\r\ndata: {\"method\":\"progress\"}\n\ndata: {\"id\":2,\"result\":\"other\"}\n\nevent: message\r\ndata: {\"id\":1,\r\ndata:\"result\":\"ok\"}\r\n\r\n", false},
		{"text/event-stream", "data: {\"id\":2,\"result\":\"wrong\"}\n\n", true},
		{"text/event-stream", "data: {\"id\":1,\"result\":\"truncated\"}", true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", tc.contentType)
			if _, err := io.WriteString(w, tc.body); err != nil {
				t.Error(err)
			}
		}))
		req, err := http.NewRequest(http.MethodPost, server.URL, nil)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		var got struct {
			ID     int
			Result string
		}
		err = fetchResearch(req, &got)
		server.Close()
		if (err != nil) != tc.wantErr || (!tc.wantErr && (got.ID != 1 || got.Result != "ok")) {
			t.Errorf("%s: %+v %v", tc.body, got, err)
		}
	}
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAvailabilityTextWriteError(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.SetOut(failedWriter{})
	if err := writeAvailability(cmd, []availability{{Domain: "example.test"}}); err != io.ErrClosedPipe {
		t.Fatalf("expected write error, got %v", err)
	}
}
