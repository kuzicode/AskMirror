package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDashboardConfigValidation(t *testing.T) {
	bad := []map[string]string{
		{"MIRROR_DASHBOARD": "unknown"},
		{"MIRROR_MARKET_ITEMS": "not-json"},
		{"MIRROR_MARKET_ITEMS": "[]"},
		{"MIRROR_MARKET_ITEMS": `[{"id":"A","label":"A","market":"fx","symbol":"X"}]`},
		{"MIRROR_MARKET_ITEMS": `[{"id":"","label":"A","market":"cn","symbol":"1.000001"}]`},
		{"MIRROR_MARKET_ITEMS": `[{"id":"A","label":"A","market":"cn","symbol":"1.000001"},{"id":"A","label":"B","market":"cn","symbol":"1.000300"}]`},
		{"MIRROR_WEATHER_NAME": "测试区"},
		{"MIRROR_WEATHER_NAME": "测试区", "MIRROR_WEATHER_LAT": "99", "MIRROR_WEATHER_LON": "120"},
		{"MIRROR_WEATHER_NAME": "测试区", "MIRROR_WEATHER_LAT": "31.2", "MIRROR_WEATHER_LON": "190"},
		{"MIRROR_DASHBOARD": "live", "MIRROR_MARKET_INDEX_URL": "http://example.com/q"},
		{"MIRROR_DASHBOARD": "live", "MIRROR_MARKET_CRYPTO_URL": "http://example.com/c"},
		{"MIRROR_DASHBOARD": "live", "MIRROR_WEATHER_URL": "http://example.com/w"},
	}
	for _, values := range bad {
		if _, err := configureDashboard(func(k string) string { return values[k] }, false); err == nil {
			t.Fatalf("accepted invalid dashboard config: %v", values)
		}
	}
	off, err := configureDashboard(func(k string) string { return map[string]string{"MIRROR_DASHBOARD": "off"}[k] }, false)
	if err != nil {
		t.Fatal(err)
	}
	snap := off.snapshot(t.Context())
	if len(snap.Market) != 0 || snap.Weather != nil || snap.Demo {
		t.Fatalf("expected empty off snapshot: %+v", snap)
	}
}

func TestDashboardDemoOfflineAndNonBlocking(t *testing.T) {
	dash, err := configureDashboard(func(string) string { return "" }, true)
	if err != nil {
		t.Fatal(err)
	}
	m := &mirror{dashboard: dash, busy: make(chan struct{}, 1), timeout: time.Second}
	// Hold the single-turn lock to verify dashboard stays responsive during an active ask.
	m.busy <- struct{}{}
	out := check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/dashboard", nil), 200)
	var snap dashboardSnapshot
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatal(err)
	}
	if !snap.Demo || len(snap.Market) != 6 || snap.Market[0].ID != "SSEC" || snap.Market[1].ID != "CSI300" || snap.Weather == nil || len(snap.Weather.Daily) != 3 {
		t.Fatalf("unexpected demo dashboard snapshot: %+v", snap)
	}
	spoof := httptest.NewRequest("GET", "http://example.com/api/dashboard", nil)
	spoof.Host = "example.com"
	check(t, m, spoof, 403)
}

