package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

type marketFixture struct {
	polls []string
	fail  bool
}

func (f *marketFixture) fetchMarket(_ context.Context, specs []marketSpec) ([]marketQuote, error) {
	var markets []string
	var quotes []marketQuote
	for _, spec := range specs {
		markets = append(markets, spec.Market)
		if !f.fail {
			quotes = append(quotes, marketQuote{ID: spec.ID, Market: spec.Market, Price: 42})
		}
	}
	f.polls = append(f.polls, strings.Join(markets, ","))
	return quotes, nil
}

func TestMarketScheduleAndFreshness(t *testing.T) {
	provider := &marketFixture{}
	service := dashboardService{market: provider, specs: []marketSpec{{ID: "A", Market: "cn"}, {ID: "B", Market: "us"}, {ID: "C", Market: "crypto"}}}
	now := time.Date(2026, 12, 21, 9, 29, 0, 0, shanghai)
	q := service.getMarket(t.Context(), now)
	if len(q) != 3 || q[0].MarketState != "closed" || q[2].MarketState != "open" {
		t.Fatal(q)
	}
	q = service.getMarket(t.Context(), now.Add(time.Minute))
	if q[0].MarketState != "open" || q[1].Stale || !q[1].UpdatedAt.Equal(now) {
		t.Fatal(q)
	}
	provider.fail = true
	q = service.getMarket(t.Context(), now.Add(2*time.Minute))
	if !q[0].Stale || q[1].Stale || !q[2].Stale || !q[0].UpdatedAt.Equal(now.Add(time.Minute)) {
		t.Fatal(q)
	}
	provider.fail = false
	q = service.getMarket(t.Context(), now.Add(20*time.Minute))
	if q[0].Stale || !q[1].UpdatedAt.Equal(now.Add(20*time.Minute)) {
		t.Fatal(q)
	}
	if got := strings.Join(provider.polls, "/"); got != "cn,us,crypto/cn,crypto/cn,crypto/cn,us,crypto" {
		t.Fatal(got)
	}
	if marketState("cn", now.Add(3*time.Hour)) != "closed" || marketState("cn", now.AddDate(0, 0, 5).Add(time.Hour)) != "closed" {
		t.Fatal("expected lunch and weekend closures")
	}
	for _, month := range []time.Month{time.July, time.December} {
		if marketState("us", time.Date(2026, month, 1, 9, 30, 0, 0, newYork)) != "open" {
			t.Fatal(month)
		}
	}
}

func TestMissingProviderFieldsAreNotZero(t *testing.T) {
	if _, ok := parseFlexFloat([]byte("null")); ok {
		t.Fatal("null percent decoded as flat")
	}
	if v, ok := parseFlexFloat([]byte("0")); !ok || v != 0 {
		t.Fatal("zero rejected")
	}
	const daily = `"daily":{"weather_code":[0],"temperature_2m_max":[5],"temperature_2m_min":[0]}`
	const current = `"current":{"temperature_2m":0,"apparent_temperature":0,"relative_humidity_2m":50,"weather_code":0}`
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{"{" + daily + "}", false},
		{"{" + daily + "," + strings.Replace(current, ":0", ":null", 1) + "}", false},
		{"{" + strings.Replace(daily, "[0]", "[null]", 1) + "," + current + "}", false},
		{"{" + daily + "," + current + "}", true},
	} {
		client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) { return response(200, tc.body) })}
		p := httpWeatherProvider{client: client, baseURL: "https://weather.invalid"}
		w, err := p.fetchWeather(t.Context(), weatherConfig{Name: "测试区"})
		if (err == nil) != tc.valid || (w != nil) != tc.valid {
			t.Errorf("%s: %v, %v", tc.body, w, err)
		}
	}
	p := httpMarketProvider{client: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		return response(200, `{"RAW":{"BTC":{"USD":{"PRICE":42,"CHANGEPCT24HOUR":null}}}}`)
	})}, cryptoURL: "https://crypto.invalid"}
	out, err := p.fetchMarket(t.Context(), defaultMarketSpecs()[4:])
	if err != nil || len(out) != 0 {
		t.Fatalf("missing percent: %v %v", out, err)
	}
}
