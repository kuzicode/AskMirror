package main

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	defaultGeocodeURL       = "https://geocoding-api.open-meteo.com/v1/search"
	remoteWeatherCacheLimit = 16
	remoteWeatherCacheTTL   = 10 * time.Minute
	remoteWeatherTimeout    = 4 * time.Second
)

type placeGeocoder interface {
	geocode(ctx context.Context, city, provinceHint string) (*weatherConfig, error)
}

type remoteWeatherEntry struct {
	info      *weatherInfo
	fetchedAt time.Time
}

type httpPlaceGeocoder struct {
	client  *http.Client
	baseURL string
}

type geoCandidate struct {
	Name        string  `json:"name"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	CountryCode string  `json:"country_code"`
	Admin1      string  `json:"admin1"`
	Admin2      string  `json:"admin2"`
}

func (g *httpPlaceGeocoder) geocode(ctx context.Context, city, provinceHint string) (*weatherConfig, error) {
	if g == nil || g.baseURL == "" || city == "" {
		return nil, nil
	}
	u, err := url.Parse(g.baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("name", city)
	q.Set("count", "5")
	q.Set("language", "zh")
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	var payload struct {
		Results []geoCandidate `json:"results"`
	}
	if err := fetchJSON(ctx, g.client, u.String(), &payload); err != nil {
		return nil, err
	}
	best := pickGeoCandidate(payload.Results, city, provinceHint)
	if best == nil {
		return nil, nil
	}
	label := strings.TrimSpace(best.Name)
	if label == "" {
		label = city
	}
	if provinceHint != "" && !strings.Contains(label, provinceHint) {
		label = provinceHint + label
	}
	return &weatherConfig{Name: label, Lat: best.Latitude, Lon: best.Longitude}, nil
}

func pickGeoCandidate(results []geoCandidate, city, provinceHint string) *geoCandidate {
	if len(results) == 0 {
		return nil
	}
	var best *geoCandidate
	bestScore := -1
	for i := range results {
		r := &results[i]
		score := 0
		if strings.EqualFold(r.CountryCode, "CN") {
			score += 4
		}
		if provinceHint != "" {
			if strings.Contains(r.Admin1, provinceHint) || strings.Contains(r.Admin2, provinceHint) {
				score += 10
			} else {
				continue
			}
		}
		if r.Name == city || strings.TrimSuffix(r.Name, "市") == city || strings.TrimSuffix(r.Name, "县") == city {
			score += 3
		}
		if score > bestScore {
			bestScore = score
			best = r
		}
	}
	return best
}

var (
	nonPlaceTerms = regexp.MustCompile("别的|其他|其它|不同|哪个|哪里|哪儿|什么地方|为什么|怎么测|写首|写一首|画|关于|穿衣|衣服|外套|裤|裙|鞋|原因|原理|意思|新闻|当地|本地|这里|这边|这儿|外面|我们|你们|他们|自己|所有|全国|全球|世界")
	weatherStrip  = regexp.MustCompile("(?:今天|今日|现在|当前|此刻|明天|明日|后天|今明两天|未来三天|未来3天|这三天|这几天|最近|出门|天气预报|预报|天气|情况|气温|温度|湿度|体感|最高|最低|有没有|下不下雨|下雨|有雨|下雪|雨伞|带伞|带|雨|冷不冷|热不热|晴天|晴|怎么样|怎样|怎么|如何|什么|多少|几度|度|好不好|好吗|好|会不会|会|不会|要不要|需不需要|需要|要|用不用|用|有|不|是|很|的|了|吗|呀|呢|啊|吧|一下)")
	provinceNames = []string{
		"黑龙江", "内蒙古", "新疆", "西藏", "宁夏", "广西",
		"北京", "上海", "天津", "重庆",
		"河北", "山西", "辽宁", "吉林", "江苏", "浙江", "安徽", "福建", "江西", "山东",
		"河南", "湖北", "湖南", "广东", "海南", "四川", "贵州", "云南", "陕西", "甘肃", "青海", "台湾",
		"香港", "澳门",
	}
)

func extractWeatherPlace(q string) (province, city string, ok bool) {
	if !weatherTerms.MatchString(q) || nonPlaceTerms.MatchString(q) {
		return "", "", false
	}
	rem := weatherStrip.ReplaceAllString(q, "")
	runes := []rune(rem)
	if len(runes) < 2 || len(runes) > 10 {
		return "", "", false
	}
	for _, r := range runes {
		if !unicode.Is(unicode.Han, r) {
			return "", "", false
		}
	}
	province, city = splitProvinceCity(rem)
	city = trimAdminSuffix(city)
	if len([]rune(city)) < 2 {
		return "", "", false
	}
	return province, city, true
}

func splitProvinceCity(raw string) (province, city string) {
	for _, p := range provinceNames {
		if !strings.HasPrefix(raw, p) {
			continue
		}
		rest := strings.TrimPrefix(raw, p)
		for _, suffix := range []string{"省", "市", "自治区", "特别行政区"} {
			rest = strings.TrimPrefix(rest, suffix)
		}
		if len([]rune(rest)) >= 2 {
			return p, rest
		}
		return "", p
	}
	return "", raw
}

func trimAdminSuffix(name string) string {
	for _, suffix := range []string{"市", "县", "区"} {
		if strings.HasSuffix(name, suffix) {
			trimmed := strings.TrimSuffix(name, suffix)
			if len([]rune(trimmed)) >= 2 {
				return trimmed
			}
		}
	}
	return name
}

func (d *dashboardService) lookupRemoteWeather(ctx context.Context, province, city string) *weatherInfo {
	if d == nil || d.disabled || d.demo || d.geocode == nil || d.weather == nil || city == "" {
		return nil
	}
	now := d.now()
	key := province + "|" + city

	d.remoteMu.Lock()
	if entry, ok := d.remoteCache[key]; ok && !now.Before(entry.fetchedAt) &&
		now.Sub(entry.fetchedAt) < remoteWeatherCacheTTL &&
		now.In(shanghai).YearDay() == entry.fetchedAt.In(shanghai).YearDay() {
		cached := cloneWeather(entry.info, false)
		d.remoteMu.Unlock()
		return cached
	}
	d.remoteMu.Unlock()

	sub, cancel := context.WithTimeout(ctx, remoteWeatherTimeout)
	defer cancel()
	cfg, err := d.geocode.geocode(sub, city, province)
	if err != nil {
		log.Printf("mirror remote geocode failed: %s", errorSummary(err))
		return nil
	}
	if cfg == nil {
		return nil
	}
	info, err := d.weather.fetchWeather(sub, *cfg)
	if err != nil || info == nil {
		if err != nil {
			log.Printf("mirror remote weather failed: %s", errorSummary(err))
		}
		return nil
	}
	info.UpdatedAt = now

	d.remoteMu.Lock()
	if d.remoteCache == nil {
		d.remoteCache = make(map[string]remoteWeatherEntry, 4)
	}
	if len(d.remoteCache) >= remoteWeatherCacheLimit {
		evictOldestRemote(d.remoteCache)
	}
	d.remoteCache[key] = remoteWeatherEntry{info: cloneWeather(info, false), fetchedAt: now}
	d.remoteMu.Unlock()
	return info
}

func evictOldestRemote(cache map[string]remoteWeatherEntry) {
	var oldestKey string
	var oldestAt time.Time
	for k, v := range cache {
		if oldestKey == "" || v.fetchedAt.Before(oldestAt) {
			oldestKey = k
			oldestAt = v.fetchedAt
		}
	}
	if oldestKey != "" {
		delete(cache, oldestKey)
	}
}
