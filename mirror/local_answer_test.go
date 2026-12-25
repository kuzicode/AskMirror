package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fixtureWeather struct {
	calls int
	down  bool
}

func (f *fixtureWeather) fetchWeather(_ context.Context, c weatherConfig) (*weatherInfo, error) {
	f.calls++
	if f.down {
		return nil, errors.New("offline")
	}
	return &weatherInfo{Name: c.Name, Temp: 20, Description: "多云", Humidity: 80, Apparent: 19,
		Daily: []weatherDay{{Label: "今", Code: 61, Min: 18, Max: 24}, {Label: "明", Code: 0, Min: 16, Max: 25}, {Label: "后", Code: 95, Min: 12, Max: 17}}}, nil
}

func TestWeatherOnBothRoutesFollowsDashboard(t *testing.T) {
	m := testMirror(t, func(r *http.Request) (*http.Response, error) { t.Fatal("unexpected model call"); return nil, nil })
	m.display = &displaySession{id: strings.Repeat("c", 64)}
	now := time.Date(2026, 12, 24, 23, 58, 0, 0, shanghai)
	f := &fixtureWeather{}
	m.dashboard = &dashboardService{weatherCfg: &weatherConfig{Name: "示例市·新区"}, weather: f, now: func() time.Time { return now }}
	if m.dashboard.snapshot(context.Background()).Weather == nil {
		t.Fatal("no forecast")
	}
	ask := func(s string) string {
		return check(t, m, postRequest("/api/ask", "application/json", `{"text":"`+s+`"}`), 200)
	}
	for q, want := range map[string]string{
		"魔镜，今天天气怎么样？": "示例市新区现在多云20°", "天气情况": "18～24°", "示例市新区明天气温如何": "明天晴",
		"今天需不需要带伞": "出门带把伞", "今天会不会下雨": "今天有雨", "现在下雨吗": "现在多云", "明天湿度多少": "只有实时",
		"帮我查一下未来三天天气": "后雷雨", "体感温度": "体感19°", "明天需要带伞吗": "暂未见雨讯", "几点了": "星期",
	} {
		if got := ask(q); !strings.Contains(got, want) || strings.Contains(got, "主人") {
			t.Errorf("%q: %s", q, got)
		}
	}
	r := postRequest("/api/dialogue", "application/json", `{"text":"那后天呢","history":[{"question":"天气如何","answer":"多云"},{"question":"明天呢","answer":"晴"}]}`)
	r.Header.Set("X-AskMirror-Display", m.display.id)
	if got := check(t, m, r, 200); !strings.Contains(got, "后天雷雨") || !strings.Contains(got, `"state":"answer"`) {
		t.Fatal(got)
	}
	if f.calls != 1 {
		t.Fatal("not using warm cache")
	}
	now = now.Add(3 * time.Minute)
	if got := ask("今日天气"); f.calls != 2 || !strings.Contains(got, "20°") {
		t.Fatal("missed midnight rollover")
	}
	now = now.Add(21 * time.Minute)
	f.down = true
	if got := ask("天气"); strings.Contains(got, "20°") || !strings.Contains(got, "没更新") {
		t.Fatal("stale data as fresh")
	}
}

func TestOnlyLocalFactsUseShortcuts(t *testing.T) {
	now := time.Now()
	d := &dashboardService{weatherCfg: &weatherConfig{Name: "例城·新区"}, weather: &fixtureWeather{}, now: func() time.Time { return now },
		specs: defaultMarketSpecs()[:1], market: &httpMarketProvider{},
		marketAt: map[string]time.Time{"cn": now}, marketData: map[string]marketQuote{"SSEC": {ID: "SSEC", Label: "上证指数", Market: "cn", Price: 3210.99, ChangePct: -0.57}}}
	m := &mirror{dashboard: d}
	for _, query := range []string{"别的城市天气如何", "写首关于下雨的诗", "怎么测量温度", "明天呢", "上海天气好吗", "今天天气预报为什么不准"} {
		if got := m.localAnswer(context.Background(), query, []turn{{Question: "上海天气好吗"}}); got != "" {
			t.Fatal(query, got)
		}
	}
	if got := m.localAnswer(context.Background(), "今天大盘怎么样", nil); !strings.Contains(got, "3210.99点，-0.57%") {
		t.Fatal(got)
	}
	d.demo = true
	if got := m.localAnswer(context.Background(), "今天天气", nil); !strings.Contains(got, "还没连上") {
		t.Fatal(got)
	}
}

type fixtureGeocoder struct {
	calls int
}

func (g *fixtureGeocoder) geocode(_ context.Context, city, province string) (*weatherConfig, error) {
	g.calls++
	if city == "杭州" && (province == "" || province == "浙江") {
		return &weatherConfig{Name: "浙江杭州", Lat: 30.27, Lon: 120.15}, nil
	}
	return nil, nil
}

