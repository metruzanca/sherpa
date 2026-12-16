# Admin UI runs on gothic

The admin UI was hand-written `html/template` markup with a small stylesheet. It worked, but every page repeated the shell, every form post needed a handler, and the UI could not reuse the Go framework in `~/dev/gothic`.

The admin UI is now a gothic app mounted at `/admin/` with `gothic.Server.Scope`. A root App owns the shell, the current route, and the CSRF token. Each admin page is a stateful gothic component with a server-side `Load`, so a deep link is rendered on the server and client navigation fetches the page from the same loader. Mutations are typed gothic procedures: save guild, delete guild, test the OpenRouter key, back up now, remove a user, and load usage search results. Login, logout, and the CSV download remain plain HTTP routes because they are native form and file responses.

The signed `sherpa_admin` cookie session, the password-derived signing key, login throttling, masked keys, security headers, and the existing admin URLs are unchanged. Gothic CSRF protects procedures and native forms. The CSRF cookie is not marked Secure because the same server is used over plain HTTP in local development; the session cookie remains Secure whenever the request is HTTPS. The CSP allows inline scripts for the small gothic runtime configuration script. Mutations now require JavaScript; server rendering, login, logout, and CSV still work without it.

The gothic dependency is pinned to a published pseudo-version after `v0.5.0`. The released `v0.5.0` does not include page-scoped loaders or `RegisterComponentLoaders`, and this UI depends on both. Generated Go and JavaScript are committed beside `app.gth`, so the Docker build does not run the gothic compiler. Do not point the module at `~/dev/gothic` with a `replace`: Railway builds the pushed repository and cannot see a local path.

Two gothic limits shape the code. Route links are only supported in the root view, so page-to-page links inside components are ordinary anchors and perform a full page load. A selector named `Error` is lowered to JavaScript `.message`, so admin models use `Failure` for user-visible errors.

The cost is a larger client bundle and a framework pin that must be regenerated when upgraded. The benefit is one source file for the UI, typed procedures instead of form handlers, server-rendered deep links, and no more template duplication.

Renumbered from ADR 0011 so every decision has a unique number.
