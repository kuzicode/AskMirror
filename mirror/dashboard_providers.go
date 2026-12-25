package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

func fetchJSON(ctx context.Context, client *http.Client, target string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "AskMirror/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return upstreamStatusError{code: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, dashboardRespLimit+1))
	if err != nil {
		return err
	}
	if len(data) > dashboardRespLimit {
		return errUpstreamTooLarge
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return errUpstreamDecode
	}
	return nil
}

type httpMarketProvider struct {
	client    *http.Client
	indexURL  string
	cryptoURL string
	timeout   time.Duration
}

func (p *httpMarketProvider) fetchMarket(ctx context.Context, specs []marketSpec) ([]marketQuote, error) {
	var idxSpecs, cryptoSpecs []marketSpec
	for _, s := range specs {
		if s.Market == "crypto" {
			if p.cryptoURL != "" {
				cryptoSpecs = append(cryptoSpecs, s)
			}
		} else {
			idxSpecs = append(idxSpecs, s)
		}
	}
	limit := p.timeout
	if limit <= 0 {
		limit = dashboardHTTPTimeout
	}
	idxOut := map[string]marketQuote{}
	cryptoOut := map[string]marketQuote{}
	var idxErr, cryptoErr error
	var wg sync.WaitGroup
	if len(idxSpecs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			idxErr = p.fetchIndices(sub, idxSpecs, idxOut)
		}()
	}
	if len(cryptoSpecs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sub, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			cryptoErr = p.fetchCrypto(sub, cryptoSpecs, cryptoOut)
		}()
	}
	wg.Wait()

	quotes := make([]marketQuote, 0, len(idxOut)+len(cryptoOut))
	for _, s := range specs {
		if q, ok := idxOut[s.ID]; ok {
			quotes = append(quotes, q)
		} else if q, ok := cryptoOut[s.ID]; ok {
			quotes = append(quotes, q)
		}
	}
	var firstErr error
	if idxErr != nil {
		firstErr = idxErr
	} else if cryptoErr != nil {
		firstErr = cryptoErr
	}
	return quotes, firstErr
}