func TestDashboardLiveFetchCacheAndStaleFallback(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	var indexCalls, cryptoCalls, weatherCalls int
	failAll := false

	dash, err := configureDashboard(func(k string) string {
		return map[string]string{
			"MIRROR_DASHBOARD":    "live",
			"MIRROR_WEATHER_NAME": "示范区",
			"MIRROR_WEATHER_LAT":  "31.23",
			"MIRROR_WEATHER_LON":  "121.47",
		}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dash.now = func() time.Time { return now }
	tr := transport(func(r *http.Request) (*http.Response, error) {
		if failAll {
			return response(503, "private-detail")
		}
		switch {
		case strings.HasPrefix(r.URL.String(), defaultMarketIndexURL):
			indexCalls++
			return response(200, `{"data":{"diff":[{"f2":3412.58,"f3":0.82,"f12":"000001","f13":1},{"f2":6051.2,"f3":-0.45,"f12":"SPX","f13":100},{"f2":"-","f3":"-","f12":"NDX","f13":100}]}}`)
		case strings.HasPrefix(r.URL.String(), defaultMarketCryptoURL):
			cryptoCalls++
			return response(200, `{"RAW":{"BTC":{"USD":{"PRICE":98420,"CHANGEPCT24HOUR":2.34}},"ETH":{"USD":{"PRICE":3410,"CHANGEPCT24HOUR":0}}}}`)
		case strings.HasPrefix(r.URL.String(), defaultWeatherURL):
			weatherCalls++
			return response(200, `{"current":{"temperature_2m":18.4,"apparent_temperature":17.2,"relative_humidity_2m":68,"weather_code":61},"daily":{"weather_code":[61,0,3],"temperature_2m_max":[20.6,22.1,19.4],"temperature_2m_min":[13.2,12.8,11.1]}}`)
		default:
			t.Fatalf("unexpected dashboard upstream URL: %s", r.URL.String())
			return nil, nil
		}
	})
	dash.market.(*httpMarketProvider).client.Transport = tr
	dash.weather.(*httpWeatherProvider).client.Transport = tr

	m := &mirror{dashboard: dash, busy: make(chan struct{}, 1), timeout: time.Second}
	out := check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/dashboard", nil), 200)
	var snap dashboardSnapshot
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Demo || len(snap.Market) != 4 {
		t.Fatalf("expected 4 valid live quotes (NDX placeholder skipped), got %+v", snap.Market)
	}
	if snap.Market[0].Direction != "up" || snap.Market[1].Direction != "down" || snap.Market[3].Direction != "flat" {
		t.Fatalf("unexpected quote directions: %+v", snap.Market)
	}
	if snap.Weather == nil || snap.Weather.Name != "示范区" || snap.Weather.Condition != "rain" || len(snap.Weather.Daily) != 3 {
		t.Fatalf("unexpected weather: %+v", snap.Weather)
	}

	// Second request within cache TTL must reuse cache.
	now = now.Add(30 * time.Second)
	check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/dashboard", nil), 200)
	if indexCalls != 1 || cryptoCalls != 1 || weatherCalls != 1 {
		t.Fatalf("cache miss within TTL: index=%d crypto=%d weather=%d", indexCalls, cryptoCalls, weatherCalls)
	}

	// After TTL expires and upstream fails, stale cache must be returned gracefully.
	now = now.Add(25 * time.Minute)
	failAll = true
	out = check(t, m, httptest.NewRequest("GET", "http://"+address+"/api/dashboard", nil), 200)
	var staleSnap dashboardSnapshot
	if err := json.Unmarshal([]byte(out), &staleSnap); err != nil {
		t.Fatal(err)
	}
	if len(staleSnap.Market) != 4 || !staleSnap.Market[0].Stale || staleSnap.Weather == nil || !staleSnap.Weather.Stale {
		t.Fatalf("expected stale fallback snapshot, got %+v", staleSnap)
	}
	if strings.Contains(logs.String(), "private-detail") || !strings.Contains(logs.String(), "http_503") {
		t.Fatalf("unexpected dashboard log: %s", logs.String())
	}
}

func TestDashboardWeatherOptionalInLiveMode(t *testing.T) {
	dash, err := configureDashboard(func(k string) string {
		return map[string]string{"MIRROR_DASHBOARD": "live"}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dash.market.(*httpMarketProvider).client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.String(), defaultMarketIndexURL) {
			return response(200, `{"data":{"diff":[{"f2":3400,"f3":0.5,"f12":"000001","f13":1}]}}`)
		}
		return response(500, "")
	})
	snap := dash.snapshot(t.Context())
	if snap.Weather != nil || len(snap.Market) != 1 {
		t.Fatalf("expected nil weather and partial market success, got %+v", snap)
	}
}

func TestDashboardConcurrentIsolationWhenCryptoHangs(t *testing.T) {
	dash, err := configureDashboard(func(k string) string {
		return map[string]string{
			"MIRROR_DASHBOARD":    "live",
			"MIRROR_WEATHER_NAME": "示范区",
			"MIRROR_WEATHER_LAT":  "31.23",
			"MIRROR_WEATHER_LON":  "121.47",
		}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dash.timeout = 40 * time.Millisecond
	mp := dash.market.(*httpMarketProvider)
	mp.timeout = 30 * time.Millisecond
	tr := transport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasPrefix(r.URL.String(), defaultMarketCryptoURL):
			<-r.Context().Done()
			return nil, r.Context().Err()
		case strings.HasPrefix(r.URL.String(), defaultMarketIndexURL):
			return response(200, `{"data":{"diff":[{"f2":3412.58,"f3":0.82,"f12":"000001","f13":1}]}}`)
		case strings.HasPrefix(r.URL.String(), defaultWeatherURL):
			return response(200, `{"current":{"temperature_2m":20,"apparent_temperature":19,"relative_humidity_2m":55,"weather_code":0},"daily":{"weather_code":[0],"temperature_2m_max":[24],"temperature_2m_min":[16]}}`)
		default:
			t.Fatalf("unexpected URL: %s", r.URL.String())
			return nil, nil
		}
	})
	mp.client.Transport = tr
	dash.weather.(*httpWeatherProvider).client.Transport = tr

	snap := dash.snapshot(t.Context())
	if len(snap.Market) != 1 || snap.Market[0].ID != "SSEC" {
		t.Fatalf("expected index quote despite hanging crypto, got %+v", snap.Market)
	}
	if snap.Weather == nil || snap.Weather.Name != "示范区" {
		t.Fatalf("expected weather despite hanging crypto, got %+v", snap.Weather)
	}
}

