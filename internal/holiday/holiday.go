// Package holiday tells whether a day is a day off in Taiwan, from the
// government calendar that github.com/ruyut/TaiwanCalendar publishes.
package holiday

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Taipei is the time zone of the calendar. Taiwan has no daylight saving time,
// so a fixed offset needs no time zone database.
var Taipei = time.FixedZone("Asia/Taipei", 8*60*60)

// DefaultBaseURL serves one JSON file a year, such as 2026.json.
const DefaultBaseURL = "https://cdn.jsdelivr.net/gh/ruyut/TaiwanCalendar/data"

// Day is one entry of the calendar.
type Day struct {
	Date        string `json:"date"` // 20260101
	Week        string `json:"week"` // 四
	IsHoliday   bool   `json:"isHoliday"`
	Description string `json:"description"` // 開國紀念日, or empty for a weekend
}

// Result is the answer for one day.
type Result struct {
	Holiday     bool
	Description string
	// Fallback is set when the calendar could not be read and the answer
	// only looks at Saturday and Sunday. It holds the reason.
	Fallback error
}

// Checker reads the calendar.
type Checker struct {
	Client  *http.Client
	BaseURL string
}

// Check answers for the day of t in Taipei. When the calendar cannot be read,
// it answers from the day of the week, as version 1 did, and sets Fallback.
func (c *Checker) Check(ctx context.Context, t time.Time) Result {
	t = t.In(Taipei)
	days, err := c.year(ctx, t.Year())
	if err != nil {
		wd := t.Weekday()
		return Result{Holiday: wd == time.Saturday || wd == time.Sunday, Fallback: err}
	}
	date := t.Format("20060102")
	for _, d := range days {
		if d.Date == date {
			return Result{Holiday: d.IsHoliday, Description: d.Description}
		}
	}
	return Result{}
}

func (c *Checker) year(ctx context.Context, year int) ([]Day, error) {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/%d.json", base, year), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the calendar of %d: HTTP %d", year, resp.StatusCode)
	}
	var days []Day
	if err := json.NewDecoder(resp.Body).Decode(&days); err != nil {
		return nil, fmt.Errorf("the calendar of %d: %w", year, err)
	}
	if len(days) == 0 {
		return nil, fmt.Errorf("the calendar of %d is empty", year)
	}
	return days, nil
}