func (p *httpMarketProvider) fetchIndices(ctx context.Context, specs []marketSpec, out map[string]marketQuote) error {
	secids := make([]string, len(specs))
	bySecID := make(map[string]marketSpec, len(specs))
	for i, s := range specs {
		secids[i] = s.Symbol
		bySecID[s.Symbol] = s
	}
	u, err := url.Parse(p.indexURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("fltt", "2")
	q.Set("invt", "2")
	q.Set("fields", "f2,f3,f12,f13,f14")
	q.Set("secids", strings.Join(secids, ","))
	u.RawQuery = q.Encode()

	var payload struct {
		Data struct {
			Diff []struct {
				Price json.RawMessage `json:"f2"`
				Pct   json.RawMessage `json:"f3"`
				Code  string          `json:"f12"`
				Mkt   int             `json:"f13"`
			} `json:"diff"`
		} `json:"data"`
	}
	if err := fetchJSON(ctx, p.client, u.String(), &payload); err != nil {
		return err
	}
	for _, row := range payload.Data.Diff {
		spec, ok := bySecID[fmt.Sprintf("%d.%s", row.Mkt, row.Code)]
		if !ok {
			continue
		}
		price, okP := parseFlexFloat(row.Price)
		pct, okC := parseFlexFloat(row.Pct)
		if !okP || !okC || price <= 0 {
			continue
		}
		out[spec.ID] = marketQuote{
			ID: spec.ID, Label: spec.Label, Market: spec.Market, Unit: spec.Unit,
			Price: price, ChangePct: pct, Direction: quoteDirection(pct),
		}
	}
	return nil
}

func (p *httpMarketProvider) fetchCrypto(ctx context.Context, specs []marketSpec, out map[string]marketQuote) error {
	syms := make([]string, len(specs))
	for i, s := range specs {
		syms[i] = strings.ToUpper(s.Symbol)
	}
	u, err := url.Parse(p.cryptoURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("fsyms", strings.Join(syms, ","))
	q.Set("tsyms", "USD")
	u.RawQuery = q.Encode()

	var payload struct {
		Raw map[string]map[string]struct {
			Price float64  `json:"PRICE"`
			Pct   *float64 `json:"CHANGEPCT24HOUR"`
		} `json:"RAW"`
	}
	if err := fetchJSON(ctx, p.client, u.String(), &payload); err != nil {
		return err
	}
	for _, s := range specs {
		usd, ok := payload.Raw[strings.ToUpper(s.Symbol)]["USD"]
		if !ok || usd.Price <= 0 || usd.Pct == nil {
			continue
		}
		out[s.ID] = marketQuote{
			ID: s.ID, Label: s.Label, Market: s.Market, Unit: s.Unit,
			Price: usd.Price, ChangePct: *usd.Pct, Direction: quoteDirection(*usd.Pct),
		}
	}
	return nil
}

func parseFlexFloat(raw json.RawMessage) (float64, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return v, true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	}
	return 0, false
}

type httpWeatherProvider struct {
	client  *http.Client
	baseURL string
}

func (p *httpWeatherProvider) fetchWeather(ctx context.Context, cfg weatherConfig) (*weatherInfo, error) {
	u, err := url.Parse(p.baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("latitude", strconv.FormatFloat(cfg.Lat, 'f', 4, 64))
	q.Set("longitude", strconv.FormatFloat(cfg.Lon, 'f', 4, 64))
	q.Set("current", "temperature_2m,apparent_temperature,relative_humidity_2m,weather_code")
	q.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min")
	q.Set("timezone", "auto")
	q.Set("forecast_days", "3")
	u.RawQuery = q.Encode()

	var payload struct {
		Current struct {
			Temp     *float64 `json:"temperature_2m"`
			Apparent *float64 `json:"apparent_temperature"`
			Humidity *int     `json:"relative_humidity_2m"`
			Code     *int     `json:"weather_code"`
		} `json:"current"`
		Daily struct {
			Code []*int     `json:"weather_code"`
			Max  []*float64 `json:"temperature_2m_max"`
			Min  []*float64 `json:"temperature_2m_min"`
		} `json:"daily"`
	}
	if err := fetchJSON(ctx, p.client, u.String(), &payload); err != nil {
		return nil, err
	}
	c, d := payload.Current, payload.Daily
	if c.Temp == nil || c.Apparent == nil || c.Humidity == nil || c.Code == nil ||
		*c.Humidity < 0 || *c.Humidity > 100 || len(d.Code) == 0 ||
		len(d.Min) != len(d.Code) || len(d.Max) != len(d.Code) {
		return nil, errUpstreamDecode
	}
	icon, desc, cond := describeWMO(*c.Code)
	dayLabels := []string{"今", "明", "后"}
	n := min(len(dayLabels), len(d.Code))
	daily := make([]weatherDay, 0, n)
	for i := range n {
		if d.Code[i] == nil || d.Min[i] == nil || d.Max[i] == nil || *d.Min[i] > *d.Max[i] {
			return nil, errUpstreamDecode
		}
		dIcon, _, _ := describeWMO(*d.Code[i])
		daily = append(daily, weatherDay{
			Label: dayLabels[i],
			Code:  *d.Code[i],
			Icon:  dIcon,
			Min:   math.Round(*d.Min[i]),
			Max:   math.Round(*d.Max[i]),
		})
	}
	return &weatherInfo{
		Name:        cfg.Name,
		Temp:        math.Round(*c.Temp),
		Apparent:    math.Round(*c.Apparent),
		Humidity:    *c.Humidity,
		Code:        *c.Code,
		Icon:        icon,
		Description: desc,
		Condition:   cond,
		Daily:       daily,
	}, nil
}

func describeWMO(code int) (icon, desc, cond string) {
	switch {
	case code == 0:
		return "sun", "晴", "clear"
	case code == 1 || code == 2:
		return "partly", "多云", "cloudy"
	case code == 3:
		return "cloud", "阴", "cloudy"
	case code == 45 || code == 48:
		return "fog", "雾", "fog"
	case (code >= 51 && code <= 67) || (code >= 80 && code <= 82):
		return "rain", "有雨", "rain"
	case (code >= 71 && code <= 77) || code == 85 || code == 86:
		return "snow", "有雪", "snow"
	case code >= 95:
		return "storm", "雷雨", "rain"
	default:
		return "cloud", "多云", "cloudy"
	}
}

func cloneWeather(src *weatherInfo, stale bool) *weatherInfo {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Daily = append([]weatherDay(nil), src.Daily...)
	cp.Stale = stale
	return &cp
}

func quoteDirection(pct float64) string {
	switch {
	case pct > 0.005:
		return "up"
	case pct < -0.005:
		return "down"
	default:
		return "flat"
	}
}
