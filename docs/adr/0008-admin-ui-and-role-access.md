# Admin UI and role-based access

Guilds are now onboarded by hand, so the bot needs a small operator interface. The admin UI is served at `/admin/` on the existing health listener and is disabled unless `ADMIN_USERNAME` and `ADMIN_PASSWORD` are set. It uses a login form, a signed HttpOnly SameSite session cookie, CSRF tokens, and per-IP login throttling. Passwords come from the environment, sessions are signed with a key derived from the password, and the full UI must be served over HTTPS.

The UI manages guilds, their OpenRouter keys, and their allowed role IDs. Keys are never rendered in full and are only rotated when the key field is filled. Role IDs are entered manually, with no Discord role lookup, because the UI does not depend on the bot session and must still work when Discord is unavailable.

Access now requires an allowed role in addition to guild authorization and a per-guild key. Guild owners and members with the Administrator permission always pass. With no roles configured, only they can use the bot. Existing guilds start with an empty role list, so regular members are denied until the operator adds roles.

The role check runs at every Discord entry point, including `/lookup`. Member roles come from the event member object when present, with a REST fallback so the privileged Server Members intent is not required. A failed role check fails closed. Role denials use their own message and do not reveal key status.
