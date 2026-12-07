package holidayops

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestCalendarCache(t *testing.T) {
	var upstreamCalls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		upstreamCalls.Add(1)
		query := req.URL.Query()
		switch req.URL.Path {
		case "/api/v1/holidays/":
			if query.Get("calendar") == "fixture-calendar" && req.Header.Get("Authorization") == "Bearer fixture" {
				fmt.Fprint(w, `{"holidays":[{"date":"2026-12-24","kind":"half_day"},{"date":"2026-12-25","kind":"closure"}]}`)
				return
			}
			if query.Get("country") != "PK" || query.Get("subdiv") != "PB" || query.Get("categories") != "public,school" ||
				req.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("invalid country request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		case "/market/":
			if query.Get("market") != "XNYS" || req.Header.Get("Authorization") != "" {
				t.Error("invalid market request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		default:
			http.NotFound(w, req)
			return
		}
		fmt.Fprint(w, `{"holidays":[{"date":"2026-12-25"},{"date":"2026-12-25"}]}`)
	})
	client, err := New("https://fixture.invalid", "https://fixture.invalid/market/", "fixture", map[string]string{"XNAS": "fixture-calendar"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = fakeTransport(func(request *http.Request) (*http.Response, error) {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response.Result(), nil
	})
	client.http.Timeout = 0
	now := time.Now()
	client.now = func() time.Time { return now }
	country := v1.Calendar{Country: "PK", Subdivision: "PB", Categories: []string{"school", "public", "school"}}
	market := v1.Calendar{Market: "XNYS"}
	mapped := v1.Calendar{Market: "XNAS"}
	for _, cal := range []v1.Calendar{country, country, market, market, mapped, mapped} {
		dates, err := client.Dates(context.Background(), cal, 2026)
		if err != nil || !reflect.DeepEqual(dates, []string{"2026-12-25"}) {
			t.Fatalf("dates = %v, err = %v", dates, err)
		}
		dates[0] = "changed by a caller"
	}
	if got := upstreamCalls.Load(); got != 3 {
		t.Fatalf("upstream calls = %d", got)
	}
	now = now.Add(time.Hour)
	if _, err := client.Dates(context.Background(), country, 2026); err != nil {
		t.Fatal(err)
	}
	if got := upstreamCalls.Load(); got != 4 {
		t.Fatalf("upstream calls after expiry = %d", got)
	}
}
