# Market proxy

Railway's egress IP is blocked by Cloudflare for `api.warframe.market`. The bot first calls the market directly, then uses `PRICE_JINA_FALLBACK` if configured. The durable fix is a tiny raw JSON proxy.

Deploy this Worker with a free Cloudflare account:

```bash
cd worker
npx wrangler deploy
```

Then set the Worker URL in Railway:

```bash
railway variable set \
  -p 75b19825-8e48-4b85-a96d-6e8eac443da2 \
  -e 5b8fd92a-5255-4b2c-8479-25e9b55b362f \
  -s 829e796b-1099-420c-b088-0341e4540bef \
  PRICE_PROXY_URL='https://sherpa-market-proxy.<account>.workers.dev'
```

The Worker forwards `Platform` and `Crossplay` and returns the market JSON unchanged. Once it works, set `PRICE_JINA_FALLBACK=false`.
