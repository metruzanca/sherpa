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
	Questions      int
	Up             int
	Down           int
	Approval       string
	ApprovalClass  string
	Updated        string
	QuestionsChart chart
	RatingsChart   chart
}

func (d *Dashboard) render(w http.ResponseWriter, r *http.Request) {
	now := d.now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, -(windowDays - 1))

	totals, err := d.store.RatingTotals(r.Context())
	if err != nil {
		log.Error("dashboard totals failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}
	rows, err := d.store.RatingActivity(r.Context(), start)
	if err != nil {
		log.Error("dashboard activity failed", "err", err)
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}

	days := buildDays(rows, start, windowDays)
	approval := "—"
	approvalClass := ""
	votes := totals.Up + totals.Down
	if votes > 0 {
		approval = fmt.Sprintf("%d%%", totals.Up*100/votes)
		if totals.Up >= totals.Down {
			approvalClass = "up"
		} else {
			approvalClass = "down"
		}
	}
	data := page{
		Days:           windowDays,
		Questions:      totals.Questions,
		Up:             totals.Up,
		Down:           totals.Down,
		Approval:       approval,
		ApprovalClass:  approvalClass,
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
}

func buildDays(rows []kb.RatingActivity, start time.Time, count int) []dayStat {
	byDay := make(map[string]kb.RatingActivity, len(rows))
	for _, row := range rows {
		byDay[row.Day] = row
	}
	days := make([]dayStat, 0, count)
	for i := 0; i < count; i++ {
		day := start.AddDate(0, 0, i)
		key := day.Format("2006-01-02")
		row := byDay[key]
		days = append(days, dayStat{
			Day:       key,
			Short:     day.Format("Jan 2"),
			Questions: row.Questions,
			Up:        row.Up,
			Down:      row.Down,
		})
	}
	return days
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
		c.Bars = append(c.Bars, bar{
			Class: "bar-question",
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
