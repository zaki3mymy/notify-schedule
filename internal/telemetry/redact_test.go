package telemetry

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const (
	testCalendarID = "family@group.calendar.google.com"
	testHost       = "abc123.execute-api.ap-northeast-1.amazonaws.com"
)

// testProvider は、トレースを送らない Provider に、テスト用の伏せる値を足したもの。
func testProvider() *Provider {
	p := &Provider{r: &redactor{}}
	p.Hide("{calendarId}", testCalendarID)
	p.Hide("{host}", testHost)
	return p
}

func TestHideRedactsURLForms(t *testing.T) {
	p := testProvider()
	tests := []struct {
		in, want string
	}{
		{
			in:   "https://www.googleapis.com/calendar/v3/calendars/family@group.calendar.google.com/events?alt=json",
			want: "https://www.googleapis.com/calendar/v3/calendars/{calendarId}/events?alt=json",
		},
		{
			// Google の API クライアントは、URL の中で @ を %40 にする（googleapi.Expand）
			in:   "https://www.googleapis.com/calendar/v3/calendars/family%40group.calendar.google.com/events",
			want: "https://www.googleapis.com/calendar/v3/calendars/{calendarId}/events",
		},
		{in: "https://" + testHost + "/dev/notify", want: "https://{host}/dev/notify"},
		{in: testHost, want: "{host}"},
		{in: "関係のない文字列", want: "関係のない文字列"},
	}
	for _, tt := range tests {
		if got := p.r.redact(tt.in); got != tt.want {
			t.Errorf("redact(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestRedactorReplacesLongerValuesFirst(t *testing.T) {
	// 先頭が同じ2つの値で確かめる（strings.Replacer は、同じ位置で始まる値では、先に渡したものを優先する）
	const short, long = "work@example.com", "work@example.com.internal"
	add := map[string]func(r *redactor){
		"短い値を先に足す": func(r *redactor) { r.add("{short}", short); r.add("{long}", long) },
		"長い値を先に足す": func(r *redactor) { r.add("{long}", long); r.add("{short}", short) },
	}
	for name, f := range add {
		t.Run(name, func(t *testing.T) {
			r := &redactor{}
			f(r)
			if got, want := r.redact(long+" "+short), "{long} {short}"; got != want {
				t.Errorf("redact() = %q, want %q", got, want)
			}
		})
	}
}

func TestRedactorWithoutValues(t *testing.T) {
	r := &redactor{}
	r.add("{x}", "") // 空の値は無視する
	if got := r.redact(testCalendarID); got != testCalendarID {
		t.Errorf("redact() = %q, want そのまま", got)
	}
}

func TestRedactingExporter(t *testing.T) {
	p := testProvider()
	mem := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(&redactingExporter{next: mem, r: p.r}))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	_, span := tp.Tracer("test").Start(context.Background(), "GET calendars/"+testCalendarID)
	span.SetAttributes(
		attribute.String("url.full", "https://www.googleapis.com/calendar/v3/calendars/family%40group.calendar.google.com/events"),
		attribute.String("server.address", testHost),
		attribute.StringSlice("list", []string{testCalendarID, "ok"}),
		attribute.Int("count", 3),
	)
	err := errors.New(`Post "https://` + testHost + `/dev/notify": timeout`)
	span.RecordError(err)
	span.AddEvent("retry " + testHost)
	span.SetStatus(codes.Error, err.Error())
	span.End()

	spans := mem.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("span の数 = %d, want 1", len(spans))
	}
	got := spans[0]

	// イベントは、名前を伏せたうえで、すべて渡す
	var events []string
	for _, ev := range got.Events {
		events = append(events, ev.Name)
	}
	if want := []string{"exception", "retry {host}"}; !slices.Equal(events, want) {
		t.Errorf("イベントの名前 = %q, want %q", events, want)
	}

	// 伏せる値が、どこにも残っていない
	texts := []string{got.Name, got.Status.Description}
	for _, kv := range got.Attributes {
		texts = append(texts, kv.Value.String())
	}
	for _, ev := range got.Events {
		texts = append(texts, ev.Name)
		for _, kv := range ev.Attributes {
			texts = append(texts, kv.Value.String())
		}
	}
	for _, s := range texts {
		for _, secret := range []string{testCalendarID, "family%40group", testHost} {
			if strings.Contains(s, secret) {
				t.Errorf("伏せる値 %q が残っている: %q", secret, s)
			}
		}
	}

	attrs := map[attribute.Key]attribute.Value{}
	for _, kv := range got.Attributes {
		attrs[kv.Key] = kv.Value
	}
	if attrs["url.full"].AsString() != "https://www.googleapis.com/calendar/v3/calendars/{calendarId}/events" {
		t.Errorf("url.full = %q", attrs["url.full"].AsString())
	}
	if attrs["count"].AsInt64() != 3 {
		t.Errorf("文字列でない属性が変わった: count = %v", attrs["count"])
	}
	if got.Status.Code != codes.Error {
		t.Errorf("status の code が変わった: %v", got.Status.Code)
	}
}

func TestSetupRedactsSpans(t *testing.T) {
	restoreOTelGlobals(t)
	srv, got := newOTLPServer(t)
	p, err := Setup(context.Background(), "test-service", envMap(map[string]string{
		envOTLPEndpoint: srv.URL + "/otlp",
		envOTLPAuth:     testOTLPAuth,
	}))
	if err != nil {
		t.Fatalf("Setup(): %v", err)
	}
	p.Hide("{calendarId}", testCalendarID)

	_, span := otel.Tracer("test").Start(context.Background(), "test")
	span.SetAttributes(attribute.String("url.full", "https://www.googleapis.com/calendar/v3/calendars/family%40group.calendar.google.com/events"))
	span.End()
	if err := p.Shutdown(); err != nil {
		t.Fatalf("Shutdown(): %v", err)
	}

	reqs := got()
	if len(reqs) != 1 {
		t.Fatalf("OTLP のリクエストの数 = %d, want 1", len(reqs))
	}
	body := string(reqs[0].body)
	if strings.Contains(body, "family%40group") || strings.Contains(body, testCalendarID) {
		t.Error("送った span にカレンダーの ID が含まれている")
	}
	if !strings.Contains(body, "{calendarId}") {
		t.Error("送った span に伏せた文字列が含まれていない")
	}
}

func TestRedactValue(t *testing.T) {
	r := &redactor{}
	r.add("{x}", "secret")

	got := r.redactValue(attribute.MapValue(
		attribute.String("str", "a secret b"),
		attribute.StringSlice("strs", []string{"secret", "ok"}),
		attribute.Slice("nested", attribute.MapValue(attribute.String("deep", "secret!"))),
		attribute.Int("n", 1),
		attribute.String("secret-key", "v"),
	))
	want := attribute.MapValue(
		attribute.String("str", "a {x} b"),
		attribute.StringSlice("strs", []string{"{x}", "ok"}),
		attribute.Slice("nested", attribute.MapValue(attribute.String("deep", "{x}!"))),
		attribute.Int("n", 1),
		attribute.String("{x}-key", "v"),
	)
	if got.String() != want.String() {
		t.Errorf("redactValue() = %s, want %s", got.String(), want.String())
	}
}

func TestSetupRedactsLogs(t *testing.T) {
	restoreOTelGlobals(t)
	srv, got := newOTLPServer(t)
	p, err := Setup(context.Background(), "test-service", envMap(map[string]string{
		envOTLPEndpoint: srv.URL + "/otlp",
		envOTLPAuth:     testOTLPAuth,
	}))
	if err != nil {
		t.Fatalf("Setup(): %v", err)
	}
	p.Hide("{calendarId}", testCalendarID)

	emitLog("取得できませんでした: "+testCalendarID,
		attribute.String("error", "GET https://www.googleapis.com/calendar/v3/calendars/family%40group.calendar.google.com/events: 404"),
		attribute.Slice("failed_calendars", attribute.StringValue(testCalendarID)),
	)
	if err := p.Shutdown(); err != nil {
		t.Fatalf("Shutdown(): %v", err)
	}

	body := string(requestByPath(t, got(), "/otlp/v1/logs").body)
	if strings.Contains(body, "family%40group") || strings.Contains(body, testCalendarID) {
		t.Error("送ったログにカレンダーの ID が含まれている")
	}
	if strings.Count(body, "{calendarId}") != 3 {
		t.Errorf("送ったログの伏せた文字列の数 = %d, want 3（本文・属性・配列の属性）", strings.Count(body, "{calendarId}"))
	}
}
