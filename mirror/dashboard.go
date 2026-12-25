package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultMarketIndexURL   = "https://push2.eastmoney.com/api/qt/ulist.np/get"
	defaultMarketCryptoURL  = "https://min-api.cryptocompare.com/data/pricemultifull"
	defaultWeatherURL       = "https://api.open-meteo.com/v1/forecast"
	maxMarketItems          = 8
	marketCacheTTL          = 60 * time.Second
	weatherCacheTTL         = 20 * time.Minute
	dashboardHTTPTimeout    = 5 * time.Second
	dashboardHandlerTimeout = 6 * time.Second
	dashboardRespLimit      = 256 << 10
)

type marketSpec struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Market string `json:"market"`
	Symbol string `json:"symbol"`
	Unit   string `json:"unit,omitempty"`
}

type marketQuote struct {
	UpdatedAt   time.Time `json:"updatedAt,omitzero"`
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Market      string    `json:"market"`
	Unit        string    `json:"unit,omitempty"`
	Price       float64   `json:"price"`
	ChangePct   float64   `json:"changePct"`
	Direction   string    `json:"direction"`
	MarketState string    `json:"marketState,omitempty"`
	Stale       bool      `json:"stale,omitempty"`
}

type weatherDay struct {
	Label string  `json:"label"`
	Code  int     `json:"code"`
	Icon  string  `json:"icon"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

type weatherInfo struct {
	UpdatedAt   time.Time    `json:"updatedAt,omitzero"`
	Name        string       `json:"name"`
	Temp        float64      `json:"temp"`
	Apparent    float64      `json:"apparent"`
	Humidity    int          `json:"humidity"`
	Code        int          `json:"code"`
	Icon        string       `json:"icon"`
	Description string       `json:"description"`
	Condition   string       `json:"condition"`
	Daily       []weatherDay `json:"daily"`
	Stale       bool         `json:"stale,omitempty"`
}

type weatherConfig struct {
	Name string
	Lat  float64
	Lon  float64
}

type dashboardSnapshot struct {
	Demo      bool          `json:"demo"`
	UpdatedAt string        `json:"updatedAt"`
	Market    []marketQuote `json:"market"`
	Weather   *weatherInfo  `json:"weather"`
}

type marketProvider interface {
	fetchMarket(ctx context.Context, specs []marketSpec) ([]marketQuote, error)
}

type weatherProvider interface {
	fetchWeather(ctx context.Context, cfg weatherConfig) (*weatherInfo, error)
}

type dashboardService struct {
	demo       bool
	disabled   bool
	specs      []marketSpec
	weatherCfg *weatherConfig
	market     marketProvider
	weather    weatherProvider
	geocode    placeGeocoder
	timeout    time.Duration
	now        func() time.Time

	marketMu    sync.Mutex
	weatherMu   sync.Mutex
	remoteMu    sync.Mutex
	marketData  map[string]marketQuote
	marketAt    map[string]time.Time
	weatherData *weatherInfo
	weatherAt   time.Time
	remoteCache map[string]remoteWeatherEntry
}

func defaultMarketSpecs() []marketSpec {
	return []marketSpec{
		{ID: "SSEC", Label: "上证指数", Market: "cn", Symbol: "1.000001"},
		{ID: "CSI300", Label: "沪深300", Market: "cn", Symbol: "1.000300"},
		{ID: "SPX", Label: "标普500", Market: "us", Symbol: "100.SPX"},
		{ID: "NDX", Label: "纳指100", Market: "us", Symbol: "100.NDX"},
		{ID: "BTC", Label: "BTC", Market: "crypto", Symbol: "BTC", Unit: "$"},
		{ID: "ETH", Label: "ETH", Market: "crypto", Symbol: "ETH", Unit: "$"},
	}
}

func parseMarketSpecs(raw string) ([]marketSpec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultMarketSpecs(), nil
	}
	var specs []marketSpec
	if err := json.Unmarshal([]byte(raw), &specs); err != nil {
		return nil, fmt.Errorf("invalid MIRROR_MARKET_ITEMS: %w", err)
	}
	if len(specs) == 0 || len(specs) > maxMarketItems {
		return nil, fmt.Errorf("MIRROR_MARKET_ITEMS must have 1 to %d items", maxMarketItems)
	}
	seenIDs := make(map[string]bool, len(specs))
	for i := range specs {
		specs[i].ID = strings.TrimSpace(specs[i].ID)
		specs[i].Label = strings.TrimSpace(specs[i].Label)
		specs[i].Market = strings.ToLower(strings.TrimSpace(specs[i].Market))
		specs[i].Symbol = strings.TrimSpace(specs[i].Symbol)
		if specs[i].ID == "" || specs[i].Label == "" || specs[i].Symbol == "" {
			return nil, errors.New("MIRROR_MARKET_ITEMS entry missing id, label, or symbol")
		}
		if seenIDs[specs[i].ID] {
			return nil, errors.New("MIRROR_MARKET_ITEMS contains duplicate id")
		}
		seenIDs[specs[i].ID] = true
		if specs[i].Market != "cn" && specs[i].Market != "us" && specs[i].Market != "crypto" {
			return nil, errors.New("MIRROR_MARKET_ITEMS market must be cn, us, or crypto")
		}
	}
	return specs, nil
}

func parseWeatherConfig(env func(string) string) (*weatherConfig, error) {
	name := strings.TrimSpace(env("MIRROR_WEATHER_NAME"))
	latRaw := strings.TrimSpace(env("MIRROR_WEATHER_LAT"))
	lonRaw := strings.TrimSpace(env("MIRROR_WEATHER_LON"))
	if name == "" && latRaw == "" && lonRaw == "" {
		return nil, nil
	}
	if name == "" || latRaw == "" || lonRaw == "" {
		return nil, errors.New("weather config requires MIRROR_WEATHER_NAME, MIRROR_WEATHER_LAT, and MIRROR_WEATHER_LON")
	}
	lat, err := strconv.ParseFloat(latRaw, 64)
	if err != nil || math.IsNaN(lat) || lat < -90 || lat > 90 {
		return nil, errors.New("invalid MIRROR_WEATHER_LAT")
	}
	lon, err := strconv.ParseFloat(lonRaw, 64)
	if err != nil || math.IsNaN(lon) || lon < -180 || lon > 180 {
		return nil, errors.New("invalid MIRROR_WEATHER_LON")
	}
	return &weatherConfig{Name: name, Lat: lat, Lon: lon}, nil
}

func configureDashboard(env func(string) string, demoMode bool) (*dashboardService, error) {
	mode := strings.ToLower(strings.TrimSpace(env("MIRROR_DASHBOARD")))
	if mode == "off" {
		return &dashboardService{disabled: true, now: time.Now}, nil
	}
	if mode != "" && mode != "demo" && mode != "live" {
		return nil, errors.New("MIRROR_DASHBOARD must be demo, live, or off")
	}
	specs, err := parseMarketSpecs(env("MIRROR_MARKET_ITEMS"))
	if err != nil {
		return nil, err
	}
	wcfg, err := parseWeatherConfig(env)
	if err != nil {
		return nil, err
	}
	useDemo := mode == "demo" || (mode == "" && demoMode)
	if useDemo {
		return &dashboardService{demo: true, specs: specs, weatherCfg: wcfg, now: time.Now}, nil
	}
	indexURL, _, err := parseUpstreamURL(envOr(env, "MIRROR_MARKET_INDEX_URL", defaultMarketIndexURL))
	if err != nil {
		return nil, fmt.Errorf("invalid MIRROR_MARKET_INDEX_URL: %w", err)
	}
	rawCrypto := strings.TrimSpace(env("MIRROR_MARKET_CRYPTO_URL"))
	var cryptoURL string
	if !strings.EqualFold(rawCrypto, "off") {
		cryptoURL, _, err = parseUpstreamURL(envOr(env, "MIRROR_MARKET_CRYPTO_URL", defaultMarketCryptoURL))
		if err != nil {
			return nil, fmt.Errorf("invalid MIRROR_MARKET_CRYPTO_URL: %w", err)
		}
	}
	weatherURL, _, err := parseUpstreamURL(envOr(env, "MIRROR_WEATHER_URL", defaultWeatherURL))
	if err != nil {
		return nil, fmt.Errorf("invalid MIRROR_WEATHER_URL: %w", err)
	}
	rawGeocode := strings.TrimSpace(env("MIRROR_GEOCODE_URL"))
	var geocodeURL string
	if !strings.EqualFold(rawGeocode, "off") {
		geocodeURL, _, err = parseUpstreamURL(envOr(env, "MIRROR_GEOCODE_URL", defaultGeocodeURL))
		if err != nil {
			return nil, fmt.Errorf("invalid MIRROR_GEOCODE_URL: %w", err)
		}
	}
	client := &http.Client{
		Timeout:       dashboardHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	var geo placeGeocoder
	if geocodeURL != "" {
		geo = &httpPlaceGeocoder{client: client, baseURL: geocodeURL}
	}
	return &dashboardService{
		specs:      specs,
		weatherCfg: wcfg,
		market:     &httpMarketProvider{client: client, indexURL: indexURL, cryptoURL: cryptoURL, timeout: dashboardHTTPTimeout},
		weather:    &httpWeatherProvider{client: client, baseURL: weatherURL},
		geocode:    geo,
		timeout:    dashboardHTTPTimeout,
		now:        time.Now,
	}, nil
}

func (d *dashboardService) snapshot(ctx context.Context) dashboardSnapshot {
	if d == nil || d.disabled {
		now := time.Now()
		return dashboardSnapshot{UpdatedAt: now.Format(time.RFC3339), Market: []marketQuote{}}
	}
	now := d.now()
	if d.demo {
		return d.demoSnapshot(now)
	}
	limit := d.timeout
	if limit <= 0 {
		limit = dashboardHTTPTimeout
	}
	var (
		quotes  []marketQuote
		weather *weatherInfo
		wg      sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		sub, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		quotes = d.getMarket(sub, now)
	}()
	go func() {
		defer wg.Done()
		sub, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		weather = d.getWeather(sub, now)
	}()
	wg.Wait()
	return dashboardSnapshot{
		UpdatedAt: now.Format(time.RFC3339),
		Market:    quotes,
		Weather:   weather,
	}
}

func (d *dashboardService) demoSnapshot(now time.Time) dashboardSnapshot {
	sample := map[string][2]float64{
		"SSEC":   {3412.58, 0.82},
		"CSI300": {3948.62, 0.64},
		"SPX":    {6051.20, 0.45},
		"NDX":    {21780.15, 1.12},
		"BTC":    {98420, 2.34},
		"ETH":    {3410, -0.61},
	}
	quotes := make([]marketQuote, 0, len(d.specs))
	for _, s := range d.specs {
		pair := sample[s.ID]
		if pair[0] == 0 {
			pair = [2]float64{100.0, 0.0}
		}
		quotes = append(quotes, marketQuote{
			ID: s.ID, Label: s.Label, Market: s.Market, Unit: s.Unit,
			Price: pair[0], ChangePct: pair[1], Direction: quoteDirection(pair[1]),
		})
	}
	name := "演示区域"
	if d.weatherCfg != nil {
		name = d.weatherCfg.Name
	}
	return dashboardSnapshot{
		Demo:      true,
		UpdatedAt: now.Format(time.RFC3339),
		Market:    quotes,
		Weather: &weatherInfo{
			Name: name, Temp: 22, Apparent: 21, Humidity: 54,
			Code: 2, Icon: "partly", Description: "多云", Condition: "cloudy",
			Daily: []weatherDay{
				{Label: "今", Code: 2, Icon: "partly", Min: 17, Max: 24},
				{Label: "明", Code: 0, Icon: "sun", Min: 16, Max: 25},
				{Label: "后", Code: 61, Icon: "rain", Min: 15, Max: 21},
			},
		},
	}
}

func (d *dashboardService) getWeather(ctx context.Context, now time.Time) *weatherInfo {
	if d.weather == nil || d.weatherCfg == nil {
		return nil
	}
	d.weatherMu.Lock()
	defer d.weatherMu.Unlock()
	if d.weatherData != nil && !now.Before(d.weatherAt) && now.Sub(d.weatherAt) < weatherCacheTTL &&
		now.In(shanghai).YearDay() == d.weatherAt.In(shanghai).YearDay() {
		return cloneWeather(d.weatherData, false)
	}
	cached := cloneWeather(d.weatherData, true)

	fresh, err := d.weather.fetchWeather(ctx, *d.weatherCfg)
	if err != nil || fresh == nil {
		if err != nil {
			log.Printf("mirror dashboard weather failed: %s", errorSummary(err))
		}
		return cached
	}
	fresh.UpdatedAt = now
	if d.weatherAt.IsZero() || !now.Before(d.weatherAt) {
		d.weatherData = cloneWeather(fresh, false)
		d.weatherAt = now
	}
	return fresh
}
