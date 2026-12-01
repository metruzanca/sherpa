#!/bin/sh
set -e

# Railway volumes are not mounted during pre-deploy, so the item sync runs
# here, before the bot starts, on every deploy and restart. A sync failure
# keeps the last good data instead of taking the bot down.
if [ "${ITEMS_SYNC_ENABLED:-true}" = "true" ]; then
	/sherpa sync-items || echo "item sync failed, keeping existing data"
fi

exec "$@"
