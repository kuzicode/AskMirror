package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Match whole requests, so e.g. "写一首关于下雨的诗" stays with the model.
var (
	politePrefix    = regexp.MustCompile("^(?:嘿魔镜|魔镜|请问|请|能不能|可以|帮我|帮忙|给我看看|我想问一下|你能|你帮我|查询一下|查询|说说|给我|我想知道|告诉我|查一下|查查|查|播报一下|说一下|看看|那)+")
	stopTaskRequest = regexp.MustCompile("^(?:叫你|叫我|请你|请|让我|先|帮我|快|好了)?(?:停下|停一下|停一停|停下来|别查了|别办了|别做了|不用查了|不用办了|取消(?:当前)?任务|停止(?:当前)?任务|举校任务)(?:吧|啊|啦|了)?$")
	softStopRequest = regexp.MustCompile("^(?:先)?(?:算了|不用了|先不用了)(?:吧|啊|啦|了)?$")
	localPlaceHint  = regexp.MustCompile("本地|当地|这里|这边|这儿")
	weatherTerms    = regexp.MustCompile("天气|气温|温度|湿度|体感|下雨|有雨|带伞|雨伞|下不下雨|天气预报|带雨伞|下雪|冷不冷|热不热|几度|多少度|会晴|晴天")
	weatherRequest  = regexp.MustCompile("^(?:今天|今日|现在|当前|此刻|明天|明日|后天|今明两天|未来三天|这三天|这几天|最近|外面|这里|当地|本地|我们|这边|这儿|未来3天|出门|的|天气|预报|情况|气温|温度|湿度|体感|最高|最低|有没有|有雨|下雨|下不下雨|下雪|雨伞|带伞|带|雨|冷不冷|热不热|晴天|晴|怎么样|怎样|怎么|如何|什么|多少|几度|度|是|很|好不好|好吗|好|会不会|会|不会|要不要|需不需要|需要|要|用不用|用|有|不|了|吗|呀|呢|啊|吧|一下)+$")
	weatherFollow   = regexp.MustCompile("^(?:今天|明天|后天|现在|未来三天)(?:呢|怎么样|如何|吗)?$")
	timeRequest     = regexp.MustCompile("^(?:今天|现在|当前)?(?:几点了?|几点钟了?|时间|几月几号|几月几日|几号|日期|星期几|周几)(?:呢|啊)?$")
	marketRequest   = regexp.MustCompile("^(?:现在|今天|当前)?(大盘|股市|行情|上证指数|上证|沪深三百|沪深300|标普五百|标普500|纳指一百|纳指100|纳斯达克100)(?:的|指数|行情|表现|怎么样|如何|涨跌幅|多少|点|是|呢|涨了|跌了)*$")
)

func compactQuestion(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return r
	}, s)
	return politePrefix.ReplaceAllString(s, "")
}

func (m *mirror) localAnswer(ctx context.Context, text string, history []turn) string {
	q := compactQuestion(text)
	if m.upstream != nil && m.upstream.office {
		if stopTaskRequest.MatchString(q) || (softStopRequest.MatchString(q) && m.officeJob.active()) {
			return m.officeJob.stop()
		}
	}
	d := m.dashboard
	if timeRequest.MatchString(q) {
		now := time.Now().In(shanghai)
		return fmt.Sprintf("%d月%d日，星期%c，%s。", now.Month(), now.Day(), []rune("日一二三四五六")[now.Weekday()], now.Format("15:04"))
	}
	if match := marketRequest.FindStringSubmatch(q); match != nil {
		return d.quoteAnswer(ctx, match[1])
	}
	isFollow := weatherFollow.MatchString(q)
	if !weatherTerms.MatchString(q) && !isFollow {
		return ""
	}
	// Bare dangling fragments like "的天气" (usually from split speech) must never grab local weather.
	if strings.HasPrefix(q, "的") && len([]rune(q)) <= 3 {
		return ""
	}
	if isFollow {
		return d.followWeatherAnswer(ctx, q, history)
	}
	stripped := d.stripPlace(q)
	explicitLocal := stripped != q || localPlaceHint.MatchString(q)
	if weatherRequest.MatchString(stripped) {
		// If the user just asked about another city, don't hijack a placeless weather follow-up with local weather.
		if !explicitLocal {
			if prov, city, ok := d.recentRemotePlace(history); ok {
				if w := d.lookupRemoteWeather(ctx, prov, city); w != nil {
					return weatherSummary(q, w)
				}
				return ""
			}
		}
		if d == nil || d.disabled || d.demo || d.weatherCfg == nil {
			return "我还没连上本地天气。"
		}
		w := d.getWeather(ctx, d.now())
		if w == nil || w.Stale {
			return "天气暂时没更新，稍后再问我吧。"
		}
		return weatherSummary(stripped, w)
	}
	if prov, city, ok := extractWeatherPlace(q); ok {
		if w := d.lookupRemoteWeather(ctx, prov, city); w != nil {
			return weatherSummary(q, w)
		}
	}
	return ""
}

