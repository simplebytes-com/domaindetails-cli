package whois

import (
	"io"
	"net/http"
	"net/http/httptest"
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
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
		client := NewClient(false)
		client.baseURL = server.URL
		got, err := client.Lookup("example.test")
		server.Close()
		if (err != nil) != tc.unknown || (err == nil && got.Available != tc.available) {
			t.Fatalf("%s: %v %v", tc.body, got, err)
		}
	}
}
