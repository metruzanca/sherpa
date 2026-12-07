# Public activity dashboard

The bot serves a public activity page at `/` on the health listener. It shows all-time question and vote totals, a positive-rating percentage, and 30 days of daily question and rating bars, all rendered server-side as SVG. The admin UI is back at `/admin/`, where login is required.

The page uses only aggregate counts from `response_ratings`. It never renders message text, user ids, guild names, or links, so publishing it does not leak conversations. Questions are counted from the moment ratings are enabled, so the chart reflects answers recorded for rating, not every message the bot has ever sent.

The dashboard is a plain handler, not a gothic app. It has no interaction and needs no JavaScript: its CSP allows only the stylesheet, and the page caches for a minute. A link to `/admin/` is the only control.
