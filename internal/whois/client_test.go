package whois

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestAvailability(t *testing.T) {
	for _, tc := range []struct {
		body               string
		available, unknown bool
	}{
		{`{"parsedData":{"isAvailable":true}}`, true, false},
		{`{"parsedData":{"isAvailable":false}}`, false, false},
		{`{"parsedData":{}}`, false, true},
		{`{"parsedData":{"domainName":"example.test"}}`, false, true},
		{`{"parsedData":{"domainName":"example.test","registrar":" "}}`, false, true},
		{`{"parsedData":{"registrar":"Example Registrar"}}`, false, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.WriteString(w, tc.body); err != nil {
				t.Error(err)
			}
		}))
		client := NewClient(false)
		client.baseURL = server.URL
		got, err := client.Lookup("example.test")
		server.Close()
		if (err != nil) != tc.unknown || (err == nil && got.Available != tc.available) {
			t.Fatalf("%s: %v %v", tc.body, got, err)
		}
	}
}

func TestDomainContract(t *testing.T) {
	var contract struct {
		Examples []struct {
			Domain     string
			Available  *bool
			ParsedData json.RawMessage
		}
	}
	data, err := os.ReadFile("../../contracts/domain-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &contract); err != nil || len(contract.Examples) == 0 {
		t.Fatal("missing examples", err)
	}
	for _, example := range contract.Examples {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewEncoder(w).Encode(map[string]any{"parsedData": example.ParsedData}); err != nil {
				t.Error(err)
			}
		}))
		client := NewClient(false)
		client.baseURL = server.URL
		got, err := client.Lookup(example.Domain)
		server.Close()
		if example.Available == nil {
			if err == nil {
				t.Errorf("%s should be unknown", example.Domain)
			}
		} else if err != nil || got.Available != *example.Available {
			t.Errorf("%s: %v %v", example.Domain, got, err)
		}
	}
}

// A missing route, a redirect or an oversized body says nothing about the
// domain, so none of them may be reported as an available name.
func TestTransportFailuresStayUnknown(t *testing.T) {
	var target *httptest.Server
	target = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("domain") {
		case "missing-route.test":
			http.NotFound(w, r)
		case "redirect.test":
			http.Redirect(w, r, target.URL+"/api/whois?domain=available.test", http.StatusFound)
		case "available.test":
			_, _ = io.WriteString(w, `{"parsedData":{"isAvailable":true}}`)
		case "huge.test":
			_, _ = io.WriteString(w, `{"parsedData":{"isAvailable":true},"rawData":"`+strings.Repeat("a", MaxResponseBytes)+`"}`)
		case "error.test":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":"upstream timeout"}`)
		}
	}))
	defer target.Close()
	client := NewClient(false)
	client.baseURL = target.URL
	for _, domain := range []string{"missing-route.test", "redirect.test", "huge.test", "error.test"} {
		if got, err := client.Lookup(domain); err == nil {
			t.Errorf("%s: expected an error, got %+v", domain, got)
		}
	}
	if got, err := client.Lookup("available.test"); err != nil || !got.Available {
		t.Errorf("control lookup failed: %+v %v", got, err)
	}
}
