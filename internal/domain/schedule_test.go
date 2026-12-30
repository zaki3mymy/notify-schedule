package domain

import (
	"slices"
	"testing"
	"time"
)

func TestDailyScheduleIsEmpty(t *testing.T) {
	date := mustDate(t, 2026, time.November, 12, mustLoadLocation(t, "Asia/Tokyo"))
	if !(DailySchedule{Date: date}).IsEmpty() {
		t.Error("予定がないのに IsEmpty() = false")
	}
	if (DailySchedule{Date: date, Events: []Event{{Title: "a"}}}).IsEmpty() {
		t.Error("予定があるのに IsEmpty() = true")
	}
}

func TestDailyScheduleIsPartial(t *testing.T) {
	date := mustDate(t, 2026, time.November, 12, mustLoadLocation(t, "Asia/Tokyo"))
	if (DailySchedule{Date: date, Events: []Event{{Title: "a"}}}).IsPartial() {
		t.Error("取得できなかったカレンダーがないのに IsPartial() = true")
	}
	if !(DailySchedule{Date: date, FailedCalendars: []Calendar{{Label: "仕事"}}}).IsPartial() {
		t.Error("取得できなかったカレンダーがあるのに IsPartial() = false")
	}
}

func TestDailyScheduleSortedEvents(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	date := mustDate(t, 2026, time.November, 12, tokyo)
	at := func(hour int) time.Time { return time.Date(2026, time.November, 12, hour, 0, 0, 0, tokyo) }

	events := []Event{
		{Title: "c", Start: at(10), End: at(11), CalendarLabel: "仕事"},
		{Title: "b", Start: at(9), End: at(11), CalendarLabel: "仕事"},
		{Title: "a", Start: at(9), End: at(10), CalendarLabel: "仕事"},
		{Title: "終日2", Start: at(0), End: at(24), AllDay: true, CalendarLabel: "家族"},
		{Title: "終日1", Start: at(0), End: at(24), AllDay: true, CalendarLabel: "仕事"},
		{Title: "同じ時刻の b", Start: at(12), End: at(13), CalendarLabel: "家族"},
		{Title: "同じ時刻の a", Start: at(12), End: at(13), CalendarLabel: "仕事"},
		{Title: "同じ時刻の 0", Start: at(12), End: at(13), CalendarLabel: "家族"},
	}
	// 終日はラベル順（仕事・家族）、時刻指定は開始→終了の順、同じ時刻ならラベル→タイトルの順
	// （「同じ時刻の 0」は、タイトルだけで並べると先頭に来る。ラベルでも並べていることを確かめる）
	want := []string{"終日1", "終日2", "a", "b", "c", "同じ時刻の a", "同じ時刻の 0", "同じ時刻の b"}

	// 元の並びがたまたま正しい順に近いと、比べる条件が抜けていても気づけないので、
	// 先頭をずらした並びと、その逆順のすべてで、同じ順になることを確かめる
	for i := range events {
		rotated := slices.Concat(events[i:], events[:i])
		reversed := slices.Clone(rotated)
		slices.Reverse(reversed)
		for _, input := range [][]Event{rotated, reversed} {
			schedule := DailySchedule{Date: date, Events: input}
			original := slices.Clone(input)

			var got []string
			for _, e := range schedule.SortedEvents() {
				got = append(got, e.Title)
			}
			if !slices.Equal(got, want) {
				t.Errorf("SortedEvents() = %q, want %q（元の並び: %v）", got, want, original)
			}
			if !slices.Equal(schedule.Events, original) {
				t.Error("SortedEvents() が Events を書き換えた")
			}
		}
	}
}