func TestRemoteWeatherLookupAndNoLocalHijack(t *testing.T) {
	now := time.Date(2026, 12, 25, 21, 0, 0, 0, shanghai)
	geo := &fixtureGeocoder{}
	wf := &fixtureWeather{}
	d := &dashboardService{
		weatherCfg: &weatherConfig{Name: "示例市·新区"},
		weather:    wf,
		geocode:    geo,
		now:        func() time.Time { return now },
	}
	m := &mirror{dashboard: d}

	// Dangling fragment "的天气" must never hijack to local weather.
	if got := m.localAnswer(context.Background(), "的天气", nil); got != "" {
		t.Fatalf("dangling fragment hijacked local weather: %q", got)
	}

	// Asking about another city must look up that city, never return local weather.
	got := m.localAnswer(context.Background(), "浙江省杭州市的天气怎么样", nil)
	if !strings.Contains(got, "浙江杭州") || strings.Contains(got, "示例市") {
		t.Fatalf("unexpected remote weather answer: %q", got)
	}
	// Follow-up about tomorrow / rain continues remote city from warm 10-min cache.
	hist := []turn{{Question: "浙江省杭州市的天气怎么样", Answer: got}}
	follow := m.localAnswer(context.Background(), "那明天呢", hist)
	if !strings.Contains(follow, "浙江杭州明天晴") || geo.calls != 1 {
		t.Fatalf("follow-up missed cached remote city: %q calls=%d", follow, geo.calls)
	}
	rainFollow := m.localAnswer(context.Background(), "明天需要带伞吗", hist)
	if !strings.Contains(rainFollow, "浙江杭州") || strings.Contains(rainFollow, "示例市") {
		t.Fatalf("placeless weather follow-up hijacked to local city: %q", rainFollow)
	}

	// Explicit local question still answers local city.
	local := m.localAnswer(context.Background(), "示例市新区今天天气", hist)
	if !strings.Contains(local, "示例市新区") {
		t.Fatalf("explicit local weather failed: %q", local)
	}

	// Unknown place falls back cleanly to model (empty local answer).
	if miss := m.localAnswer(context.Background(), "火星城天气怎么样", nil); miss != "" {
		t.Fatalf("unknown place should fall back to model, got %q", miss)
	}
}

func TestNaturalStopPhrases(t *testing.T) {
	m := &mirror{upstream: &gateway{office: true}}
	for _, phrase := range []string{"叫我停下", "先停下", "停一下", "别查了", "举校任务"} {
		job, done := m.officeJob.begin(context.Background(), true)
		reply := m.localAnswer(context.Background(), phrase, nil)
		if !strings.Contains(reply, "停下来") || !strings.Contains(reply, "中止") {
			t.Fatalf("%q got unexpected stop reply: %q", phrase, reply)
		}
		select {
		case <-job.Done():
		case <-time.After(time.Second):
			t.Fatalf("%q did not cancel job", phrase)
		}
		done()
	}
	// Soft stop word "算了" only intercepts when an office job is active.
	if got := m.localAnswer(context.Background(), "算了", nil); got != "" {
		t.Fatalf("idle soft stop word should go to model, got %q", got)
	}
	job, done := m.officeJob.begin(context.Background(), true)
	if got := m.localAnswer(context.Background(), "算了", nil); !strings.Contains(got, "停下来") {
		t.Fatalf("active soft stop word failed: %q", got)
	}
	<-job.Done()
	done()
}

func TestHTTPGeocoderPreferenceAndBoundedCache(t *testing.T) {
	if _, err := configureDashboard(func(k string) string {
		return map[string]string{"MIRROR_DASHBOARD": "live", "MIRROR_GEOCODE_URL": "http://example.com/geo"}[k]
	}, false); err == nil {
		t.Fatal("accepted non-HTTPS remote geocode URL")
	}
	offDash, err := configureDashboard(func(k string) string {
		return map[string]string{"MIRROR_DASHBOARD": "live", "MIRROR_GEOCODE_URL": "off"}[k]
	}, false)
	if err != nil || offDash.geocode != nil {
		t.Fatalf("expected nil geocoder when off, got err=%v geo=%v", err, offDash.geocode)
	}
	geo := &httpPlaceGeocoder{
		baseURL: defaultGeocodeURL,
		client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Query().Get("name") != "苏州" {
				t.Fatalf("expected city query 苏州, got %s", r.URL.RawQuery)
			}
			return response(200, `{"results":[{"name":"苏州","latitude":33.6,"longitude":116.9,"country_code":"CN","admin1":"安徽省"},{"name":"苏州市","latitude":31.30,"longitude":120.58,"country_code":"CN","admin1":"江苏省"}]}`)
		})},
	}
	cfg, err := geo.geocode(context.Background(), "苏州", "江苏")
	if err != nil || cfg == nil || cfg.Name != "江苏苏州市" || cfg.Lat != 31.30 {
		t.Fatalf("expected Jiangsu Suzhou match, got cfg=%+v err=%v", cfg, err)
	}
	cache := map[string]remoteWeatherEntry{}
	base := time.Date(2026, 12, 25, 21, 0, 0, 0, shanghai)
	for i := range remoteWeatherCacheLimit + 2 {
		if len(cache) >= remoteWeatherCacheLimit {
			evictOldestRemote(cache)
		}
		cache[strings.Repeat("城", i+1)] = remoteWeatherEntry{fetchedAt: base.Add(time.Duration(i) * time.Second)}
	}
	if len(cache) != remoteWeatherCacheLimit {
		t.Fatalf("cache exceeded bound: %d", len(cache))
	}
}
