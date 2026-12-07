package holidayops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/schedule"
	"golang.org/x/sync/singleflight"
)

type Client struct {
	base            *url.URL
	market          *url.URL
	marketCalendars map[string]string
	token           string
	http            *http.Client
	refresh         time.Duration
	now             func() time.Time
	mu              sync.Mutex
	cache           map[string]cachedDates
	requests        singleflight.Group
}

type cachedDates struct {
	dates   []string
	expires time.Time
}

func New(base, market, token string, marketCalendars map[string]string, refresh time.Duration) (*Client, error) {
	client := &Client{
		token: token, now: time.Now, refresh: refresh, marketCalendars: marketCalendars,
		cache: make(map[string]cachedDates),
		http: &http.Client{
			Timeout:       2 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	var err error
	if base != "" {
		client.base, err = endpoint(base)
		if err != nil {
			return nil, err
		}
		client.base = client.base.JoinPath("api/v1/holidays/")
	}
	if market != "" {
		client.market, err = endpoint(market)
		if err != nil {
			return nil, err
		}
	}
	return client, nil
}

func endpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("calendar endpoint requires an HTTP(S) URL without credentials, query or fragment")
	}
	return u, nil
}

func (c *Client) Dates(ctx context.Context, calendar v1.Calendar, year int) ([]string, error) {
	address := c.base
	authenticate := true
	values := url.Values{"year": {strconv.Itoa(year)}}
	if calendar.Market != "" {
		if id := c.marketCalendars[calendar.Market]; id != "" && address != nil {
			values.Set("calendar", id)
		} else {
			address = c.market
			authenticate = false
			if address == nil {
				return nil, fmt.Errorf("market %s requires a HolidayOps company calendar mapping or a market endpoint", calendar.Market)
			}
			values.Set("market", calendar.Market)
		}
	} else {
		if address == nil {
			return nil, fmt.Errorf("country calendar %s requires a configured HolidayOps endpoint", calendar.Country)
		}
		values.Set("country", calendar.Country)
		if calendar.Subdivision != "" {
			values.Set("subdiv", calendar.Subdivision)
		}
	}
	if len(calendar.Categories) > 0 && values.Get("calendar") == "" {
		categories := slices.Clone(calendar.Categories)
		slices.Sort(categories)
		values.Set("categories", strings.Join(slices.Compact(categories), ","))
	}
	requestURL := *address
	requestURL.RawQuery = values.Encode()
	key := requestURL.String()
	if dates, fresh := c.cached(key); fresh {
		return dates, nil
	}
	result := c.requests.DoChan(key, func() (any, error) {
		if dates, fresh := c.cached(key); fresh {
			return dates, nil
		}
		dates, err := c.fetch(context.WithoutCancel(ctx), key, year, authenticate)
		if err == nil {
			c.mu.Lock()
			if len(c.cache) >= 1024 {
				for id := range c.cache {
					delete(c.cache, id)
					break
				}
			}
			c.cache[key] = cachedDates{dates, c.now().Add(c.refresh)}
			c.mu.Unlock()
		}
		return dates, err
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case outcome := <-result:
		if outcome.Err != nil {
			return nil, outcome.Err
		}
		return slices.Clone(outcome.Val.([]string)), nil
	}
}

func (c *Client) cached(key string) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.cache[key]
	if !ok || !c.now().Before(value.expires) {
		return nil, false
	}
	return slices.Clone(value.dates), true
}

func (c *Client) fetch(ctx context.Context, address string, year int, authenticate bool) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if authenticate && c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("calendar API request failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("calendar API returned HTTP %d", res.StatusCode)
	}
	var body struct {
		Holidays *[]struct {
			Date string `json:"date"`
			Kind string `json:"kind"`
		} `json:"holidays"`
	}
	decoder := json.NewDecoder(io.LimitReader(res.Body, 1<<20))
	if err := decoder.Decode(&body); err != nil || body.Holidays == nil {
		return nil, fmt.Errorf("calendar API returned an invalid holiday list")
	}
	dates := make([]string, 0, len(*body.Holidays))
	for _, holiday := range *body.Holidays {
		if holiday.Kind == "half_day" {
			continue
		}
		date, err := time.Parse(time.DateOnly, holiday.Date)
		if err != nil || date.Year() != year || schedule.ValidateDate(holiday.Date) != nil {
			return nil, fmt.Errorf("calendar API returned an invalid date for %d", year)
		}
		dates = append(dates, holiday.Date)
	}
	slices.Sort(dates)
	return slices.Compact(dates), nil
}
