# Market proxy

Railway reaches `api.warframe.market` over IPv6 with `PRICE_FORCE_IPV6=true`, so the bot uses the official API directly and this Worker is not needed there.

Keep this Worker for a host that is blocked on both IPv4 and IPv6. It calls the official API and returns the market JSON unchanged.

Deploy with a free Cloudflare account:

```bash
cd worker
npx wrangler deploy
```

Then set the Worker URL on the blocked host:

```bash
railway variable set \
  -p 75b19825-8e48-4b85-a96d-6e8eac443da2 \
  -e 5b8fd92a-5255-4b2c-8479-25e9b55b362f \
  -s 829e796b-1099-420c-b088-0341e4540bef \
  PRICE_PROXY_URL='https://sherpa-market-proxy.<account>.workers.dev'
```

The Worker forwards `Platform` and `Crossplay` and returns the market JSON unchanged. Leave `PRICE_FORCE_IPV6=false` when using the proxy.
