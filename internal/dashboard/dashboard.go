// Package dashboard serves the public Sherpa activity page.
package dashboard

import (
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/metruzanca/sherpa/internal/kb"
)

//go:embed dashboard.html
var pageHTML string

//go:embed static/dashboard.css
var pageCSS []byte

const (
	windowDays  = 30
	chartWidth  = 720.0
	chartHeight = 200.0
	plotLeft    = 42.0
	plotRight   = 12.0
	plotTop     = 12.0
	plotBottom  = 26.0

	plotWidth  = chartWidth - plotLeft - plotRight
	plotHeight = chartHeight - plotTop - plotBottom
)

// Dashboard renders public aggregate activity for the bot.
type Dashboard struct {
	store *kb.Store
	now   func() time.Time
	tmpl  *template.Template
}

// New creates a public dashboard backed by store.
func New(store *kb.Store) *Dashboard {
	return &Dashboard{
		store: store,
		now:   time.Now,
		tmpl:  template.Must(template.New("dashboard").Parse(pageHTML)),
	}
}

// Handler returns the public handler. Mount it at /.
func (d *Dashboard) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		if isHTTPS(r) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		switch r.URL.Path {
		case "/":
			d.render(w, r)
		case "/static/dashboard.css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=86400")
			_, _ = w.Write(pageCSS)
		default:
			http.NotFound(w, r)
		}
	})
}

type page struct {
	Days           int
	Questions      int64
	Up             int
	Down           int
	Ratio          string
	RatioClass     string
	EstimateNote   string
	HasEstimate    bool
	Updated        string
	QuestionsChart chart
	RatingsChart   chart
}