func TestDashboardCryptoDisabledOff(t *testing.T) {
	dash, err := configureDashboard(func(k string) string {
		return map[string]string{
			"MIRROR_DASHBOARD":         "live",
			"MIRROR_MARKET_CRYPTO_URL": "off",
		}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	mp := dash.market.(*httpMarketProvider)
	mp.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.String(), defaultMarketCryptoURL) {
			t.Fatal("crypto endpoint must not be called when set to off")
		}
		return response(200, `{"data":{"diff":[{"f2":3400,"f3":0.25,"f12":"000001","f13":1}]}}`)
	})
	snap := dash.snapshot(t.Context())
	if len(snap.Market) != 1 || snap.Market[0].ID != "SSEC" {
		t.Fatalf("expected only index quote when crypto=off, got %+v", snap.Market)
	}
}

func TestDashboardPartialFailurePreservesStaleAndRejectsEmptyWeather(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	cryptoFail := false
	weatherEmpty := false
	dash, err := configureDashboard(func(k string) string {
		return map[string]string{
			"MIRROR_DASHBOARD":    "live",
			"MIRROR_WEATHER_NAME": "示范区",
			"MIRROR_WEATHER_LAT":  "31.23",
			"MIRROR_WEATHER_LON":  "121.47",
		}[k]
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	dash.now = func() time.Time { return now }
	tr := transport(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasPrefix(r.URL.String(), defaultMarketIndexURL):
			return response(200, `{"data":{"diff":[{"f2":3412.58,"f3":0.82,"f12":"000001","f13":1}]}}`)
		case strings.HasPrefix(r.URL.String(), defaultMarketCryptoURL):
			if cryptoFail {
				return response(503, "")
			}
			return response(200, `{"RAW":{"BTC":{"USD":{"PRICE":98420,"CHANGEPCT24HOUR":2.34}}}}`)
		case strings.HasPrefix(r.URL.String(), defaultWeatherURL):
			if weatherEmpty {
				return response(200, `{}`)
			}
			return response(200, `{"current":{"temperature_2m":20,"apparent_temperature":19,"relative_humidity_2m":55,"weather_code":2},"daily":{"weather_code":[2],"temperature_2m_max":[24],"temperature_2m_min":[16]}}`)
		default:
			return response(404, "")
		}
	})
	dash.market.(*httpMarketProvider).client.Transport = tr
	dash.weather.(*httpWeatherProvider).client.Transport = tr

	first := dash.snapshot(t.Context())
	if len(first.Market) != 2 || first.Weather == nil || first.Weather.Temp != 20 {
		t.Fatalf("unexpected initial snapshot: %+v", first)
	}

	now = now.Add(25 * time.Minute)
	cryptoFail = true
	weatherEmpty = true
	second := dash.snapshot(t.Context())
	if len(second.Market) != 2 || second.Market[0].Stale || !second.Market[1].Stale || second.Market[1].ID != "BTC" {
		t.Fatalf("expected fresh SSEC and stale preserved BTC, got %+v", second.Market)
	}
	if second.Weather == nil || !second.Weather.Stale || second.Weather.Temp != 20 {
		t.Fatalf("expected stale cached weather instead of 0° empty payload, got %+v", second.Weather)
	}
}