func (d *dashboardService) followWeatherAnswer(ctx context.Context, q string, history []turn) string {
	if prov, city, ok := d.recentRemotePlace(history); ok {
		if w := d.lookupRemoteWeather(ctx, prov, city); w != nil {
			return weatherSummary(q, w)
		}
		return ""
	}
	if !d.weatherHistory(history) {
		return ""
	}
	if d == nil || d.disabled || d.demo || d.weatherCfg == nil {
		return "我还没连上本地天气。"
	}
	w := d.getWeather(ctx, d.now())
	if w == nil || w.Stale {
		return "天气暂时没更新，稍后再问我吧。"
	}
	return weatherSummary(q, w)
}

func (d *dashboardService) recentRemotePlace(history []turn) (string, string, bool) {
	for i := len(history) - 1; i >= 0; i-- {
		q := compactQuestion(history[i].Question)
		if weatherTerms.MatchString(q) {
			stripped := d.stripPlace(q)
			if weatherRequest.MatchString(stripped) {
				return "", "", false
			}
			return extractWeatherPlace(q)
		}
		if !weatherFollow.MatchString(q) {
			break
		}
	}
	return "", "", false
}

// Only remove known local names. A different city must never get our forecast.
func (d *dashboardService) stripPlace(q string) string {
	if d == nil || d.weatherCfg == nil {
		return q
	}
	for i, place := range strings.Split(d.weatherCfg.Name, "·") {
		if place == "" {
			continue
		}
		suffix := "区"
		if i == 0 {
			suffix = "市"
		}
		q = strings.ReplaceAll(q, place+suffix, "")
		q = strings.ReplaceAll(q, place, "")
	}
	return q
}

func (d *dashboardService) weatherHistory(history []turn) bool {
	for i := len(history) - 1; i >= 0; i-- {
		q := compactQuestion(history[i].Question)
		if weatherTerms.MatchString(q) {
			return weatherRequest.MatchString(d.stripPlace(q))
		}
		if !weatherFollow.MatchString(q) {
			break
		}
	}
	return false
}

func weatherSummary(q string, w *weatherInfo) string {
	name := strings.ReplaceAll(w.Name, "·", "")
	if strings.Contains(q, "湿度") || strings.Contains(q, "体感") {
		if !strings.Contains(q, "明") && !strings.Contains(q, "后天") {
			return fmt.Sprintf("%s现在%.0f°，体感%.0f°，湿度%d%%。", name, w.Temp, w.Apparent, w.Humidity)
		}
		return "目前只有实时体感和湿度。"
	}
	day := 0
	switch {
	case strings.Contains(q, "今明"), strings.Contains(q, "三天"), strings.Contains(q, "3天"), strings.Contains(q, "这几天"):
		var days []string
		for i, d := range w.Daily {
			if i == 2 && strings.Contains(q, "今明") {
				break
			}
			_, desc, _ := describeWMO(d.Code)
			days = append(days, fmt.Sprintf("%s%s%.0f～%.0f°", d.Label, desc, d.Min, d.Max))
		}
		if len(days) > 0 {
			return name + "，" + strings.Join(days, "，") + "。"
		}
	case strings.Contains(q, "后天"):
		day = 2
	case strings.Contains(q, "明"):
		day = 1
	}
	if day >= len(w.Daily) {
		return "这天的预报还没更新。"
	}
	d := w.Daily[day]
	_, desc, cond := describeWMO(d.Code)
	if strings.Contains(q, "现在") && strings.Contains(q, "雨") && day == 0 && !strings.Contains(q, "伞") {
		return fmt.Sprintf("%s现在%s，%.0f°。", name, w.Description, w.Temp)
	}
	if strings.Contains(q, "伞") || strings.Contains(q, "雨") {
		if cond == "rain" || (day == 0 && w.Condition == "rain") {
			return name + d.Label + "天有雨，出门带把伞。"
		}
		return name + d.Label + "天预报" + desc + "，暂未见雨讯。"
	}
	if day > 0 || strings.Contains(q, "最高") || strings.Contains(q, "最低") || strings.Contains(q, "预报") {
		return fmt.Sprintf("%s%s天%s，%.0f～%.0f°。", name, d.Label, desc, d.Min, d.Max)
	}
	return fmt.Sprintf("%s现在%s%.0f°，今天%.0f～%.0f°。", name, w.Description, w.Temp, d.Min, d.Max)
}

func (d *dashboardService) quoteAnswer(ctx context.Context, name string) string {
	if d == nil || d.disabled || d.demo {
		return "暂时没有实时行情。"
	}
	id := map[string]string{"上证": "SSEC", "上证指数": "SSEC", "沪深三百": "CSI300", "沪深300": "CSI300", "标普五百": "SPX", "标普500": "SPX", "纳指100": "NDX", "纳指一百": "NDX", "纳斯达克100": "NDX"}[name]
	var lines []string
	for _, v := range d.getMarket(ctx, d.now()) {
		if v.Stale || (id == "" && v.Market != "cn") || (id != "" && v.ID != id) {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s%.2f点，%+.2f%%", v.Label, v.Price, v.ChangePct))
		if len(lines) == 2 {
			break
		}
	}
	if len(lines) == 0 {
		return "行情暂时没更新。"
	}
	return strings.Join(lines, "。") + "。"
}