func (d *Dashboard) render(w http.ResponseWriter, r *http.Request) {
	now := d.now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, -(windowDays - 1))

	usage, err := d.store.UsageSummary(r.Context())
	if err != nil {
		log.Error("dashboard usage failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}
	usageDays, err := d.store.UsageActivity(r.Context(), start)
	if err != nil {
		log.Error("dashboard usage activity failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}
	totals, err := d.store.RatingTotals(r.Context())
	if err != nil {
		log.Error("dashboard rating totals failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}
	ratingDays, err := d.store.RatingActivity(r.Context(), start)
	if err != nil {
		log.Error("dashboard rating activity failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}

	trackingStart, err := d.store.UsageStart(r.Context())
	if err != nil {
		log.Error("dashboard usage start failed", "err", err)
	}
	realStart := trackingStart
	if realStart == "" {
		realStart = now.Format("2006-01-02")
	}
	intervals, err := d.store.UsageIntervals(r.Context())
	if err != nil {
		log.Error("dashboard usage intervals failed", "err", err)
	}
	estimates := estimateUsage(intervals, start, realStart)
	note := ""
	switch {
	case len(estimates) > 0 && trackingStart == "":
		note = "Estimated from user history; daily tracking begins with the next question."
	case len(estimates) > 0:
		if day, err := time.Parse("2006-01-02", trackingStart); err == nil {
			note = fmt.Sprintf("Estimated before %s; tracked after.", day.Format("Jan 2"))
		}
	case trackingStart == "":
		note = "Daily counts begin with the next question."
	}

	days := buildDays(usageDays, ratingDays, estimates, realStart, start, windowDays)
	ratio := "—"
	ratioClass := ""
	if totals.Up+totals.Down > 0 {
		ratio = fmt.Sprintf("%d : %d", totals.Up, totals.Down)
		if totals.Up >= totals.Down {
			ratioClass = "up"
		} else {
			ratioClass = "down"
		}
	}
	data := page{
		Days:           windowDays,
		Questions:      usage.TotalUses,
		Up:             totals.Up,
		Down:           totals.Down,
		Ratio:          ratio,
		RatioClass:     ratioClass,
		EstimateNote:   note,
		HasEstimate:    len(estimates) > 0,
		Updated:        now.Format("2006-01-02 15:04 MST"),
		QuestionsChart: questionsChart(days),
		RatingsChart:   ratingsChart(days),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	if err := d.tmpl.Execute(w, data); err != nil {
		log.Error("dashboard render failed", "err", err)
	}
}

type dayStat struct {
	Day       string
	Short     string
	Questions int
	Up        int
	Down      int
	Estimated bool
}

func buildDays(usage []kb.UsageActivity, ratings []kb.RatingActivity, estimates map[string]int, realStart string, start time.Time, count int) []dayStat {
	usesByDay := make(map[string]int, len(usage))
	for _, row := range usage {
		usesByDay[row.Day] = row.Uses
	}
	ratingsByDay := make(map[string]kb.RatingActivity, len(ratings))
	for _, row := range ratings {
		ratingsByDay[row.Day] = row
	}
	days := make([]dayStat, 0, count)
	for i := 0; i < count; i++ {
		day := start.AddDate(0, 0, i)
		key := day.Format("2006-01-02")
		rating := ratingsByDay[key]
		questions := usesByDay[key]
		estimated := false
		if key < realStart {
			questions = estimates[key]
			estimated = questions > 0
		}
		days = append(days, dayStat{
			Day:       key,
			Short:     day.Format("Jan 2"),
			Questions: questions,
			Up:        rating.Up,
			Down:      rating.Down,
			Estimated: estimated,
		})
	}
	return days
}

// estimateUsage spreads each user's uses evenly across their first-seen and
// last-seen days. It only covers days before real daily tracking started.
func estimateUsage(intervals []kb.UsageInterval, start time.Time, realStart string) map[string]int {
	estimates := make(map[string]int)
	for _, interval := range intervals {
		if interval.Uses <= 0 || interval.FirstSeen.IsZero() {
			continue
		}
		first := dateOnly(interval.FirstSeen)
		last := dateOnly(interval.LastSeen)
		if last.Before(first) {
			last = first
		}
		totalDays := int(last.Sub(first).Hours()/24) + 1
		if totalDays <= 0 {
			continue
		}
		base := interval.Uses / totalDays
		remainder := interval.Uses % totalDays
		for offset := 0; offset < totalDays; offset++ {
			day := first.AddDate(0, 0, offset)
			if day.Before(start) {
				continue
			}
			key := day.Format("2006-01-02")
			if key >= realStart {
				continue
			}
			share := base
			if offset < remainder {
				share++
			}
			if share > 0 {
				estimates[key] += share
			}
		}
	}
	return estimates
}

func dateOnly(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

type chart struct {
	Width, Height float64
	Left, Right   float64
	TickX         float64
	Bars          []bar
	Ticks         []tick
	Labels        []label
}

type bar struct {
	Class      string
	X, Y, W, H float64
}

type tick struct {
	Y     float64
	TextY float64
	Label string
}

type label struct {
	X, Y float64
	Text string
}

func emptyChart() chart {
	return chart{
		Width:  chartWidth,
		Height: chartHeight,
		Left:   plotLeft,
		Right:  chartWidth - plotRight,
		TickX:  plotLeft - 6,
	}
}

func questionsChart(days []dayStat) chart {
	scale := axisScale(maxDay(days, func(day dayStat) int { return day.Questions }))
	c := emptyChart()
	c.Ticks = axisTicks(scale)
	slot := plotWidth / float64(len(days))
	for i, day := range days {
		height := ratio(day.Questions, scale)
		class := "bar-question"
		if day.Estimated {
			class += " estimated"
		}
		c.Bars = append(c.Bars, bar{
			Class: class,
			X:     plotLeft + float64(i)*slot + slot*0.2,
			Y:     plotTop + plotHeight - height,
			W:     slot * 0.6,
			H:     height,
		})
	}
	c.Labels = axisLabels(days, slot)
	return c
}

func ratingsChart(days []dayStat) chart {
	scale := axisScale(maxDay(days, func(day dayStat) int {
		if day.Up > day.Down {
			return day.Up
		}
		return day.Down
	}))
	c := emptyChart()
	c.Ticks = axisTicks(scale)
	slot := plotWidth / float64(len(days))
	barWidth := slot * 0.32
	for i, day := range days {
		x := plotLeft + float64(i)*slot + slot*0.14
		upHeight := ratio(day.Up, scale)
		downHeight := ratio(day.Down, scale)
		c.Bars = append(c.Bars,
			bar{
				Class: "bar-up",
				X:     x,
				Y:     plotTop + plotHeight - upHeight,
				W:     barWidth,
				H:     upHeight,
			},
			bar{
				Class: "bar-down",
				X:     x + barWidth + slot*0.06,
				Y:     plotTop + plotHeight - downHeight,
				W:     barWidth,
				H:     downHeight,
			},
		)
	}
	c.Labels = axisLabels(days, slot)
	return c
}

func axisScale(max int) int {
	step := (max + 3) / 4
	if step < 1 {
		step = 1
	}
	return step * 4
}

func axisTicks(scale int) []tick {
	ticks := make([]tick, 0, 5)
	for i := 0; i <= 4; i++ {
		value := scale * i / 4
		y := plotTop + plotHeight - float64(value)/float64(scale)*plotHeight
		ticks = append(ticks, tick{Y: y, TextY: y + 4, Label: strconv.Itoa(value)})
	}
	return ticks
}

func axisLabels(days []dayStat, slot float64) []label {
	labels := make([]label, 0, len(days)/5+1)
	for i, day := range days {
		if i%5 != 0 && i != len(days)-1 {
			continue
		}
		labels = append(labels, label{
			X:    plotLeft + float64(i)*slot + slot/2,
			Y:    chartHeight - 8,
			Text: day.Short,
		})
	}
	return labels
}

func maxDay(days []dayStat, value func(dayStat) int) int {
	max := 0
	for _, day := range days {
		if v := value(day); v > max {
			max = v
		}
	}
	return max
}

func ratio(value, scale int) float64 {
	return float64(value) / float64(scale) * plotHeight
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}
