# Public activity dashboard

The bot serves a public activity page at `/` on the health listener. It shows all-time question and vote totals, the helpful-to-not-helpful ratio, and 30 days of daily question and rating bars, all rendered server-side as SVG. The admin UI is back at `/admin/`, where login is required.

Questions come from the usage counters: the headline is the same `SUM(uses)` shown on `/admin/usage`, and the daily bars come from a `daily_uses` table incremented by `TrackUser`. Daily tracking starts when the table is created, so the chart is sparse for its first days; there is no honest way to reconstruct earlier daily history. Ratings come from `response_ratings`, so the rating ratio only covers answers that received a vote.

The page uses only aggregate counts. It never renders message text, user ids, guild names, or links, so publishing it does not leak conversations. A "Daily counts since" note explains the start of the question history.

The dashboard is a plain handler, not a gothic app. It has no interaction and needs no JavaScript: its CSP allows only the stylesheet, and the page caches for a minute. A link to `/admin/` is the only control.
