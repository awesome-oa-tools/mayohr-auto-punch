package holiday

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/2026.json" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`[
			{"date":"20261224","week":"四","isHoliday":false,"description":""},
			{"date":"20261225","week":"五","isHoliday":true,"description":"行憲紀念日"},
			{"date":"20261226","week":"六","isHoliday":true,"description":""}
		]`))
	}))
	defer srv.Close()
	c := &Checker{BaseURL: srv.URL}

	tests := []struct {
		at   time.Time
		want Result
	}{
		{time.Date(2026, 12, 24, 9, 0, 0, 0, Taipei), Result{}},
		{time.Date(2026, 12, 25, 9, 0, 0, 0, Taipei), Result{Holiday: true, Description: "行憲紀念日"}},
		// 01:00 UTC on the 24th is 09:00 in Taipei on the 24th, a work day.
		{time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC), Result{}},
		// 18:00 UTC on the 24th is already the 25th in Taipei.
		{time.Date(2026, 12, 24, 18, 0, 0, 0, time.UTC), Result{Holiday: true, Description: "行憲紀念日"}},
		// A day that the file does not list is a work day, as in version 1.
		{time.Date(2026, 12, 28, 9, 0, 0, 0, Taipei), Result{}},
	}
	for _, tt := range tests {
		got := c.Check(context.Background(), tt.at)
		if got.Holiday != tt.want.Holiday || got.Description != tt.want.Description || got.Fallback != nil {
			t.Errorf("%v: got %+v, want %+v", tt.at, got, tt.want)
		}
	}
}

func TestCheckFallsBackToWeekends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := &Checker{BaseURL: srv.URL}

	sat := c.Check(context.Background(), time.Date(2026, 12, 26, 9, 0, 0, 0, Taipei))
	if !sat.Holiday || sat.Fallback == nil {
		t.Errorf("Saturday: got %+v", sat)
	}
	fri := c.Check(context.Background(), time.Date(2026, 12, 25, 9, 0, 0, 0, Taipei))
	if fri.Holiday || fri.Fallback == nil {
		t.Errorf("Friday: got %+v", fri)
	}
}
