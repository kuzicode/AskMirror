package main

import (
	"context"
	"log"
	"time"
	_ "time/tzdata"
)

var (
	shanghai, _ = time.LoadLocation("Asia/Shanghai")
	newYork, _  = time.LoadLocation("America/New_York")
)

// This is a polling schedule, not an exchange holiday calendar.
func marketState(market string, now time.Time) string {
	if market == "crypto" {
		return "open"
	}
	local := now.In(shanghai)
	if market == "us" {
		local = now.In(newYork)
	}
	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		return "closed"
	}
	minute := local.Hour()*60 + local.Minute()
	closeAt := 16 * 60
	if market == "cn" {
		closeAt = 15 * 60
		if minute >= 11*60+30 && minute < 13*60 {
			return "closed"
		}
	}
	if minute >= 9*60+30 && minute < closeAt {
		return "open"
	}
	return "closed"
}

func marketDue(market string, now, last time.Time) bool {
	if last.IsZero() {
		return true
	}
	if now.Before(last) {
		return false
	}
	state := marketState(market, now)
	if state != marketState(market, last) {
		return true
	}
	if state == "closed" {
		return now.Sub(last) >= 20*time.Minute
	}
	return now.Sub(last) >= marketCacheTTL
}

func (d *dashboardService) getMarket(ctx context.Context, now time.Time) []marketQuote {
	if d.market == nil || len(d.specs) == 0 {
		return []marketQuote{}
	}
	d.marketMu.Lock()
	defer d.marketMu.Unlock()
	if d.marketData == nil {
		d.marketData = make(map[string]marketQuote)
		d.marketAt = make(map[string]time.Time)
	}
	var due []marketSpec
	for _, s := range d.specs {
		if marketDue(s.Market, now, d.marketAt[s.Market]) {
			due = append(due, s)
		}
	}
	if len(due) > 0 {
		fresh, err := d.market.fetchMarket(ctx, due)
		if err != nil {
			log.Printf("mirror dashboard market failed: %s", errorSummary(err))
		}
		if ctx.Err() == nil || len(fresh) > 0 {
			for _, s := range due {
				d.marketAt[s.Market] = now
			}
		}
		for _, s := range due {
			if q, ok := d.marketData[s.ID]; ok {
				q.Stale = true
				d.marketData[s.ID] = q
			}
		}
		for _, q := range fresh {
			q.UpdatedAt = now
			d.marketData[q.ID] = q
		}
	}
	out := make([]marketQuote, 0, len(d.specs))
	for _, s := range d.specs {
		if q, ok := d.marketData[s.ID]; ok {
			q.MarketState = marketState(s.Market, now)
			out = append(out, q)
		}
	}
	return out
}
